package database_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/platform/database"
)

// versionBeforeSplit is the last migration that still has media_objects.
const versionBeforeSplit = 37

// catalogPool returns a pool bound to a fresh schema migrated up to versionBeforeSplit,
// so a test can seed media_objects before the split runs. The schema is dropped afterwards.
func catalogPool(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "test_catalog_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateDownTo(ctx, pool, versionBeforeSplit); err != nil {
		t.Fatal(err)
	}
	return pool
}

type sqlHelper struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
}

func (h sqlHelper) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.pool.Exec(h.ctx, sql, args...); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

// wantErr checks SQLSTATE and, when constraint is not empty, the constraint name.
func (h sqlHelper) wantErr(code, constraint, sql string, args ...any) {
	h.t.Helper()
	_, err := h.pool.Exec(h.ctx, sql, args...)
	assertPgErr(h.t, err, code, constraint)
}

func (h sqlHelper) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.pool.QueryRow(h.ctx, sql, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (h sqlHelper) exists(table string) bool {
	h.t.Helper()
	var ok bool
	if err := h.pool.QueryRow(h.ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok); err != nil {
		h.t.Fatal(err)
	}
	return ok
}

func assertPgErr(t *testing.T, err error, code, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("err = %v, want SQLSTATE %s", err, code)
	}
	if constraint != "" && pgErr.ConstraintName != constraint {
		t.Fatalf("constraint = %q, want %q (%v)", pgErr.ConstraintName, constraint, err)
	}
}

const (
	fkViolation     = "23503"
	uniqueViolation = "23505"
	checkViolation  = "23514"
	infoCompleted   = `{"releaseStatus":"completed"}`
)

func newUser(h sqlHelper) uuid.UUID {
	id := uuid.New()
	h.exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'Ann')`, id, time.Now().UnixNano()%1_000_000_000+1)
	return id
}

// newTemplate creates a template with one version and returns their ids.
func newTemplate(h sqlHelper, author uuid.UUID, typeCode string) (tpl, ver uuid.UUID) {
	tpl, ver = uuid.New(), uuid.New()
	h.exec(`INSERT INTO list_templates (id, author_id, type_code, title) VALUES ($1, $2, $3, 'T')`, tpl, author, typeCode)
	h.exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title) VALUES ($1, $2, 1, $3, $4, 'tiers', 'T')`, ver, tpl, author, typeCode)
	return tpl, ver
}

