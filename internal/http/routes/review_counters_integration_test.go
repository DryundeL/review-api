package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	catalogmodule "review-api/internal/modules/catalog"
	catalogcontract "review-api/internal/modules/catalog/contract"
	feedmodule "review-api/internal/modules/feed"
	reviewsmodule "review-api/internal/modules/reviews"
	usersmodule "review-api/internal/modules/users"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

// testRatings mirrors the app adapter from reviews to catalog.
type testRatings struct{ reviews *reviewsmodule.Module }

func (r testRatings) MediaRating(ctx context.Context, key catalogcontract.Key) (catalogcontract.Rating, error) {
	rating, err := r.reviews.MediaRating(ctx, key)
	if err != nil {
		return catalogcontract.Rating{}, err
	}
	return catalogcontract.Rating{Average: rating.Average, Count: rating.Count}, nil
}

func TestReviewCountersIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "test_counters_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	// Lets the view race below find this test's backends waiting on a lock.
	cfg.ConnConfig.RuntimeParams["application_name"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			token := strings.TrimPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
			id := map[string]int64{"1": 1, "2": 2, "3": 3}[token]
			if id == 0 {
				return echo.ErrUnauthorized
			}
			c.SetRequest(c.Request().WithContext(authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: id})))
			return next(c)
		}
	}
	users := usersmodule.New(usersmodule.Dependencies{Pool: pool, Auth: auth})
	var ids [3]uuid.UUID
	for i := range ids {
		tg := int64(i + 1)
		if err := users.EnsureUser(ctx, userscontract.TelegramProfile{TelegramID: tg, FirstName: "User"}); err != nil {
			t.Fatal(err)
		}
		if ids[i], err = users.UserID(ctx, tg); err != nil {
			t.Fatal(err)
		}
	}
	reviews := reviewsmodule.New(reviewsmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	catalog := catalogmodule.New(catalogmodule.Dependencies{Pool: pool, Ratings: testRatings{reviews: reviews}})
	feed := feedmodule.New(feedmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Users: users, Reviews: reviews, Catalog: catalog, Feed: feed}, APIOptions{})
	request := func(method, path, token, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, rec.Code, status, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	type reviewItem struct {
		ID            uuid.UUID `json:"id"`
		Kind          string    `json:"kind"`
		CommentsCount *int64    `json:"commentsCount"`
	}
	type itemsPage struct {
		Items []reviewItem `json:"items"`
	}
	countsIn := func(path, token string) map[uuid.UUID]int64 {
		t.Helper()
		var page itemsPage
		if err := json.Unmarshal(request("GET", path, token, "", 200), &page); err != nil {
			t.Fatal(err)
		}
		out := make(map[uuid.UUID]int64, len(page.Items))
		for _, item := range page.Items {
			if item.Kind != "" && item.Kind != "review" {
				continue
			}
			if item.CommentsCount == nil {
				t.Fatalf("%s: commentsCount missing for %s", path, item.ID)
			}
			out[item.ID] = *item.CommentsCount
		}
		return out
	}
	detailCount := func(id uuid.UUID) int64 {
		t.Helper()
		var item reviewItem
		if err := json.Unmarshal(request("GET", "/reviews/"+id.String(), "", "", 200), &item); err != nil {
			t.Fatal(err)
		}
		if item.CommentsCount == nil {
			t.Fatalf("detail: commentsCount missing")
		}
		return *item.CommentsCount
	}

	movie, empty, draftMedia := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO movies(id,title,info) VALUES($1,'Movie','{"releaseStatus":"completed"}'),($2,'Empty','{"releaseStatus":"completed"}'),($3,'Draft','{"releaseStatus":"completed"}')`, movie, empty, draftMedia)
	review, other, draft, nullDraft := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES
		($1,$4,'movie',$5,'Review',7,'published'),
		($2,$6,'movie',$5,'Other',8,'published'),
		($3,$4,'movie',$7,'Draft',1,'draft')`, review, other, draft, ids[0], movie, ids[1], draftMedia)
	// A draft without a rating on the same work: neither counted nor averaged.
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,draft_rating,status) VALUES($1,$2,'movie',$3,'',NULL,NULL,'draft')`, nullDraft, ids[2], movie)

	// Root comment and replies of every depth increment the counter.
	post := func(token string, parent *uuid.UUID) uuid.UUID {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"body": "Комментарий", "parentId": parent})
		var c struct {
			ID uuid.UUID `json:"id"`
		}
		if err := json.Unmarshal(request("POST", "/reviews/"+review.String()+"/comments", token, string(data), 201), &c); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	if got := detailCount(review); got != 0 {
		t.Fatalf("before comments: %d", got)
	}
	root := post("2", nil)
	if got := detailCount(review); got != 1 {
		t.Fatalf("after root: %d", got)
	}
	reply := post("1", &root)
	post("3", &reply)
	// Concurrent comments on one review must neither deadlock nor lose increments.
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "/v1/reviews/"+review.String()+"/comments", strings.NewReader(`{"body":"Параллельно"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer 2")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != 201 {
				errs <- rec.Body.String()
			}
		})
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatalf("concurrent comment: %s", msg)
	}
	const want = 11
	var stored int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM review_comments WHERE review_id=$1`, review).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != want {
		t.Fatalf("stored comments: %d", stored)
	}
	if got := detailCount(review); got != want {
		t.Fatalf("detail: %d", got)
	}
	for _, path := range []string{
		"/feed",
		"/media-objects/movie/" + movie.String() + "/top-reviews",
		"/profiles/" + ids[0].String() + "/reviews",
	} {
		got := countsIn(path, "")
		if got[review] != want || got[other] != 0 {
			t.Fatalf("%s: %v", path, got)
		}
	}
	own := countsIn("/profile/reviews", "1")
	if c, ok := own[draft]; !ok || c != 0 || own[review] != want {
		t.Fatalf("own list: %v", own)
	}

	// The backfill in the migration counts the same rows the writer does.
	exec(`UPDATE reviews SET comments_count = 0`)
	exec(`UPDATE reviews r SET comments_count = c.cnt FROM (SELECT review_id, COUNT(*)::integer AS cnt FROM review_comments GROUP BY review_id) c WHERE c.review_id = r.id`)
	if got := detailCount(review); got != want {
		t.Fatalf("backfill: %d", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE reviews SET comments_count = -1 WHERE id=$1`, review); err == nil {
		t.Fatal("negative comments_count accepted")
	}

	type mediaDetail struct {
		ID            uuid.UUID `json:"id"`
		AverageRating *float64  `json:"averageRating"`
		RatingsCount  *int64    `json:"ratingsCount"`
	}
	rating := func(id uuid.UUID) (string, mediaDetail) {
		t.Helper()
		body := request("GET", "/media-objects/movie/"+id.String(), "", "", 200)
		var d mediaDetail
		if err := json.Unmarshal(body, &d); err != nil {
			t.Fatal(err)
		}
		if d.RatingsCount == nil {
			t.Fatalf("ratingsCount missing: %s", body)
		}
		return string(body), d
	}
	// No reviews and only a draft: averageRating is an explicit null, count 0.
	for _, id := range []uuid.UUID{empty, draftMedia} {
		body, d := rating(id)
		if d.AverageRating != nil || *d.RatingsCount != 0 || !strings.Contains(body, `"averageRating":null`) {
			t.Fatalf("no ratings: %s", body)
		}
	}
	// 7 and 8 published; drafts (rated 1 and unrated) ignored.
	if _, d := rating(movie); d.AverageRating == nil || *d.AverageRating != 7.5 || *d.RatingsCount != 2 {
		t.Fatalf("two ratings: %+v", d)
	}
	// 7, 8, 8 -> 7.666... rounds to 7.7.
	third := uuid.New()
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES($1,$2,'movie',$3,'Third',8,'published')`, third, ids[2], empty)
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES($1,$2,'movie',$3,'Fourth',8,'published')`, uuid.New(), ids[1], empty)
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES($1,$2,'movie',$3,'Fifth',7,'published')`, uuid.New(), ids[0], empty)
	if _, d := rating(empty); d.AverageRating == nil || *d.AverageRating != 7.7 || *d.RatingsCount != 3 {
		t.Fatalf("rounding: %+v", d)
	}
	// The same id in another type table is another work.
	request("GET", "/media-objects/manga/"+movie.String(), "", "", 404)

	// Writers racing with unpublishing wait for it and then see the draft: nothing is recorded.
	raceMedia, racy := uuid.New(), uuid.New()
	exec(`INSERT INTO movies(id,title,info) VALUES($1,'Race','{"releaseStatus":"completed"}')`, raceMedia)
	exec(`INSERT INTO reviews(id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES($1,$2,'movie',$3,'Race',6,'published')`, racy, ids[2], raceMedia)
	racyPath := "/v1/reviews/" + racy.String()
	send := func(method, path, token, visitor, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if visitor != "" {
			req.Header.Set("X-Visitor-Id", visitor)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}
	// whileUnpublishing runs write while a transaction holding the lock CreateReport takes unpublishes
	// the review, commits once write blocks on it, republishes and returns write's status.
	whileUnpublishing := func(name string, write func() int) int {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := tx.Exec(ctx, `SELECT 1 FROM reviews WHERE id=$1 FOR UPDATE`, racy); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE reviews SET status='draft' WHERE id=$1`, racy); err != nil {
			t.Fatal(err)
		}
		done := make(chan int, 1)
		go func() { done <- write() }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting int
			if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_stat_activity WHERE application_name=$1 AND wait_event_type='Lock'`, schema).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting > 0 {
				break
			}
			select {
			case code := <-done:
				t.Fatalf("%s did not wait for unpublishing: %d", name, code)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s never blocked", name)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		code := <-done
		exec(`UPDATE reviews SET status='published' WHERE id=$1`, racy)
		return code
	}
	racyState := func() (views, viewRows, likes, voteRows int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT views_count,
				(SELECT COUNT(*) FROM review_views WHERE review_id=$1) + (SELECT COUNT(*) FROM review_guest_views WHERE review_id=$1),
				likes_count, (SELECT COUNT(*) FROM review_votes WHERE review_id=$1)
			FROM reviews WHERE id=$1`, racy).Scan(&views, &viewRows, &likes, &voteRows); err != nil {
			t.Fatal(err)
		}
		return
	}
	for name, write := range map[string]func() int{
		"user view":  func() int { return send("PUT", racyPath+"/view", "1", "", "") },
		"guest view": func() int { return send("PUT", racyPath+"/view", "", uuid.NewString(), "") },
		"like":       func() int { return send("PUT", racyPath+"/vote", "1", "", `{"isLike":true}`) },
	} {
		if code := whileUnpublishing(name, write); code != 404 {
			t.Fatalf("%s of a review unpublished meanwhile: %d", name, code)
		}
		if views, viewRows, likes, voteRows := racyState(); views+viewRows+likes+voteRows != 0 {
			t.Fatalf("%s recorded on an unpublished review: views=%d/%d likes=%d/%d", name, views, viewRows, likes, voteRows)
		}
	}

	// The same user liking twice at once is counted once.
	var votes sync.WaitGroup
	voteCodes := make(chan int, 6)
	for range 6 {
		votes.Go(func() { voteCodes <- send("PUT", racyPath+"/vote", "2", "", `{"isLike":true}`) })
	}
	votes.Wait()
	close(voteCodes)
	for code := range voteCodes {
		if code != 204 {
			t.Fatalf("concurrent like: %d", code)
		}
	}
	if _, _, likes, voteRows := racyState(); likes != 1 || voteRows != 1 {
		t.Fatalf("one user's concurrent likes: likes_count=%d votes=%d", likes, voteRows)
	}
}
