package read

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/platform/database"
	"review-api/migrations"
)

func TestTopByMediaIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "test_top_" + uuid.New().String()[:8]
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
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpToContext(ctx, db, ".", 19); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mediaID, otherID := uuid.New(), uuid.New()
	exec(`INSERT INTO media_objects (id,title,type,genre,release_year,release_status) VALUES ($1,'Matrix','movie','sci-fi',1999,'completed'),($2,'Other','movie',NULL,NULL,'announced')`, mediaID, otherID)
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var genre, status string
	var year int
	if err := pool.QueryRow(ctx, `SELECT info->>'genre',(info->>'releaseYear')::int,info->>'releaseStatus' FROM movies WHERE id=$1`, mediaID).Scan(&genre, &year, &status); err != nil {
		t.Fatal(err)
	}
	if genre != "sci-fi" || year != 1999 || status != "completed" {
		t.Fatalf("metadata lost: %s %d %s", genre, year, status)
	}
	for _, info := range []string{`{}`, `null`, `[]`, `{"releaseStatus":"bad"}`, `{"releaseStatus":null}`, `{"releaseStatus":"completed","releaseYear":1700}`, `{"releaseStatus":"completed","genre":1}`} {
		if _, err := pool.Exec(ctx, `UPDATE movies SET info=$1::json WHERE id=$2`, info, mediaID); err == nil {
			t.Fatalf("accepted invalid info: %s", info)
		}
	}
	voter := uuid.New()
	exec(`INSERT INTO users (id,telegram_id,first_name) VALUES ($1,100,'Voter')`, voter)
	var expected []uuid.UUID
	var newest uuid.UUID
	for i := 0; i < 9; i++ {
		author, review := uuid.New(), uuid.New()
		if i == 0 {
			newest = review
		}
		exec(`INSERT INTO users (id,telegram_id,first_name) VALUES ($1,$2,'Author')`, author, i+1)
		target, publication := mediaID, "published"
		if i == 7 {
			publication = "draft"
		}
		if i == 8 {
			target = otherID
		}
		exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status,likes_count,created_at) VALUES ($1,$2,'movie',$3,'Review',8,$4,$5,'2026-01-01'::timestamptz - $5::int * interval '1 second')`, review, author, target, publication, i)
		for j := 0; j < i; j++ {
			user := uuid.New()
			exec(`INSERT INTO users (id,telegram_id,first_name) VALUES ($1,$2,'Liker')`, user, 1000+i*10+j)
			exec(`INSERT INTO review_votes (review_id,user_id,is_like) VALUES ($1,$2,true)`, review, user)
		}
		if i >= 2 && i <= 6 {
			expected = append([]uuid.UUID{review}, expected...)
		}
	}
	exec(`INSERT INTO review_votes (review_id,user_id,is_like) VALUES ($1,$2,false)`, expected[0], voter)
	// Same UUID in another type table is another work: its reviews never leak into the movie's top.
	mangaAuthor, mangaReview := uuid.New(), uuid.New()
	exec(`INSERT INTO manga (id,title,info) VALUES ($1,'Twin','{"releaseStatus":"ongoing"}')`, mediaID)
	exec(`INSERT INTO users (id,telegram_id,first_name) VALUES ($1,999,'Manga')`, mangaAuthor)
	exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status,likes_count) VALUES ($1,$2,'manga',$3,'Manga',9,'published',100)`, mangaReview, mangaAuthor, mediaID)
	movie := catalogcontract.Key{Type: "movie", ID: mediaID}
	repo := NewReviewRepository(pool)
	items, err := repo.TopByMedia(ctx, movie, voter)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 {
		t.Fatalf("got %d reviews", len(items))
	}
	for i, item := range items {
		if item.ID != expected[i] || item.LikesCount != int64(6-i) || item.Status != "published" {
			t.Fatalf("item %d = %+v", i, item)
		}
	}
	if items[0].ViewerIsLike == nil || *items[0].ViewerIsLike {
		t.Fatal("viewer dislike missing")
	}
	if items[0].MediaObject.Type != "movie" || items[0].MediaObject.Title != "Matrix" {
		t.Fatalf("media object: %+v", items[0].MediaObject)
	}
	items, err = repo.TopByMedia(ctx, catalogcontract.Key{Type: "manga", ID: mediaID}, uuid.Nil)
	if err != nil || len(items) != 1 || items[0].ID != mangaReview || items[0].MediaObject.Title != "Twin" {
		t.Fatalf("manga top: %+v %v", items, err)
	}
	for _, key := range []catalogcontract.Key{{Type: "movie", ID: uuid.New()}, {Type: "book", ID: mediaID}} {
		if _, err := repo.TopByMedia(ctx, key, uuid.Nil); !errors.Is(err, contract.ErrNotFound) {
			t.Fatalf("missing media %+v: %v", key, err)
		}
	}
	empty := uuid.New()
	exec(`INSERT INTO movies (id,title,info) VALUES ($1,'Empty','{"releaseStatus":"announced"}')`, empty)
	items, err = repo.TopByMedia(ctx, catalogcontract.Key{Type: "movie", ID: empty}, uuid.Nil)
	if err != nil || len(items) != 0 {
		t.Fatalf("empty: %+v %v", items, err)
	}
	// Equal likes use creation time, then UUID as a deterministic tie breaker.
	exec(`UPDATE reviews SET likes_count=0 WHERE reviewable_type='movie' AND reviewable_id=$1`, mediaID)
	items, err = repo.TopByMedia(ctx, movie, uuid.Nil)
	if err != nil || len(items) != 5 || items[0].ID != newest {
		t.Fatalf("creation time tie breaker: %+v %v", items, err)
	}
	exec(`UPDATE reviews SET likes_count=0,created_at='2026-01-01' WHERE reviewable_type='movie' AND reviewable_id=$1`, mediaID)
	items, err = repo.TopByMedia(ctx, movie, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID.String() <= items[i].ID.String() {
			t.Fatal("unstable tie order")
		}
	}
	// Rollback merges type tables and refuses a duplicate id.
	exec(`DELETE FROM reviews WHERE id=$1`, mangaReview)
	exec(`DELETE FROM manga WHERE id=$1`, mediaID)
	if err := goose.DownToContext(ctx, db, ".", 19); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT genre,release_year,release_status FROM media_objects WHERE id=$1`, mediaID).Scan(&genre, &year, &status); err != nil {
		t.Fatal(err)
	}
	if genre != "sci-fi" || year != 1999 || status != "completed" {
		t.Fatal("rollback lost metadata")
	}
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
}