func TestCatalogSplitMovesData(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}

	user := newUser(h)
	movie1, movie2, manga := uuid.New(), uuid.New(), uuid.New()
	h.exec(`INSERT INTO media_objects (id, type, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at) VALUES
		($1, 'movie', 'Дюна', 'Dune', '{"releaseStatus":"completed","releaseYear":2021}', 'https://cdn.example/dune.jpg', 'tmdb', '438631', $4, '2024-01-02T03:04:05Z', '2024-02-02T03:04:05Z'),
		($2, 'movie', 'Матрица', NULL, '{"releaseStatus":"completed"}', NULL, NULL, NULL, NULL, '2024-03-01T00:00:00Z', '2024-03-01T00:00:00Z'),
		($3, 'manga', 'Берсерк', 'Berserk', '{"releaseStatus":"ongoing","genre":"dark fantasy"}', NULL, 'shikimori', '2', NULL, '2024-04-01T00:00:00Z', '2024-04-05T00:00:00Z')`,
		movie1, movie2, manga, user)
	review := uuid.New()
	h.exec(`INSERT INTO reviews (id, author_id, media_object_id, title, rating) VALUES ($1, $2, $3, 'Отлично', 9)`, review, user, movie1)
	tpl, ver := newTemplate(h, user, "movie")
	item := uuid.New()
	h.exec(`INSERT INTO list_template_items (template_id, id, position, title, media_object_id) VALUES ($1, $2, 0, 'Дюна', $3), ($1, $4, 1, 'Своё', NULL)`, tpl, item, movie1, uuid.New())
	h.exec(`INSERT INTO list_template_version_items (version_id, item_id, position, title, media_object_id, image_url) VALUES ($1, $2, 0, 'Дюна', $3, 'https://cdn.example/dune.jpg')`, ver, item, movie1)

	before := func(typeCode string) string {
		var s string
		q := `SELECT COALESCE(string_agg(row(id, title, original_title, info::jsonb::text, poster_url, external_source, external_id, created_by, created_at, updated_at)::text, '|' ORDER BY id), '') FROM media_objects WHERE type = $1`
		if err := h.pool.QueryRow(ctx, q, typeCode).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	after := func(table string) string {
		var s string
		// Later migrations move info.genre into genres; fold it back to compare with media_objects.
		q := `SELECT COALESCE(string_agg(row(id, title, original_title,
			(info || CASE WHEN cardinality(genres) > 0 THEN jsonb_build_object('genre', genres[1]) ELSE '{}'::jsonb END)::text,
			poster_url, external_source, external_id, created_by, created_at, updated_at)::text, '|' ORDER BY id), '') FROM ` + table
		if err := h.pool.QueryRow(ctx, q).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	wantMovies, wantManga := before("movie"), before("manga")

	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	if n := h.count(`SELECT count(*) FROM movies`); n != 2 {
		t.Fatalf("movies = %d, want 2", n)
	}
	if n := h.count(`SELECT count(*) FROM manga`); n != 1 {
		t.Fatalf("manga = %d, want 1", n)
	}
	if got := after("movies"); got != wantMovies {
		t.Fatalf("movies:\n got %s\nwant %s", got, wantMovies)
	}
	if got := after("manga"); got != wantManga {
		t.Fatalf("manga:\n got %s\nwant %s", got, wantManga)
	}
	if n := h.count(`SELECT count(*) FROM catalog_items WHERE (type, id) IN (('movie', $1::uuid), ('movie', $2::uuid), ('manga', $3::uuid))`, movie1, movie2, manga); n != 3 {
		t.Fatalf("catalog_items = %d, want 3", n)
	}
	if h.exists("media_objects") {
		t.Fatal("media_objects still exists")
	}

	var (
		typ *string
		id  *uuid.UUID
	)
	check := func(what, sql string, args ...any) {
		t.Helper()
		if err := h.pool.QueryRow(ctx, sql, args...).Scan(&typ, &id); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if typ == nil || *typ != "movie" || id == nil || *id != movie1 {
			t.Fatalf("%s: pair = (%v, %v), want (movie, %s)", what, typ, id, movie1)
		}
	}
	check("review", `SELECT reviewable_type, reviewable_id FROM reviews WHERE id = $1`, review)
	check("template item", `SELECT reviewable_type, reviewable_id FROM list_template_items WHERE template_id = $1 AND id = $2`, tpl, item)
	check("version item", `SELECT reviewable_type, reviewable_id FROM list_template_version_items WHERE version_id = $1 AND item_id = $2`, ver, item)
	if n := h.count(`SELECT count(*) FROM list_template_items WHERE template_id = $1 AND reviewable_type IS NULL AND reviewable_id IS NULL`, tpl); n != 1 {
		t.Fatalf("manual items = %d, want 1", n)
	}
}

func TestCatalogSplitRejectsUnknownType(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}

	h.exec(`INSERT INTO review_types (code, label, sort_order) VALUES ('opera', 'Опера', 999)`)
	err := database.MigrateUp(ctx, h.pool)
	if err == nil || !strings.Contains(err.Error(), "unknown review type opera") {
		t.Fatalf("up with unknown type: %v", err)
	}
	if !h.exists("media_objects") {
		t.Fatal("media_objects dropped despite the failed migration")
	}
	if h.exists("movies") {
		t.Fatal("movies created despite the failed migration")
	}
}

