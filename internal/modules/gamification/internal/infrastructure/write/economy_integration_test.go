package write_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/gamification/internal/application/command"
	"review-api/internal/modules/gamification/internal/application/consumer"
	outboxpub "review-api/internal/modules/gamification/internal/infrastructure/outbox"
	"review-api/internal/modules/gamification/internal/infrastructure/write"
	"review-api/internal/platform/outbox"
	"review-api/internal/platform/transaction"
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
	schema := "test_economy_" + uuid.New().String()[:8]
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

func (d *testDB) metric(user uuid.UUID, name string) int {
	d.t.Helper()
	return d.count(`SELECT COALESCE(SUM(value), 0) FROM user_achievement_metrics WHERE user_id = $1 AND metric = $2`, user, name)
}

func (d *testDB) balance(user uuid.UUID) int {
	d.t.Helper()
	return d.count(`SELECT COALESCE(SUM(points_balance), 0) FROM gamification_profiles WHERE user_id = $1`, user)
}

func (d *testDB) advance() *command.AdvanceMetricHandler {
	repo := write.NewRepository(d.pool)
	return command.NewAdvanceMetricHandler(repo, repo, outboxpub.New(outbox.NewStore(d.pool)), transaction.NewPgxManager(d.pool))
}

func TestPointsEconomyMigration(t *testing.T) {
	d := newTestDB(t)
	d.up(52)
	users := make([]uuid.UUID, 11)
	for i := range users {
		users[i] = d.user(i + 1)
	}
	author, voter := users[0], users[1]
	d.exec(`INSERT INTO gamification_profiles (user_id, points_balance) VALUES ($1, 7)`, author)
	d.exec(`INSERT INTO shop_items (id, code, kind, title, price, is_active) VALUES
		(gen_random_uuid(), 'gold', 'avatar_frame', 'Gold', 50, TRUE),
		(gen_random_uuid(), 'old', 'backdrop', 'Old', 7, FALSE)`)

	battle := func(votes ...uuid.UUID) uuid.UUID {
		t.Helper()
		id, option := uuid.New(), uuid.New()
		d.exec(`INSERT INTO battles (id, author_id, question) VALUES ($1, $2, 'Q')`, id, author)
		d.exec(`INSERT INTO battle_options (battle_id, id, position, title, image_url) VALUES ($1, $2, 0, 'A', '/a')`, id, option)
		for _, u := range votes {
			d.exec(`INSERT INTO battle_votes (battle_id, user_id, option_id) VALUES ($1, $2, $3)`, id, u, option)
		}
		return id
	}
	open := battle(users...) // 10 votes of others and the author's own
	d.exec(`UPDATE battles SET deleted_at = NOW() WHERE id = $1`, battle(voter))
	d.exec(`UPDATE battles SET moderation_hidden_at = NOW() WHERE id = $1`, battle(voter))

	prices := func(stage string, gold, old int) {
		t.Helper()
		if g, o := d.count(`SELECT price FROM shop_items WHERE code = 'gold'`), d.count(`SELECT price FROM shop_items WHERE code = 'old'`); g != gold || o != old {
			t.Fatalf("%s: prices = %d, %d", stage, g, o)
		}
	}
	check := func(stage string) {
		t.Helper()
		prices(stage, 150, 21)
		if n := d.count(`SELECT COUNT(*) FROM achievements WHERE is_active AND metric LIKE 'battle%'`); n != 11 {
			t.Fatalf("%s: battle achievements = %d", stage, n)
		}
		for _, m := range []struct {
			user uuid.UUID
			name string
			want int
		}{
			{author, "battles_published", 1}, {author, "battle_votes_received", 10}, {author, "battle_votes_given", 0},
			{voter, "battle_votes_given", 1}, {voter, "battles_published", 0},
		} {
			if got := d.metric(m.user, m.name); got != m.want {
				t.Fatalf("%s: %s = %d, want %d", stage, m.name, got, m.want)
			}
		}
		// 7 before + battle_1 5 + battle_crowd_10 5.
		if got := d.balance(author); got != 17 {
			t.Fatalf("%s: author balance = %d", stage, got)
		}
	}
	d.up(53)
	check("after migration")

	// Events of credited activity change nothing.
	advance := d.advance()
	if err := consumer.NewBattlePublishedHandler(advance).Handle(d.ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q}`, open, author)); err != nil {
		t.Fatal(err)
	}
	if err := consumer.NewBattleVotedHandler(advance).Handle(d.ctx, "", fmt.Appendf(nil, `{"battleId":%q,"authorId":%q,"userId":%q}`, open, author, voter)); err != nil {
		t.Fatal(err)
	}
	check("after repeated events")

	// An item created without a sort order goes before the reward items, which sit at the maximum.
	// The repository reads the current schema.
	d.up(55)
	if next, err := write.NewRepository(d.pool).NextSort(d.ctx); err != nil || next != 10 {
		t.Fatalf("next sort = %d, %v", next, err)
	}

	// Rolling back takes the set off its owner and restores prices; applying again pays nothing twice.
	d.exec(`INSERT INTO shop_purchases (user_id, item_id) SELECT $1, id FROM shop_items WHERE reward_only`, author)
	d.exec(`UPDATE gamification_profiles SET equipped_avatar_frame = 'complete_frame', equipped_backdrop = 'old' WHERE user_id = $1`, author)
	d.down(52)
	prices("after down", 50, 7)
	if n := d.count(`SELECT COUNT(*) FROM gamification_profiles WHERE user_id = $1 AND equipped_avatar_frame IS NULL AND equipped_backdrop = 'old'`, author); n != 1 {
		t.Fatal("equipped items after down")
	}
	d.up(53)
	check("after down and up")
}

func TestReviewPointsDailyLimit(t *testing.T) {
	d := newTestDB(t)
	d.up(53)
	user := d.user(1)
	tx := transaction.NewPgxManager(d.pool)
	grant := command.NewGrantPointsHandler(write.NewRepository(d.pool), tx)
	published := consumer.NewPublishedHandler(grant, d.advance(), consumer.PointsConfig{ReviewPublish: 5, ReviewsPerDay: 3})
	publish := func(n int) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for range n {
			wg.Go(func() {
				errs <- published.Handle(d.ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q}`, uuid.New(), user))
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	paid := func() int {
		t.Helper()
		return d.count(`SELECT COALESCE(SUM(amount), 0) FROM point_grants WHERE user_id = $1 AND reason = 'review_publish'`, user)
	}
	publish(6)
	if got := paid(); got != 15 {
		t.Fatalf("paid for 6 parallel reviews = %d", got)
	}
	if got := d.metric(user, "reviews_published"); got != 6 {
		t.Fatalf("reviews_published = %d", got)
	}
	// A grant older than 24 hours frees one slot.
	d.exec(`UPDATE point_grants SET created_at = NOW() - INTERVAL '25 hours'
		WHERE id = (SELECT id FROM point_grants WHERE reason = 'review_publish' LIMIT 1)`)
	publish(2)
	if got := paid(); got != 20 {
		t.Fatalf("paid after a day = %d", got)
	}
}

