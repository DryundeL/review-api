package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/migrations"
)

// testDB is a temporary schema migrated on demand.
type testDB struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	db   *sql.DB
}

func newTestDB(t *testing.T) *testDB {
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
	schema := "test_billing_" + uuid.New().String()[:8]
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
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	return &testDB{t: t, ctx: ctx, pool: pool, db: db}
}

func (d *testDB) up(version int64) {
	d.t.Helper()
	if err := goose.UpToContext(d.ctx, d.db, ".", version); err != nil {
		d.t.Fatal(err)
	}
	current, err := goose.GetDBVersionContext(d.ctx, d.db)
	if err != nil {
		d.t.Fatal(err)
	}
	if current != version {
		d.t.Fatalf("database version = %d, want %d", current, version)
	}
}

func (d *testDB) down(version int64) {
	d.t.Helper()
	if err := goose.DownToContext(d.ctx, d.db, ".", version); err != nil {
		d.t.Fatal(err)
	}
}

func (d *testDB) exec(query string, args ...any) {
	d.t.Helper()
	if _, err := d.pool.Exec(d.ctx, query, args...); err != nil {
		d.t.Fatalf("%s: %v", query, err)
	}
}

func (d *testDB) count(query string, args ...any) int {
	d.t.Helper()
	var n int
	if err := d.pool.QueryRow(d.ctx, query, args...).Scan(&n); err != nil {
		d.t.Fatalf("%s: %v", query, err)
	}
	return n
}

func (d *testDB) user(telegramID int) uuid.UUID {
	d.t.Helper()
	id := uuid.New()
	d.exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'User')`, id, telegramID)
	return id
}

// pay stores a card payment that ends the given number of hours from now.
func (d *testDB) pay(user uuid.UUID, hours int, refunded bool) {
	d.t.Helper()
	d.exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at, refunded_at)
		VALUES ('yookassa', $1, $2, 9900, 'RUB', now() - interval '30 days', now() + make_interval(hours => $3),
			CASE WHEN $4 THEN now() END)`, uuid.NewString(), user, hours, refunded)
}

// cosmetics returns the visible equipped codes, "" for a hidden or empty slot.
func (d *testDB) cosmetics(user uuid.UUID) [5]string {
	d.t.Helper()
	var c [5]string
	if err := d.pool.QueryRow(d.ctx, `SELECT COALESCE(background, ''), COALESCE(avatar_frame, ''), COALESCE(backdrop, ''),
		COALESCE(nameplate, ''), COALESCE(badge, '') FROM author_cosmetics WHERE user_id = $1`, user,
	).Scan(&c[0], &c[1], &c[2], &c[3], &c[4]); err != nil {
		d.t.Fatal(err)
	}
	return c
}

func TestUltimateMigration(t *testing.T) {
	d := newTestDB(t)
	d.up(55)

	if n := d.count(`SELECT COUNT(*) FROM shop_items WHERE ultimate_only`); n != 26 {
		t.Fatalf("ultimate items = %d, want 26", n)
	}
	if n := d.count(`SELECT COUNT(*) FROM shop_items WHERE ultimate_only AND price = 0`); n != 26 {
		t.Fatalf("free ultimate items = %d, want 26", n)
	}
	rows, err := d.pool.Query(d.ctx, `SELECT code FROM shop_items WHERE kind = 'badge' AND ultimate_only ORDER BY sort_order`)
	if err != nil {
		t.Fatal(err)
	}
	var badges, want []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			t.Fatal(err)
		}
		badges = append(badges, code)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, typeCode := range catalogcontract.Types() {
		want = append(want, "badge_"+typeCode)
	}
	if !slices.Equal(badges, want) {
		t.Fatalf("badges = %v, want %v", badges, want)
	}

	for i, tc := range []struct {
		name     string
		hours    int
		refunded bool
		want     int
	}{
		{"paid", 1, false, 1},
		{"within grace day", -23, false, 1},
		{"after grace day", -25, false, 0},
		{"refunded", 1, true, 0},
	} {
		user := d.user(i + 1)
		d.pay(user, tc.hours, tc.refunded)
		if n := d.count(`SELECT COUNT(*) FROM ultimate_users WHERE user_id = $1`, user); n != tc.want {
			t.Errorf("%s: ultimate_users rows = %d, want %d", tc.name, n, tc.want)
		}
	}
	twice := d.user(10)
	d.pay(twice, 1, false)
	d.pay(twice, 48, false)
	if n := d.count(`SELECT COUNT(*) FROM ultimate_users WHERE user_id = $1`, twice); n != 1 {
		t.Errorf("two active payments: rows = %d, want 1", n)
	}

	owner := d.user(20)
	d.exec(`INSERT INTO gamification_profiles (user_id, equipped_background, equipped_avatar_frame, equipped_backdrop,
		equipped_nameplate, equipped_badge) VALUES ($1, NULL, 'gold', 'ultimate_emerald_backdrop',
		'ultimate_emerald_nameplate', 'badge_manga')`, owner)
	all := [5]string{"", "gold", "ultimate_emerald_backdrop", "ultimate_emerald_nameplate", "badge_manga"}
	ordinary := [5]string{"", "gold", "", "", ""}
	d.pay(owner, 1, false)
	if got := d.cosmetics(owner); got != all {
		t.Errorf("active: cosmetics = %q, want %q", got, all)
	}
	d.exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours' WHERE user_id = $1`, owner)
	if got := d.cosmetics(owner); got != ordinary {
		t.Errorf("expired: cosmetics = %q, want %q", got, ordinary)
	}
	d.pay(owner, 720, false)
	if got := d.cosmetics(owner); got != all {
		t.Errorf("renewed: cosmetics = %q, want %q", got, all)
	}

	for i, invalid := range []struct {
		name               string
		price              int
		reward, ultimateOn bool
	}{
		{"ultimate and reward", 0, true, true},
		{"priced ultimate", 5, false, true},
	} {
		_, err := d.pool.Exec(d.ctx, `INSERT INTO shop_items (id, code, kind, title, price, reward_only, ultimate_only)
			VALUES (gen_random_uuid(), $1, 'badge', 'Bad', $2, $3, $4)`,
			fmt.Sprintf("bad_%d", i), invalid.price, invalid.reward, invalid.ultimateOn)
		if err == nil {
			t.Errorf("%s: insert succeeded", invalid.name)
		}
	}

	d.down(54)
	if n := d.count(`SELECT COUNT(*) FROM gamification_profiles WHERE user_id = $1
		AND equipped_avatar_frame = 'gold' AND equipped_backdrop IS NULL AND equipped_background IS NULL`, owner); n != 1 {
		t.Error("down: ordinary frame must survive and ultimate backdrop must be cleared")
	}
	d.up(55)
	if n := d.count(`SELECT COUNT(*) FROM shop_items WHERE ultimate_only`); n != 26 {
		t.Errorf("up again: ultimate items = %d, want 26", n)
	}
}