func TestReviewableIntegrity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	user := newUser(h)
	movie, free, manga := uuid.New(), uuid.New(), uuid.New()
	h.exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'Дюна', $3), ($2, 'Матрица', $3)`, movie, free, infoCompleted)
	h.exec(`INSERT INTO manga (id, title, info) VALUES ($1, 'Берсерк', $2)`, manga, infoCompleted)

	// A reference must point to a row of the table of its own type.
	const insertReview = `INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating) VALUES ($1, $2, $3, $4, 'T', 8)`
	h.wantErr(fkViolation, "reviews_reviewable_fkey", insertReview, uuid.New(), user, "movie", manga)
	h.wantErr(fkViolation, "reviews_reviewable_fkey", insertReview, uuid.New(), user, "movie", uuid.New())
	h.wantErr(fkViolation, "", insertReview, uuid.New(), user, "opera", movie)
	review := uuid.New()
	h.exec(insertReview, review, user, "movie", movie)
	h.wantErr(fkViolation, "reviews_reviewable_fkey", `UPDATE reviews SET reviewable_id = $2 WHERE id = $1`, review, manga)
	h.wantErr(uniqueViolation, "reviews_author_reviewable_uidx", insertReview, uuid.New(), user, "movie", movie)

	tpl, ver := newTemplate(h, user, "movie")
	const insertItem = `INSERT INTO list_template_items (template_id, id, position, title, reviewable_type, reviewable_id) VALUES ($1, $2, $3, 'T', $4, $5)`
	const insertVersionItem = `INSERT INTO list_template_version_items (version_id, item_id, position, title, reviewable_type, reviewable_id, image_url) VALUES ($1, $2, $3, 'T', $4, $5, '/x.png')`
	h.wantErr(fkViolation, "list_template_items_reviewable_fkey", insertItem, tpl, uuid.New(), 5, "movie", manga)
	h.wantErr(fkViolation, "list_template_version_items_reviewable_fkey", insertVersionItem, ver, uuid.New(), 5, "movie", manga)
	h.wantErr(checkViolation, "list_template_items_reviewable_pair_chk", insertItem, tpl, uuid.New(), 5, "movie", nil)
	h.wantErr(checkViolation, "list_template_version_items_reviewable_pair_chk", insertVersionItem, ver, uuid.New(), 5, nil, movie)

	// Deleting a work with reviews is refused, like the former foreign key without ON DELETE.
	h.wantErr(fkViolation, "catalog_item_reviews_fkey", `DELETE FROM movies WHERE id = $1`, movie)

	// Deleting a work without reviews unlinks list items and keeps their snapshots.
	item := uuid.New()
	h.exec(insertItem, tpl, item, 0, "movie", free)
	h.wantErr(uniqueViolation, "list_template_items_reviewable_uidx", insertItem, tpl, uuid.New(), 1, "movie", free)
	h.exec(insertVersionItem, ver, item, 0, "movie", free)
	h.exec(insertItem, tpl, uuid.New(), 2, "movie", movie)
	h.exec(`DELETE FROM movies WHERE id = $1`, free)
	if n := h.count(`SELECT count(*) FROM list_template_items WHERE template_id = $1 AND id = $2 AND reviewable_type IS NULL AND reviewable_id IS NULL AND title = 'T'`, tpl, item); n != 1 {
		t.Fatal("template item still linked after the work was deleted")
	}
	if n := h.count(`SELECT count(*) FROM list_template_version_items WHERE version_id = $1 AND item_id = $2 AND reviewable_type IS NULL AND reviewable_id IS NULL`, ver, item); n != 1 {
		t.Fatal("version item still linked after the work was deleted")
	}
	if n := h.count(`SELECT count(*) FROM list_template_items WHERE reviewable_id = $1`, movie); n != 1 {
		t.Fatal("unrelated item lost its link")
	}

	// The id of a work never changes: references are not cascaded.
	h.wantErr(checkViolation, "movies_id_immutable", `UPDATE movies SET id = $2 WHERE id = $1`, movie, uuid.New())
	h.exec(`UPDATE movies SET title = 'Дюна 2' WHERE id = $1`, movie)
}

func TestReviewableDeleteRace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, context.Background())}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	user := newUser(h)
	movie := uuid.New()
	h.exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'Дюна', $2)`, movie, infoCompleted)

	tx1, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback(context.Background()) }()
	if _, err := tx1.Exec(ctx, `INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating) VALUES ($1, $2, 'movie', $3, 'T', 8)`, uuid.New(), user, movie); err != nil {
		t.Fatal(err)
	}

	conn2, err := h.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Release()
	var pid2 int32
	if err := conn2.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid2); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := conn2.Exec(ctx, `DELETE FROM movies WHERE id = $1`, movie)
		done <- err
	}()

	// The delete waits for the key-share lock taken by the uncommitted review.
	for {
		var waiting bool
		if err := h.pool.QueryRow(ctx, `SELECT COALESCE(wait_event_type = 'Lock', false) FROM pg_stat_activity WHERE pid = $1`, pid2).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("delete finished before the review was committed: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}

	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		assertPgErr(t, err, fkViolation, "catalog_item_reviews_fkey")
	case <-ctx.Done():
		t.Fatal("delete still blocked after commit")
	}
	if n := h.count(`SELECT count(*) FROM movies WHERE id = $1`, movie); n != 1 {
		t.Fatal("movie with a review was deleted")
	}
}

