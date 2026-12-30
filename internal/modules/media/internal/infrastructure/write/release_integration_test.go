package write_test

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/media/internal/application/ports"
	"review-api/internal/modules/media/internal/infrastructure/write"
	"review-api/internal/platform/database"
	"review-api/internal/platform/transaction"
)

type fixture struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	repo  *write.Repository
	owner uuid.UUID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "test_release_" + uuid.New().String()[:8]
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
	f := fixture{t: t, ctx: ctx, pool: pool, repo: write.NewRepository(pool), owner: uuid.New()}
	f.exec(`INSERT INTO users (id, telegram_id, first_name, photo_url) VALUES ($1, 1, 'Ann', 'https://t.me/a.jpg')`, f.owner)
	return f
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// upload stores an image uploaded 90 days ago and attached since then.
func (f fixture) upload() uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	err := f.repo.Insert(f.ctx, ports.ImageRecord{
		ID: id, OwnerID: f.owner, StorageKey: "images/" + id.String() + ".webp", ContentType: "image/webp",
		SizeBytes: 100, Width: 10, Height: 10, CreatedAt: time.Now().UTC().Add(-90 * 24 * time.Hour),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.attach(id, 1)
	return id
}

func (f fixture) attach(id uuid.UUID, want int) {
	f.t.Helper()
	if got, err := f.repo.Attach(f.ctx, f.owner, []uuid.UUID{id}); err != nil || len(got) != want {
		f.t.Fatalf("attach: %v %v, want %d", got, err, want)
	}
}

func (f fixture) release(owner uuid.UUID, ids ...uuid.UUID) {
	f.t.Helper()
	if err := f.repo.Release(f.ctx, owner, ids); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) releasedLongAgo() {
	f.exec(`UPDATE media_images SET released_at = now() - interval '25 hours' WHERE released_at IS NOT NULL`)
}

// collectable lists what the worker would delete now.
func (f fixture) collectable() []uuid.UUID {
	f.t.Helper()
	var ids []uuid.UUID
	err := transaction.NewPgxManager(f.pool).WithinTransaction(f.ctx, func(ctx context.Context) error {
		items, err := f.repo.LockUnattached(ctx, time.Now().UTC().Add(-24*time.Hour), 100)
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return ids
}

func TestReleasedImageLivesOneDay(t *testing.T) {
	f := newFixture(t)
	id := f.upload()
	f.release(f.owner, id)
	if got := f.collectable(); len(got) != 0 {
		t.Fatalf("collected right after the release: %v", got)
	}
	f.releasedLongAgo()
	if got := f.collectable(); !slices.Equal(got, []uuid.UUID{id}) {
		t.Fatalf("collectable = %v, want %v", got, id)
	}

	f.attach(id, 1)
	var released bool
	if err := f.pool.QueryRow(f.ctx, `SELECT released_at IS NOT NULL OR attached_at IS NULL FROM media_images WHERE id = $1`, id).Scan(&released); err != nil || released {
		t.Fatalf("an attached image must not stay released: %v %v", released, err)
	}
	if got := f.collectable(); len(got) != 0 {
		t.Fatalf("collected after a new attach: %v", got)
	}

	f.release(uuid.New(), id)
	f.releasedLongAgo()
	if got := f.collectable(); len(got) != 0 {
		t.Fatalf("someone else released the image: %v", got)
	}
}

func TestDayCountsFromTheLastRemoval(t *testing.T) {
	f := newFixture(t)
	id := f.upload()
	f.exec(`UPDATE users SET avatar_image_id = $1`, id)
	f.release(f.owner, id)
	f.releasedLongAgo()
	// The second place lets the image go long after the first one.
	f.exec(`UPDATE users SET avatar_image_id = NULL`)
	f.release(f.owner, id)
	if got := f.collectable(); len(got) != 0 {
		t.Fatalf("collected right after the last removal: %v", got)
	}
	f.releasedLongAgo()
	if got := f.collectable(); !slices.Equal(got, []uuid.UUID{id}) {
		t.Fatalf("collectable = %v, want %v", got, id)
	}
}

func TestUsedImageIsNeverCollected(t *testing.T) {
	f := newFixture(t)
	unused := f.upload()
	inItem, inVersion, inBattle, inAvatar, inBody, inDraft := f.upload(), f.upload(), f.upload(), f.upload(), f.upload(), f.upload()
	url := func(id uuid.UUID) string { return "/storage/images/" + id.String() + ".webp" }
	img := func(id uuid.UUID) string { return `<p>a</p><img src="` + url(id) + `" width="10" height="10">` }

	template, version, battle, work := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.exec(`INSERT INTO list_templates (id, author_id, type_code, title) VALUES ($1, $2, 'manga', 'T')`, template, f.owner)
	f.exec(`INSERT INTO list_template_items (template_id, id, position, title, image_id, image_url) VALUES ($1, gen_random_uuid(), 0, 'A', $2, $3)`, template, inItem, url(inItem))
	f.exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title) VALUES ($1, $2, 1, $3, 'manga', 'tiers', 'T')`, version, template, f.owner)
	f.exec(`INSERT INTO list_template_version_items (version_id, item_id, position, title, image_url) VALUES ($1, gen_random_uuid(), 0, 'A', $2)`, version, url(inVersion))
	f.exec(`INSERT INTO battles (id, author_id, question) VALUES ($1, $2, 'Q')`, battle, f.owner)
	f.exec(`INSERT INTO battle_options (battle_id, id, position, title, image_id, image_url) VALUES ($1, gen_random_uuid(), 0, 'A', $2, $3)`, battle, inBattle, url(inBattle))
	f.exec(`UPDATE users SET avatar_image_id = $1`, inAvatar)
	f.exec(`INSERT INTO manga (id, title, info) VALUES ($1, 'Berserk', '{"releaseStatus":"completed"}')`, work)
	f.exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, body, draft_body) VALUES (gen_random_uuid(), $1, 'manga', $2, '', $3, $4)`,
		f.owner, work, img(inBody), img(inDraft))

	f.release(f.owner, unused, inItem, inVersion, inBattle, inAvatar, inBody, inDraft)
	f.releasedLongAgo()
	if got := f.collectable(); !slices.Equal(got, []uuid.UUID{unused}) {
		t.Fatalf("collectable = %v, want only %v (item %v, version %v, battle %v, avatar %v, body %v, draft %v)",
			got, unused, inItem, inVersion, inBattle, inAvatar, inBody, inDraft)
	}
}

func TestRemovedImage(t *testing.T) {
	f := newFixture(t)
	id := f.upload()
	f.exec(`UPDATE users SET avatar_image_id = $1`, id)
	f.exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at)
		VALUES ('yookassa', 'p', $1, 9900, 'RUB', now() - interval '30 days', now() + interval '1 day')`, f.owner)
	photo := func() (url string) {
		t.Helper()
		if err := f.pool.QueryRow(f.ctx, `SELECT user_photo(u) FROM users u`).Scan(&url); err != nil {
			t.Fatal(err)
		}
		return url
	}
	if got, want := photo(), "/storage/images/"+id.String()+".webp"; got != want {
		t.Fatalf("subscriber's photo = %s, want %s", got, want)
	}
	f.exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours'`)
	if got := photo(); got != "https://t.me/a.jpg" {
		t.Fatalf("photo after the subscription = %s", got)
	}
	f.exec(`UPDATE ultimate_payments SET expires_at = now() + interval '1 day'`)

	for range 2 {
		key, err := f.repo.MarkRemoved(f.ctx, id)
		if err != nil || key != "images/"+id.String()+".webp" {
			t.Fatalf("mark removed: %q %v", key, err)
		}
	}
	if got := photo(); got != "https://t.me/a.jpg" {
		t.Fatalf("removed avatar is still shown: %s", got)
	}
	f.attach(id, 0)
}