func TestZeroPointsKeepAchievements(t *testing.T) {
	d := newTestDB(t)
	d.up(53)
	author, fan := d.user(1), d.user(2)
	grant := command.NewGrantPointsHandler(write.NewRepository(d.pool), transaction.NewPgxManager(d.pool))
	if err := consumer.NewPublishedHandler(grant, d.advance(), consumer.PointsConfig{}).
		Handle(d.ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q}`, uuid.New(), author)); err != nil {
		t.Fatal(err)
	}
	if err := consumer.NewFollowedHandler(grant, d.advance(), consumer.PointsConfig{}).
		Handle(d.ctx, "", fmt.Appendf(nil, `{"followerId":%q,"followeeId":%q}`, fan, author)); err != nil {
		t.Fatal(err)
	}
	if r, f := d.metric(author, "reviews_published"), d.metric(author, "followers"); r != 1 || f != 1 {
		t.Fatalf("metrics = %d, %d", r, f)
	}
	if n := d.count(`SELECT COUNT(*) FROM point_grants WHERE reason <> 'achievement'`); n != 0 {
		t.Fatalf("activity grants = %d", n)
	}
	// Notifications take the title from the event.
	if n := d.count(`SELECT COUNT(*) FROM outbox_messages WHERE event_name = 'unlock.granted'
		AND payload->>'userId' = $1 AND payload->>'title' IN ('First review', 'Not alone')`, author.String()); n != 2 {
		t.Fatalf("titled unlock events = %d", n)
	}
}

func TestCompletionSet(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := write.NewRepository(d.pool)
	advance := d.advance()
	tx := transaction.NewPgxManager(d.pool)
	owned := func(user uuid.UUID) int {
		t.Helper()
		return d.count(`SELECT COUNT(*) FROM shop_purchases p JOIN shop_items i ON i.id = p.item_id WHERE p.user_id = $1 AND i.reward_only`, user)
	}
	event := func(user uuid.UUID, metric string) {
		t.Helper()
		if _, _, err := advance.Handle(d.ctx, user, metric, 1, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	// Everything but the first follower; hidden achievements are not needed.
	almost := func(telegramID int) uuid.UUID {
		t.Helper()
		user := d.user(telegramID)
		d.exec(`INSERT INTO user_achievements (user_id, achievement_id)
			SELECT $1, id FROM achievements WHERE is_active AND code <> 'followed_1'`, user)
		return user
	}
	user, other := almost(1), almost(2)
	event(user, "likes_given")
	if n := owned(user); n != 0 {
		t.Fatalf("set before the last achievement = %d", n)
	}
	equip := command.NewEquipHandler(repo, tx)
	frame := "complete_frame"
	if _, err := equip.Handle(d.ctx, user, command.EquipInput{AvatarFrame: &frame}); !errors.Is(err, contract.ErrNotOwned) {
		t.Fatalf("equip before = %v", err)
	}

	// Reward items cannot be bought, whatever the balance.
	d.exec(`INSERT INTO gamification_profiles (user_id, points_balance) VALUES ($1, 1000)
		ON CONFLICT (user_id) DO UPDATE SET points_balance = 1000`, user)
	var item uuid.UUID
	if err := d.pool.QueryRow(d.ctx, `SELECT id FROM shop_items WHERE code = $1`, frame).Scan(&item); err != nil {
		t.Fatal(err)
	}
	if err := command.NewPurchaseHandler(repo, tx).Handle(d.ctx, user, item); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("purchase = %v", err)
	}
	if n, b := owned(user), d.balance(user); n != 0 || b != 1000 {
		t.Fatalf("after purchase: owned %d, balance %d", n, b)
	}

	event(user, "followers")
	if n := owned(user); n != 3 {
		t.Fatalf("set after the last achievement = %d", n)
	}
	if p, err := equip.Handle(d.ctx, user, command.EquipInput{AvatarFrame: &frame}); err != nil || p.EquippedAvatarFrame != frame {
		t.Fatalf("equip = %+v, %v", p, err)
	}

	// An achievement added later does not take the set away.
	d.exec(`INSERT INTO achievements (id, code, title, description, metric, target) VALUES (gen_random_uuid(), 'later', 'L', 'L', 'later', 1)`)
	event(user, "likes_given")
	if n := owned(user); n != 3 {
		t.Fatalf("set after a new achievement = %d", n)
	}

	// Hiding the only missing ones completes the set with the next activity.
	d.exec(`UPDATE achievements SET is_active = FALSE WHERE code IN ('later', 'followed_1')`)
	event(other, "likes_given")
	if n := owned(other); n != 3 {
		t.Fatalf("set after hiding achievements = %d", n)
	}
}
