package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"mime/multipart"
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
	battlesmodule "review-api/internal/modules/battles"
	billingmodule "review-api/internal/modules/billing"
	catalogmodule "review-api/internal/modules/catalog"
	feedmodule "review-api/internal/modules/feed"
	mediamodule "review-api/internal/modules/media"
	reviewsmodule "review-api/internal/modules/reviews"
	usersmodule "review-api/internal/modules/users"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

type battleOption struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	ImageURL        string `json:"imageUrl"`
	MediaObjectType string `json:"mediaObjectType"`
	MediaObjectID   string `json:"mediaObjectId"`
	VotesCount      *int64 `json:"votesCount"`
}

type battleObject struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Author   struct {
		ID string `json:"id"`
	} `json:"author"`
	VotesCount     int64          `json:"votesCount"`
	ViewerOptionID string         `json:"viewerOptionId"`
	Moderation     string         `json:"moderation"`
	Options        []battleOption `json:"options"`
	CreatedAt      time.Time      `json:"createdAt"`
	EndsAt         *time.Time     `json:"endsAt"`
	Ended          *bool          `json:"ended"`
}

type battlesPage struct {
	Items      []battleObject `json:"items"`
	NextCursor string         `json:"nextCursor"`
}

type battlesFeed struct {
	Items []struct {
		Kind   string        `json:"kind"`
		ID     string        `json:"id"`
		Title  string        `json:"title"`
		Rating *int          `json:"rating"`
		Battle *battleObject `json:"battle"`
	} `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// noisePNG is an incompressible image of about 3*side*side bytes.
func noisePNG(t *testing.T, side int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			v := rand.Uint32()
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(v), G: uint8(v >> 8), B: uint8(v >> 16), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBattlesHTTPIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := "test_battles_" + uuid.New().String()[:8]
	if _, err := root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := root.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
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
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}

	adminToken := strings.Repeat("a", 32)
	tokens := map[string]int64{"Bearer alice": 1, "Bearer bob": 2, "Bearer carol": 3}
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id, ok := tokens[c.Request().Header.Get("Authorization")]
			if !ok {
				return echo.ErrUnauthorized
			}
			identity := authcontract.TelegramIdentity{TelegramID: id}
			c.SetRequest(c.Request().WithContext(authcontract.WithIdentity(c.Request().Context(), identity)))
			return next(c)
		}
	}
	users := usersmodule.New(usersmodule.Dependencies{Pool: pool, Auth: auth})
	ids := make([]uuid.UUID, 3)
	for i := range ids {
		tgID := int64(i + 1)
		if err := users.EnsureUser(ctx, userscontract.TelegramProfile{TelegramID: tgID, FirstName: "User"}); err != nil {
			t.Fatal(err)
		}
		if ids[i], err = users.UserID(ctx, tgID); err != nil {
			t.Fatal(err)
		}
	}
	alice, carol := ids[0], ids[2]
	work, bare := uuid.New(), uuid.New()
	exec(`INSERT INTO manga (id, title, info, poster_url) VALUES ($1, 'Berserk', '{"releaseStatus":"completed"}', 'https://cdn.example/b.jpg')`, work)
	exec(`INSERT INTO manga (id, title, info) VALUES ($1, 'No poster', '{"releaseStatus":"completed"}')`, bare)
	review := uuid.New()
	exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status, likes_count, views_count, created_at)
		VALUES ($1, $2, 'manga', $3, 'Обзор', 8, 'published', 1, 1, NOW() - INTERVAL '1 day')`, review, alice, work)
	exec(`INSERT INTO follows (follower_id, followee_id) VALUES ($1, $2)`, carol, alice)
	var reason string
	if err := pool.QueryRow(ctx, `SELECT code FROM report_reasons WHERE is_active ORDER BY code LIMIT 1`).Scan(&reason); err != nil {
		t.Fatal(err)
	}

	reviews := reviewsmodule.New(reviewsmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	catalog := catalogmodule.New(catalogmodule.Dependencies{Pool: pool})
	media := mediamodule.New(mediamodule.Dependencies{Pool: pool, Auth: auth, Users: users, StorageDir: t.TempDir(), PublicPrefix: "/storage", UploadsPerHour: 100})
	battles := battlesmodule.New(battlesmodule.Dependencies{
		Pool: pool, Auth: auth, Admin: httpserver.AdminToken(adminToken), Users: users, Catalog: catalog, Images: media, Reviews: reviews,
		Ultimate: billingmodule.New(billingmodule.Dependencies{Pool: pool}),
	})
	feed := feedmodule.New(feedmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Users: users, Media: media, Battles: battles, Feed: feed}, APIOptions{})

	send := func(method, path, token, contentType string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		switch token {
		case "":
		case "admin":
			req.Header.Set("X-Admin-Token", adminToken)
		default:
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	check := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := send(method, path, token, "application/json", []byte(body))
		if rec.Code != status {
			t.Fatalf("%s %s as %q: %d %s", method, path, token, rec.Code, rec.Body.String())
		}
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder, v any) {
		t.Helper()
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			t.Fatalf("decode %s: %v", rec.Body.String(), err)
		}
	}
	rejects := func(body, token, field, reason string) {
		t.Helper()
		rec := check("POST", "/battles", token, body, 422)
		if s := rec.Body.String(); !strings.Contains(s, `"field":"`+field+`"`) || !strings.Contains(s, `"reason":"`+reason+`"`) {
			t.Fatalf("want %s/%s, got %s", field, reason, s)
		}
	}
	upload := func(token string, data []byte) string {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", "x.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		rec := send("POST", "/media/images", token, w.FormDataContentType(), buf.Bytes())
		if rec.Code != 201 {
			t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
		}
		var img struct {
			ID string `json:"id"`
		}
		decode(rec, &img)
		return img.ID
	}

	small := upload("alice", noisePNG(t, 20))
	big := noisePNG(t, 200)
	if len(big) <= 100*1024 || len(big) > 300*1024 {
		t.Fatalf("big image is %d bytes", len(big))
	}
	large := upload("alice", big)
	foreign := upload("bob", noisePNG(t, 20))

	own := func(title, imageID string) string { return `{"title":"` + title + `","imageId":"` + imageID + `"}` }
	fromCatalog := func(id uuid.UUID) string {
		return `{"mediaObjectType":"manga","mediaObjectId":"` + id.String() + `"}`
	}
	body := func(options ...string) string {
		return `{"question":" Что лучше? ","options":[` + strings.Join(options, ",") + `]}`
	}

	// Creation: input rules.
	check("POST", "/battles", "", body(fromCatalog(work), own("Своё", small)), 401)
	check("POST", "/battles", "alice", `{`, 400)
	rejects(body(fromCatalog(work)), "alice", "options", "too_few")
	rejects(body(own("a", small), own("b", small), own("c", small), own("d", small), own("e", small)), "alice", "options", "ultimate_required")
	rejects(body(fromCatalog(work), fromCatalog(work)), "alice", "options.mediaObjectId", "duplicate")
	rejects(body(fromCatalog(work), fromCatalog(uuid.New())), "alice", "options.mediaObjectId", "invalid")
	rejects(body(fromCatalog(work), `{"mediaObjectType":"manga"}`), "alice", "options.mediaObjectId", "required")
	rejects(body(fromCatalog(work), fromCatalog(bare)), "alice", "options.image", "required")
	rejects(body(fromCatalog(work), `{"title":"Без фото"}`), "alice", "options.image", "required")
	rejects(body(fromCatalog(work), own("Чужое", foreign)), "alice", "options.imageId", "invalid")
	rejects(body(own("Своё", small), own("Большое", large)), "alice", "options.imageId", "too_large")
	if n := count(`SELECT COUNT(*) FROM media_images WHERE attached_at IS NOT NULL`); n != 0 {
		t.Fatalf("rejected battles attached %d images", n)
	}
	if n := count(`SELECT COUNT(*) FROM battles`); n != 0 {
		t.Fatalf("rejected battles stored: %d", n)
	}

	var battle battleObject
	decode(check("POST", "/battles", "alice", body(fromCatalog(work), own("Своё", small)), 201), &battle)
	if battle.Question != "Что лучше?" || battle.Author.ID != alice.String() || len(battle.Options) != 2 ||
		battle.Options[0].Title != "Berserk" || battle.Options[0].ImageURL != "https://cdn.example/b.jpg" ||
		battle.Options[0].MediaObjectID != work.String() || battle.Options[0].MediaObjectType != "manga" ||
		battle.Options[1].Title != "Своё" || !strings.HasPrefix(battle.Options[1].ImageURL, "/storage/images/") ||
		battle.Options[0].VotesCount == nil {
		t.Fatalf("battle = %+v", battle)
	}
	path := "/battles/" + battle.ID
	first, second := battle.Options[0].ID, battle.Options[1].ID
	vote := func(option string) string { return `{"optionId":"` + option + `"}` }
	get := func(token string) battleObject {
		t.Helper()
		var b battleObject
		decode(check("GET", path, token, "", 200), &b)
		return b
	}
	getFeed := func(query, token string) battlesFeed {
		t.Helper()
		var p battlesFeed
		decode(check("GET", "/feed"+query, token, "", 200), &p)
		return p
	}

	// Voting.
	var other battleObject
	decode(check("POST", "/battles", "bob", `{"question":"Другая","options":[`+fromCatalog(work)+`,`+own("Боб", foreign)+`]}`, 201), &other)
	check("PUT", path+"/vote", "", vote(first), 401)
	check("PUT", path+"/vote", "bob", `{}`, 422)
	check("PUT", path+"/vote", "bob", `{"optionId":"nope"}`, 400)
	check("PUT", path+"/vote", "bob", vote(other.Options[0].ID), 422)
	check("PUT", "/battles/"+uuid.NewString()+"/vote", "bob", vote(first), 404)
	if n := count(`SELECT COUNT(*) FROM battle_votes`); n != 0 {
		t.Fatalf("rejected votes stored: %d", n)
	}
	var voted battleObject
	decode(check("PUT", path+"/vote", "bob", vote(first), 200), &voted)
	if voted.VotesCount != 1 || voted.ViewerOptionID != first || voted.Options[0].VotesCount == nil || *voted.Options[0].VotesCount != 1 {
		t.Fatalf("after vote = %+v", voted)
	}
	check("PUT", path+"/vote", "bob", vote(first), 200) // a repeated vote changes nothing
	decode(check("PUT", path+"/vote", "bob", vote(second), 200), &voted)
	if voted.VotesCount != 1 || voted.ViewerOptionID != second || *voted.Options[0].VotesCount != 0 || *voted.Options[1].VotesCount != 1 {
		t.Fatalf("after change = %+v", voted)
	}

	// One event per battle and per first vote; a repeated or changed vote adds none.
	if n := count(`SELECT COUNT(*) FROM outbox_messages WHERE event_name = 'battle.published'
		AND aggregate_id = $1 AND payload = jsonb_build_object('id', $1::text, 'authorId', $2::text)`, battle.ID, alice.String()); n != 1 {
		t.Fatalf("published events = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM outbox_messages WHERE event_name = 'battle.voted'
		AND payload = jsonb_build_object('battleId', $1::text, 'authorId', $2::text, 'userId', $3::text)`, battle.ID, alice.String(), ids[1].String()); n != 1 {
		t.Fatalf("vote events = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM outbox_messages WHERE event_name LIKE 'battle.%'`); n != 3 {
		t.Fatalf("battle events = %d", n)
	}

	// Votes per option are hidden from guests and non-voters everywhere.
	hidden := func(where string, b battleObject) {
		t.Helper()
		if b.VotesCount != 1 || b.ViewerOptionID != "" || len(b.Options) != 2 || b.Options[0].VotesCount != nil || b.Options[1].VotesCount != nil {
			t.Fatalf("%s leaks results: %+v", where, b)
		}
	}
	find := func(p battlesPage, id string) battleObject {
		t.Helper()
		for _, b := range p.Items {
			if b.ID == id {
				return b
			}
		}
		t.Fatalf("battle %s not listed: %+v", id, p)
		return battleObject{}
	}
	feedBattle := func(p battlesFeed, id string) battleObject {
		t.Helper()
		for _, item := range p.Items {
			if item.ID == id {
				if item.Kind != "battle" || item.Title != "Что лучше?" || item.Rating != nil || item.Battle == nil {
					t.Fatalf("feed item = %+v", item)
				}
				return *item.Battle
			}
		}
		t.Fatalf("battle %s not in the feed: %+v", id, p)
		return battleObject{}
	}
	for _, token := range []string{"", "carol"} {
		hidden("page", get(token))
		for _, list := range []string{"/battles", "/profiles/" + alice.String() + "/battles"} {
			var p battlesPage
			decode(check("GET", list, token, "", 200), &p)
			hidden(list, find(p, battle.ID))
		}
		hidden("feed", feedBattle(getFeed("", token), battle.ID))
	}
	for _, token := range []string{"alice", "bob"} { // the author and the voter
		if b := get(token); b.Options[1].VotesCount == nil || *b.Options[1].VotesCount != 1 {
			t.Fatalf("%s does not see results: %+v", token, b)
		}
		if b := feedBattle(getFeed("?kind=battles", token), battle.ID); b.Options[1].VotesCount == nil || *b.Options[1].VotesCount != 1 {
			t.Fatalf("%s does not see results in the feed: %+v", token, b)
		}
	}
	if b := feedBattle(getFeed("", "bob"), battle.ID); b.ViewerOptionID != second {
		t.Fatalf("feed vote = %+v", b)
	}

	// Concurrent votes, two by the same user: one vote per user and exact counters.
	var wg sync.WaitGroup
	failures := make(chan string, 16)
	for i := range 16 {
		token, option := "carol", first
		if i%4 == 0 {
			token = "alice"
		}
		if i%2 == 0 {
			option = second
		}
		wg.Go(func() {
			if rec := send("PUT", path+"/vote", token, "application/json", []byte(vote(option))); rec.Code != 200 {
				failures <- rec.Body.String()
			}
		})
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Fatalf("concurrent vote: %s", msg)
	}
	if b := get("bob"); b.VotesCount != 3 || *b.Options[0].VotesCount+*b.Options[1].VotesCount != 3 {
		t.Fatalf("after concurrent votes = %+v", b)
	}
	if n := count(`SELECT COUNT(*) FROM battle_options o WHERE o.votes_count <>
		(SELECT COUNT(*) FROM battle_votes v WHERE v.battle_id = o.battle_id AND v.option_id = o.id)`); n != 0 {
		t.Fatalf("%d option counters differ from votes", n)
	}

	// Paging.
	var p1, p2 battlesPage
	decode(check("GET", "/battles?limit=1", "", "", 200), &p1)
	if len(p1.Items) != 1 || p1.Items[0].ID != other.ID || p1.NextCursor == "" {
		t.Fatalf("page 1 = %+v", p1)
	}
	decode(check("GET", "/battles?limit=1&cursor="+p1.NextCursor, "", "", 200), &p2)
	if len(p2.Items) != 1 || p2.Items[0].ID != battle.ID || p2.NextCursor != "" {
		t.Fatalf("page 2 = %+v", p2)
	}
	check("GET", "/battles?cursor=broken", "", "", 422)
	check("GET", "/battles?limit=51", "", "", 422)
	check("GET", "/profiles/"+alice.String()+"/battles?cursor="+p1.NextCursor, "", "", 422)
	check("GET", "/profiles/"+uuid.NewString()+"/battles", "", "", 404)
	check("GET", "/battles/not-a-uuid", "", "", 404)

	// Feed filters and sorts.
	kinds := func(p battlesFeed) string {
		out := make([]string, 0, len(p.Items))
		for _, item := range p.Items {
			out = append(out, item.Kind)
		}
		return strings.Join(out, ",")
	}
	for query, want := range map[string]string{
		"":              "battle,battle,review",
		"?kind=battles": "battle,battle",
		"?kind=reviews": "review",
		"?kind=lists":   "",
		"?type=manga":   "review",
		"?type=mixed":   "",
	} {
		if got := kinds(getFeed(query, "")); got != want {
			t.Fatalf("feed%s = %q, want %q", query, got, want)
		}
	}
	if got := kinds(getFeed("?mode=following", "carol")); got != "battle,review" {
		t.Fatalf("following = %q", got)
	}
	// 3 votes, then the review with 1 like and 1 view, then the battle without votes.
	for _, sort := range []string{"likes", "views"} {
		var order []string
		cursor := ""
		for range 3 {
			p := getFeed("?limit=1&sort="+sort+cursor, "")
			if len(p.Items) != 1 {
				t.Fatalf("sort=%s page = %+v", sort, p)
			}
			order = append(order, p.Items[0].ID)
			if p.NextCursor != nil {
				cursor = "&cursor=" + *p.NextCursor
			}
		}
		if want := []string{battle.ID, review.String(), other.ID}; strings.Join(order, ",") != strings.Join(want, ",") {
			t.Fatalf("sort=%s order = %v, want %v", sort, order, want)
		}
	}

	// Reports and moderation.
	report := `{"reasonCode":"` + reason + `"}`
	check("POST", path+"/reports", "", report, 401)
	check("POST", path+"/reports", "alice", report, 403)
	check("POST", path+"/reports", "bob", `{}`, 422)
	check("POST", path+"/reports", "bob", `{"reasonCode":"nope"}`, 422)
	var rep struct {
		ID string `json:"id"`
	}
	decode(check("POST", path+"/reports", "bob", report, 201), &rep)
	check("POST", path+"/reports", "bob", report, 409)
	check("GET", "/admin/battle-reports", "bob", "", 401)
	if s := check("GET", "/admin/battle-reports", "admin", "", 200).Body.String(); !strings.Contains(s, rep.ID) || !strings.Contains(s, "Что лучше?") {
		t.Fatalf("queue = %s", s)
	}
	check("POST", path+"/reports", "carol", report, 201)
	check("POST", "/admin/battles/"+battle.ID+"/hide", "bob", "", 401)
	check("POST", "/admin/battles/"+battle.ID+"/hide", "admin", "", 204)
	check("POST", "/admin/battles/"+uuid.NewString()+"/hide", "admin", "", 404)
	check("GET", path, "", "", 404)
	check("GET", path, "bob", "", 404)
	check("PUT", path+"/vote", "carol", vote(first), 404)
	check("POST", path+"/reports", "carol", report, 404)
	if b := get("alice"); b.Moderation != "hidden" {
		t.Fatalf("the author does not see moderation: %+v", b)
	}
	profile := "/profiles/" + alice.String() + "/battles"
	for token, want := range map[string]int{"": 0, "bob": 0, "alice": 1} {
		var p battlesPage
		decode(check("GET", profile, token, "", 200), &p)
		if len(p.Items) != want {
			t.Fatalf("hidden battle in the profile for %q: %+v", token, p)
		}
	}
	if got := kinds(getFeed("?kind=battles", "alice")); got != "battle" {
		t.Fatalf("hidden battle in the feed: %q", got)
	}
	check("POST", "/admin/battles/"+battle.ID+"/unhide", "admin", "", 204)
	if b := get("bob"); b.VotesCount != 3 || b.Moderation != "" {
		t.Fatalf("after unhide = %+v", b)
	}
	check("POST", "/admin/battle-reports/"+rep.ID+"/resolve", "admin", "", 200)
	check("POST", "/admin/battle-reports/"+rep.ID+"/resolve", "admin", "", 409)

	// Deletion.
	check("DELETE", path, "", "", 401)
	check("DELETE", path, "bob", "", 404)
	check("DELETE", path, "alice", "", 204)
	check("DELETE", path, "alice", "", 404)
	check("GET", path, "alice", "", 404)
	check("PUT", path+"/vote", "carol", vote(first), 404)
	if got := kinds(getFeed("?kind=battles", "")); got != "battle" {
		t.Fatalf("deleted battle in the feed: %q", got)
	}

	// The daily quota counts deleted battles and forgets those older than a day.
	exec(`INSERT INTO battles (id, author_id, question) SELECT gen_random_uuid(), $1, 'q' FROM generate_series(1, 18)`, alice)
	next := body(fromCatalog(work), own("Своё", small))
	check("POST", "/battles", "alice", next, 201)
	check("POST", "/battles", "alice", next, 429)
	exec(`UPDATE battles SET created_at = created_at - INTERVAL '25 hours' WHERE author_id = $1 AND question = 'q'`, alice)
	check("POST", "/battles", "alice", next, 201)

	// Bigger battles and an end need the subscription of the author.
	exec(`DELETE FROM battle_reports`)
	exec(`DELETE FROM battles`)
	exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at)
		VALUES ('yookassa', 'p1', $1, 9900, 'RUB', now() - interval '3 days', now() + interval '27 days')`, alice)
	sized := func(imageID string, n int, extra string) string {
		options := make([]string, n)
		for i := range options {
			options[i] = own("o", imageID)
		}
		return `{"question":"Что лучше?",` + extra + `"options":[` + strings.Join(options, ",") + `]}`
	}
	rejects(sized(small, 9, ""), "alice", "options", "too_many")
	bobs := upload("bob", noisePNG(t, 20))
	rejects(sized(bobs, 5, ""), "bob", "options", "ultimate_required")
	rejects(sized(bobs, 9, ""), "bob", "options", "too_many")
	rejects(sized(bobs, 2, `"durationDays":3,`), "bob", "durationDays", "ultimate_required")
	for _, days := range []string{"0", "2", "-1", "8"} {
		rejects(sized(small, 2, `"durationDays":`+days+`,`), "alice", "durationDays", "invalid")
	}
	if n := count(`SELECT COUNT(*) FROM battles`); n != 0 {
		t.Fatalf("refused battles stored: %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM media_images WHERE id = $1 AND attached_at IS NOT NULL`, bobs); n != 0 {
		t.Fatal("a refused battle attached its image")
	}
	for days, hours := range map[string]int{"1": 24, "3": 72, "7": 168} {
		var b battleObject
		decode(check("POST", "/battles", "alice", sized(small, 2, `"durationDays":`+days+`,`), 201), &b)
		if b.EndsAt == nil || b.EndsAt.Sub(b.CreatedAt) != time.Duration(hours)*time.Hour || b.Ended == nil || *b.Ended {
			t.Fatalf("%s days: %+v", days, b)
		}
	}
	exec(`DELETE FROM battles`)
	decode(check("POST", "/battles", "alice", sized(small, 8, `"durationDays":3,`), 201), &battle)
	path = "/battles/" + battle.ID
	if len(battle.Options) != 8 {
		t.Fatalf("options = %d", len(battle.Options))
	}
	first, second = battle.Options[0].ID, battle.Options[7].ID

	// The end of the subscription does not touch a battle that is already running.
	exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours'`)
	rejects(sized(small, 5, ""), "alice", "options", "ultimate_required")
	check("PUT", path+"/vote", "bob", vote(second), 200)
	everywhere := func(token string) map[string]battleObject {
		t.Helper()
		out := map[string]battleObject{"page": get(token), "feed": feedBattle(getFeed("", token), battle.ID)}
		for _, list := range []string{"/battles", profile} {
			var p battlesPage
			decode(check("GET", list, token, "", 200), &p)
			out[list] = find(p, battle.ID)
		}
		return out
	}
	for where, b := range everywhere("carol") {
		if b.EndsAt == nil || b.Ended == nil || *b.Ended || b.Options[7].VotesCount != nil {
			t.Fatalf("running battle in %s = %+v", where, b)
		}
	}

	// A vote that waits for the row while the battle ends comes too late.
	exec(`UPDATE battles SET ends_at = clock_timestamp() + INTERVAL '700 milliseconds' WHERE id = $1`, battle.ID)
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(ctx, `SELECT 1 FROM battles WHERE id = $1 FOR NO KEY UPDATE`, battle.ID); err != nil {
		t.Fatal(err)
	}
	late := make(chan *httptest.ResponseRecorder, 1)
	go func() { late <- send("PUT", path+"/vote", "carol", "application/json", []byte(vote(first))) }()
	time.Sleep(1200 * time.Millisecond)
	select {
	case rec := <-late:
		t.Fatalf("the vote did not wait for the lock: %d %s", rec.Code, rec.Body.String())
	default:
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if rec := <-late; rec.Code != 409 || !strings.Contains(rec.Body.String(), `"BATTLE_ENDED"`) {
		t.Fatalf("late vote: %d %s", rec.Code, rec.Body.String())
	}

	// After the end everyone sees the result and nobody votes, not even for the same option.
	for _, option := range []string{first, second} {
		if s := check("PUT", path+"/vote", "bob", vote(option), 409).Body.String(); !strings.Contains(s, `"BATTLE_ENDED"`) {
			t.Fatalf("vote after the end: %s", s)
		}
	}
	for _, token := range []string{"", "carol", "bob"} {
		for where, b := range everywhere(token) {
			if b.Ended == nil || !*b.Ended || b.VotesCount != 1 ||
				b.Options[0].VotesCount == nil || *b.Options[0].VotesCount != 0 || *b.Options[7].VotesCount != 1 {
				t.Fatalf("finished battle in %s for %q = %+v", where, token, b)
			}
		}
	}
	if n := count(`SELECT COUNT(*) FROM battle_votes WHERE battle_id = $1`, battle.ID); n != 1 {
		t.Fatalf("votes after the end = %d", n)
	}
}