func TestCatalogSplitExternalIDPerTable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	h.exec(`INSERT INTO manga (id, title, info, external_source, external_id) VALUES ($1, 'A', $2, 'shikimori', '7')`, uuid.New(), infoCompleted)
	h.exec(`INSERT INTO manhwa (id, title, info, external_source, external_id) VALUES ($1, 'A', $2, 'shikimori', '7')`, uuid.New(), infoCompleted)
	h.wantErr(uniqueViolation, "manga_external_uidx", `INSERT INTO manga (id, title, info, external_source, external_id) VALUES ($1, 'B', $2, 'shikimori', '7')`, uuid.New(), infoCompleted)
	h.wantErr(checkViolation, "manga_external_pair_chk", `INSERT INTO manga (id, title, info, external_source) VALUES ($1, 'B', $2, 'shikimori')`, uuid.New(), infoCompleted)
	h.wantErr(checkViolation, "manga_info_chk", `INSERT INTO manga (id, title, info) VALUES ($1, 'B', '{}')`, uuid.New())
	h.wantErr(checkViolation, "manga_poster_chk", `INSERT INTO manga (id, title, info, poster_url) VALUES ($1, 'B', $2, 'http://x.example/p.jpg')`, uuid.New(), infoCompleted)
}

func TestCatalogSplitDownUp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}

	user := newUser(h)
	movie := uuid.New()
	h.exec(`INSERT INTO media_objects (id, type, title, original_title, info, external_source, external_id, created_by, updated_at) VALUES ($1, 'movie', 'Дюна', 'Dune', $2, 'tmdb', '1', $3, '2024-01-01T00:00:00Z')`, movie, infoCompleted, user)
	review := uuid.New()
	h.exec(`INSERT INTO reviews (id, author_id, media_object_id, title, rating) VALUES ($1, $2, $3, 'T', 9)`, review, user, movie)
	tpl, ver := newTemplate(h, user, "movie")
	item := uuid.New()
	h.exec(`INSERT INTO list_template_items (template_id, id, position, title, media_object_id) VALUES ($1, $2, 0, 'Дюна', $3)`, tpl, item, movie)
	h.exec(`INSERT INTO list_template_version_items (version_id, item_id, position, title, media_object_id, image_url) VALUES ($1, $2, 0, 'Дюна', $3, '/x.png')`, ver, item, movie)

	const mediaRow = `SELECT count(*) FROM media_objects WHERE id = $1 AND type = 'movie' AND title = 'Дюна' AND original_title = 'Dune'
		AND external_source = 'tmdb' AND external_id = '1' AND created_by = $2 AND updated_at = '2024-01-01T00:00:00Z'`
	const linked = `SELECT (SELECT count(*) FROM reviews WHERE id = $1 AND media_object_id = $2)
		+ (SELECT count(*) FROM list_template_items WHERE id = $3 AND media_object_id = $2)
		+ (SELECT count(*) FROM list_template_version_items WHERE item_id = $3 AND media_object_id = $2)`

	for round := 0; round < 2; round++ {
		if err := database.MigrateUp(ctx, h.pool); err != nil {
			t.Fatalf("round %d up: %v", round, err)
		}
		if n := h.count(`SELECT count(*) FROM movies WHERE id = $1`, movie); n != 1 {
			t.Fatalf("round %d: movie missing after up", round)
		}
		if err := database.MigrateDownTo(ctx, h.pool, versionBeforeSplit); err != nil {
			t.Fatalf("round %d down: %v", round, err)
		}
		if n := h.count(mediaRow, movie, user); n != 1 {
			t.Fatalf("round %d: media_objects row not restored", round)
		}
		if n := h.count(linked, review, movie, item); n != 3 {
			t.Fatalf("round %d: links restored = %d, want 3", round, n)
		}
		if h.exists("movies") || h.exists("catalog_items") {
			t.Fatalf("round %d: per-type objects left after down", round)
		}
	}

	// The restored foreign keys behave like before the split.
	h.wantErr(fkViolation, "reviews_media_object_id_fkey", `DELETE FROM media_objects WHERE id = $1`, movie)

	// Rollback is refused when the per-type tables cannot be merged back.
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO manga (id, title, info, external_source, external_id) VALUES ($1, 'A', $2, 'shikimori', '7')`, uuid.New(), infoCompleted)
	h.exec(`INSERT INTO manhwa (id, title, info, external_source, external_id) VALUES ($1, 'A', $2, 'shikimori', '7')`, uuid.New(), infoCompleted)
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeSplit); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("down with duplicate externals: %v", err)
	}
	if !h.exists("movies") || h.exists("media_objects") {
		t.Fatal("failed down changed the schema")
	}
	h.exec(`DELETE FROM manhwa`)
	shared := uuid.New()
	h.exec(`INSERT INTO books (id, title, info) VALUES ($1, 'A', $2)`, shared, infoCompleted)
	h.exec(`INSERT INTO comics (id, title, info) VALUES ($1, 'A', $2)`, shared, infoCompleted)
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeSplit); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("down with duplicate ids: %v", err)
	}
	h.exec(`DELETE FROM comics`)
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeSplit); err != nil {
		t.Fatal(err)
	}
}

// catalogTables mirrors the catalog repository table map, which lives in an internal package.
var catalogTables = map[string]string{
	"manga": "manga", "manhwa": "manhwa", "manhua": "manhua", "light_novel": "light_novels",
	"comic": "comics", "book": "books", "series": "series", "movie": "movies",
	"dorama": "doramas", "anime_series": "anime_series", "anime_movie": "anime_movies",
	"cartoon_series": "cartoon_series", "cartoon_movie": "cartoon_movies", "game": "games",
}

// TestCatalogTypesCoveredBySQL checks that every contract type has a table, is known to
// catalog_item_lock and is visible in the catalog_items view.
func TestCatalogTypesCoveredBySQL(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	types := catalogcontract.Types()
	if len(types) != len(catalogTables) {
		t.Fatalf("contract has %d types, test map has %d", len(types), len(catalogTables))
	}
	for _, code := range types {
		table, ok := catalogTables[code]
		if !ok {
			t.Fatalf("type %q has no table in the test map", code)
		}
		id := uuid.New()
		// table comes from the constant map above, never from input.
		h.exec(`INSERT INTO `+table+` (id, title, info) VALUES ($1, 'T', $2)`, id, infoCompleted)

		var locked bool
		if err := h.pool.QueryRow(ctx, `SELECT catalog_item_lock($1, $2)`, code, id).Scan(&locked); err != nil {
			t.Fatalf("%s: catalog_item_lock: %v", code, err)
		}
		if !locked {
			t.Errorf("%s: catalog_item_lock = false for an existing row", code)
		}
		if n := h.count(`SELECT count(*) FROM catalog_items WHERE type = $1 AND id = $2`, code, id); n != 1 {
			t.Errorf("%s: catalog_items rows = %d, want 1", code, n)
		}
	}
}
