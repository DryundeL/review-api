package write_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"review-api/internal/modules/gamification/internal/application/command"
	"review-api/internal/modules/gamification/internal/application/consumer"
	outboxpub "review-api/internal/modules/gamification/internal/infrastructure/outbox"
	"review-api/internal/modules/gamification/internal/infrastructure/write"
	"review-api/internal/platform/outbox"
	"review-api/internal/platform/transaction"
	"review-api/migrations"
)

// withoutCompletionSet serves schemas older than migration 53, which adds reward items.
type withoutCompletionSet struct{ *write.Repository }

func (withoutCompletionSet) GrantCompletionSet(context.Context, uuid.UUID) error { return nil }

func TestTopAchievementsMigration(t *testing.T) {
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
	t.Cleanup(admin.Close)
	schema := "test_gamification_" + uuid.New().String()[:8]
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
	up := func(version int64) {
		t.Helper()
		if err := goose.UpToContext(ctx, db, ".", version); err != nil {
			t.Fatal(err)
		}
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
	metric := func(user uuid.UUID, name string) int {
		t.Helper()
		return count(`SELECT COALESCE(SUM(value), 0) FROM user_achievement_metrics WHERE user_id = $1 AND metric = $2`, user, name)
	}
	balance := func(user uuid.UUID) int {
		t.Helper()
		return count(`SELECT COALESCE(SUM(points_balance), 0) FROM gamification_profiles WHERE user_id = $1`, user)
	}

	up(50)
	users := make([]uuid.UUID, 11)
	for i := range users {
		users[i] = uuid.New()
		exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'User')`, users[i], i+1)
	}
	author, fan, hiddenAuthor := users[0], users[1], uuid.New()
	exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, 100, 'Hidden')`, hiddenAuthor)
	// The author has a wallet already; the others get theirs from the migration.
	exec(`INSERT INTO gamification_profiles (user_id, points_balance) VALUES ($1, 7)`, author)
	exec(`INSERT INTO user_achievements (user_id, achievement_id) SELECT $1, id FROM achievements WHERE code = 'wordsmith_10'`, author)

	top := func(owner uuid.UUID, format string) (tpl, res uuid.UUID) {
		t.Helper()
		tpl, res = uuid.New(), uuid.New()
		ver := uuid.New()
		exec(`INSERT INTO list_templates (id, author_id, type_code, format, title, status, first_published_at)
			VALUES ($1, $2, 'game', $3, 'Games', 'published', NOW())`, tpl, owner, format)
		exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title)
			VALUES ($1, $2, 1, $3, 'game', $4, 'Games')`, ver, tpl, owner, format)
		exec(`INSERT INTO list_results (id, author_id, template_id, version_id, title, status, first_published_at)
			VALUES ($1, $2, $3, $4, 'Top', 'published', NOW())`, res, owner, tpl, ver)
		return tpl, res
	}
	vote := func(res, user uuid.UUID, like bool) {
		t.Helper()
		exec(`INSERT INTO list_result_votes (result_id, user_id, is_like) VALUES ($1, $2, $3)`, res, user, like)
	}

	_, ranked := top(author, "ranked")
	_, tiers := top(author, "tiers")
	_, _ = top(author, "tiers")
	for _, u := range users[1:] { // 10 likes from others
		vote(ranked, u, true)
	}
	vote(ranked, author, true) // own like
	vote(tiers, fan, false)    // dislike

	// None of these count, nor do likes on them.
	for _, change := range []string{
		`UPDATE list_results SET status = 'draft' WHERE id = $1`,
		`UPDATE list_results SET visibility = 'unlisted' WHERE id = $1`,
		`UPDATE list_results SET deleted_at = NOW() WHERE id = $1`,
		`UPDATE list_results SET moderation_hidden_at = NOW() WHERE id = $1`,
		`UPDATE list_templates SET moderation_hidden_at = NOW() WHERE id = (SELECT template_id FROM list_results WHERE id = $1)`,
	} {
		_, res := top(hiddenAuthor, "collection")
		vote(res, fan, true)
		exec(change, res)
	}

	up(51)

	if n := count(`SELECT COUNT(*) FROM achievements WHERE code LIKE 'wordsmith%' AND NOT is_active`); n != 3 {
		t.Fatalf("inactive block achievements = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM user_achievements ua JOIN achievements a ON a.id = ua.achievement_id WHERE a.code = 'wordsmith_10'`); n != 1 {
		t.Fatalf("old unlocks = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM achievements WHERE is_active AND (metric LIKE 'tops\_%' OR metric LIKE 'top\_likes\_%')`); n != 18 {
		t.Fatalf("top achievements = %d", n)
	}

	check := func(stage string) {
		t.Helper()
		for _, m := range []struct {
			user uuid.UUID
			name string
			want int
		}{
			{author, "tops_published", 3}, {author, "tops_format_ranked", 1}, {author, "tops_format_tiers", 2},
			{author, "tops_format_collection", 0}, {author, "top_likes_received", 10}, {author, "top_likes_given", 0},
			{fan, "top_likes_given", 1}, {hiddenAuthor, "tops_published", 0}, {hiddenAuthor, "top_likes_received", 0},
		} {
			if got := metric(m.user, m.name); got != m.want {
				t.Fatalf("%s: %s = %d, want %d", stage, m.name, got, m.want)
			}
		}
		// 7 before + top_1 5 + top_3 10 + ranked 5 + tiers 5 + top_liked_10 5.
		if got := balance(author); got != 37 {
			t.Fatalf("%s: author balance = %d", stage, got)
		}
		if n := count(`SELECT COUNT(*) FROM user_achievements ua JOIN achievements a ON a.id = ua.achievement_id
			WHERE ua.user_id = $1 AND a.is_active`, author); n != 5 {
			t.Fatalf("%s: author unlocks = %d", stage, n)
		}
	}
	check("after migration")

	// Events of credited activity change nothing.
	repo := write.NewRepository(pool)
	advance := command.NewAdvanceMetricHandler(withoutCompletionSet{repo}, repo, outboxpub.New(outbox.NewStore(pool)), transaction.NewPgxManager(pool))
	published, voted := consumer.NewTopPublishedHandler(advance), consumer.NewTopVotedHandler(advance)
	if err := published.Handle(ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q,"format":"ranked"}`, ranked, author)); err != nil {
		t.Fatal(err)
	}
	if err := voted.Handle(ctx, "", fmt.Appendf(nil, `{"resultId":%q,"authorId":%q,"userId":%q,"isLike":"true"}`, ranked, author, fan)); err != nil {
		t.Fatal(err)
	}
	check("after repeated events")

	// A new top of a user without a wallet creates one.
	newcomer := users[2]
	if err := published.Handle(ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q,"format":"collection"}`, uuid.New(), newcomer)); err != nil {
		t.Fatal(err)
	}
	if got := balance(newcomer); got != 10 {
		t.Fatalf("newcomer balance = %d", got)
	}

	// Rolling back keeps the points, and applying again does not pay twice.
	if err := goose.DownToContext(ctx, db, ".", 50); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM achievements WHERE is_active`); n != 31 {
		t.Fatalf("active achievements after down = %d", n)
	}
	// The worker keeps counting after a rollback: one event of a credited top, one of a new user.
	if err := published.Handle(ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q,"format":"ranked"}`, ranked, author)); err != nil {
		t.Fatal(err)
	}
	late := users[3]
	if err := published.Handle(ctx, "", fmt.Appendf(nil, `{"id":%q,"authorId":%q,"format":"tiers"}`, uuid.New(), late)); err != nil {
		t.Fatal(err)
	}
	up(51)
	check("after down and up")
	// top_1 5 + tiers 5.
	if m, b := metric(late, "tops_published"), balance(late); m != 1 || b != 10 {
		t.Fatalf("activity between down and up: metric %d, balance %d", m, b)
	}
}
