package write_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/lists/contract"
	"review-api/internal/modules/lists/internal/application/query"
	"review-api/internal/modules/lists/internal/domain"
	"review-api/internal/modules/lists/internal/infrastructure/read"
)

// ratingDB writes templates and tops with SQL: the tests need exact publication times.
type ratingDB struct {
	t      *testing.T
	ctx    context.Context
	pool   *pgxpool.Pool
	author uuid.UUID
	rating *query.RatingHandler
	get    *query.GetTemplateHandler
	clock  time.Time // every top is published a second after the previous one
	users  int64
}

func (db *ratingDB) exec(sql string, args ...any) {
	db.t.Helper()
	if _, err := db.pool.Exec(db.ctx, sql, args...); err != nil {
		db.t.Fatalf("%s: %v", sql, err)
	}
}

func (db *ratingDB) user() uuid.UUID {
	db.t.Helper()
	id := uuid.New()
	db.users++
	db.exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'U')`, id, db.users)
	return id
}

func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.New()
	}
	return out
}

func newRatingDB(t *testing.T, ctx context.Context) *ratingDB {
	t.Helper()
	pool := testPool(t, ctx)
	reader := read.NewRepository(pool)
	get := query.NewGetTemplateHandler(reader)
	db := &ratingDB{
		t: t, ctx: ctx, pool: pool, get: get, rating: query.NewRatingHandler(get, reader),
		clock: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	db.author = db.user()
	db.subscribe()
	return db
}

func (db *ratingDB) subscribe() {
	db.t.Helper()
	db.exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at)
		VALUES ('yookassa', $1, $2, 9900, 'RUB', now() - interval '3 days', now() + interval '27 days')`, uuid.NewString(), db.author)
}

// template is published with revision 1 and the version made of it.
func (db *ratingDB) template(format string, items, tiers []uuid.UUID) (templateID, versionID uuid.UUID) {
	db.t.Helper()
	templateID = uuid.New()
	db.exec(`INSERT INTO list_templates (id, author_id, type_code, format, title, status, first_published_at)
		VALUES ($1, $2, 'game', $3, 'T', 'published', now())`, templateID, db.author, format)
	return templateID, db.revise(templateID, 1, items, tiers)
}

// revise replaces the content of the template and makes a version of it.
func (db *ratingDB) revise(templateID uuid.UUID, revision int, items, tiers []uuid.UUID) uuid.UUID {
	db.t.Helper()
	version := uuid.New()
	db.exec(`DELETE FROM list_template_items WHERE template_id = $1`, templateID)
	db.exec(`DELETE FROM list_template_tiers WHERE template_id = $1`, templateID)
	db.exec(`UPDATE list_templates SET revision = $2 WHERE id = $1`, templateID, revision)
	db.exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title)
		SELECT $1, id, revision, author_id, type_code, format, title FROM list_templates WHERE id = $2`, version, templateID)
	db.exec(`INSERT INTO list_template_items (template_id, id, position, title, image_url)
		SELECT $1, id, n - 1, 'x', '/x.png' FROM unnest($2::uuid[]) WITH ORDINALITY u(id, n)`, templateID, items)
	db.exec(`INSERT INTO list_template_version_items (version_id, item_id, position, title, image_url)
		SELECT $1, id, n - 1, 'x', '/x.png' FROM unnest($2::uuid[]) WITH ORDINALITY u(id, n)`, version, items)
	db.exec(`INSERT INTO list_template_tiers (template_id, id, position, name, color)
		SELECT $1, id, n - 1, 'T', '#000000' FROM unnest($2::uuid[]) WITH ORDINALITY u(id, n)`, templateID, tiers)
	db.exec(`INSERT INTO list_template_version_tiers (version_id, tier_id, position, name, color)
		SELECT $1, id, n - 1, 'T', '#000000' FROM unnest($2::uuid[]) WITH ORDINALITY u(id, n)`, version, tiers)
	return version
}

// top is a public top of the person: groups are the tiers from the best one, or one numbered list.
func (db *ratingDB) top(person, version uuid.UUID, tiers []uuid.UUID, groups ...[]uuid.UUID) uuid.UUID {
	db.t.Helper()
	id := uuid.New()
	db.clock = db.clock.Add(time.Second)
	db.exec(`INSERT INTO list_results (id, author_id, template_id, version_id, title, status, first_published_at)
		SELECT $1, $2, template_id, id, 'R', 'published', $4 FROM list_template_versions WHERE id = $3`, id, person, version, db.clock)
	for g, items := range groups {
		var tier *uuid.UUID
		if tiers != nil {
			tier = &tiers[g]
		}
		db.exec(`INSERT INTO list_result_entries (result_id, version_id, item_id, tier_id, position)
			SELECT $1, $2, id, $3, n FROM unnest($4::uuid[]) WITH ORDINALITY u(id, n)`, id, version, tier, items)
	}
	return id
}

func (db *ratingDB) read(templateID, viewer uuid.UUID) query.Rating {
	db.t.Helper()
	r, _, err := db.rating.Handle(db.ctx, templateID, viewer)
	if err != nil {
		db.t.Fatal(err)
	}
	return r
}

func (db *ratingDB) wantEntries(got []domain.Entry, tiers []uuid.UUID, groups ...[]uuid.UUID) {
	db.t.Helper()
	i := 0
	for g, items := range groups {
		for n, item := range items {
			if i >= len(got) {
				db.t.Fatalf("group %d: %d entries only: %+v", g, len(got), got)
			}
			e := got[i]
			if e.ItemID != item || e.Position != n+1 || (e.TierID == nil) != (tiers == nil) || (tiers != nil && *e.TierID != tiers[g]) {
				db.t.Fatalf("group %d place %d = %+v", g, n+1, e)
			}
			i++
		}
	}
	if i != len(got) {
		db.t.Fatalf("%d extra entries: %+v", len(got)-i, got[i:])
	}
}

func TestRatingIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	db := newRatingDB(t, ctx)
	none := []uuid.UUID{}

	t.Run("whose tops count", func(t *testing.T) {
		db.t = t
		items, tiers := ids(2), ids(3)
		a, b := items[0], items[1]
		tpl, ver := db.template("tiers", items, tiers)
		first := db.user()
		db.top(first, ver, tiers, none, none, items) // replaced by a later top of the same person below
		db.top(db.user(), ver, tiers, []uuid.UUID{a}, none, []uuid.UUID{b})
		for sql, person := range map[string]uuid.UUID{
			`UPDATE list_results SET status = 'draft' WHERE id = $1`:             db.user(),
			`UPDATE list_results SET visibility = 'unlisted' WHERE id = $1`:      db.user(),
			`UPDATE list_results SET moderation_hidden_at = now() WHERE id = $1`: db.user(),
			`UPDATE list_results SET deleted_at = now() WHERE id = $1`:           db.user(),
		} {
			db.exec(sql, db.top(person, ver, tiers, none, none, items))
		}
		if r := db.read(tpl, uuid.Nil); r.Tops != 2 || len(r.Entries) != 0 {
			t.Fatalf("two people: %+v", r)
		}
		db.top(db.user(), ver, tiers, []uuid.UUID{a}, none, []uuid.UUID{b})
		db.top(first, ver, tiers, []uuid.UUID{a}, none, []uuid.UUID{b})
		r := db.read(tpl, uuid.Nil)
		if r.Tops != 3 {
			t.Fatalf("tops = %d", r.Tops)
		}
		db.wantEntries(r.Entries, tiers, []uuid.UUID{a}, none, []uuid.UUID{b})
	})

	t.Run("two versions", func(t *testing.T) {
		db.t = t
		items, old := ids(3), ids(2)
		a, b, removed := items[0], items[1], items[2]
		tpl, v1 := db.template("tiers", items, old)
		for range 3 {
			db.top(db.user(), v1, old, []uuid.UUID{a, removed}, []uuid.UUID{b})
		}
		added, tiers := uuid.New(), ids(5)
		v2 := db.revise(tpl, 2, []uuid.UUID{added, a, b}, tiers)
		// a: best in the old tops and in the middle here, b: worst there and in the middle here.
		for range 3 {
			db.top(db.user(), v2, tiers, none, none, []uuid.UUID{a, b}, none, []uuid.UUID{added})
		}
		r := db.read(tpl, uuid.Nil)
		if r.Tops != 6 {
			t.Fatalf("tops = %d", r.Tops)
		}
		db.wantEntries(r.Entries, tiers, none, []uuid.UUID{a}, none, []uuid.UUID{b}, []uuid.UUID{added})
	})

	t.Run("numbered list", func(t *testing.T) {
		db.t = t
		items := ids(5)
		x, y, z := items[0], items[1], items[2]
		tpl, ver := db.template("ranked", items, none)
		for range 3 {
			db.top(db.user(), ver, nil, []uuid.UUID{x, y})
			db.top(db.user(), ver, nil, []uuid.UUID{z, y})
		}
		// Whoever left x out put it lower than their two places: it is not a clear winner.
		db.wantEntries(db.read(tpl, uuid.Nil).Entries, nil, []uuid.UUID{y, x, z})
	})

	t.Run("access", func(t *testing.T) {
		db.t = t
		items, tiers, stranger := ids(1), ids(1), db.user()
		tpl, _ := db.template("tiers", items, tiers)
		check := func(name string, id, viewer uuid.UUID, open bool) {
			t.Helper()
			_, _, err := db.rating.Handle(ctx, id, viewer)
			if open && err != nil || !open && !errors.Is(err, contract.ErrNotFound) {
				t.Fatalf("%s: %v", name, err)
			}
			v, _, err := db.get.Handle(ctx, id, viewer)
			if err == nil && v.HasRating != open {
				t.Fatalf("%s: hasRating = %v", name, v.HasRating)
			}
		}
		check("public, a guest", tpl, uuid.Nil, true)
		db.exec(`UPDATE list_templates SET visibility = 'unlisted' WHERE id = $1`, tpl)
		check("by link, a guest", tpl, uuid.Nil, true)
		db.exec(`UPDATE list_templates SET moderation_hidden_at = now() WHERE id = $1`, tpl)
		check("hidden, a stranger", tpl, stranger, false)
		db.exec(`UPDATE list_templates SET moderation_hidden_at = NULL, status = 'draft' WHERE id = $1`, tpl)
		check("draft, the author", tpl, db.author, false)
		db.exec(`UPDATE list_templates SET status = 'published' WHERE id = $1`, tpl)
		collection, _ := db.template("collection", items, none)
		check("collection", collection, db.author, false)
		db.exec(`DELETE FROM ultimate_payments`)
		check("no subscription", tpl, db.author, false)
		db.subscribe()
		check("subscribed again", tpl, uuid.Nil, true)
		check("unknown", uuid.New(), uuid.Nil, false)
	})
}

func TestRatingLimitIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 1,001 tops of 100 items")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	db := newRatingDB(t, ctx)
	db.exec(`INSERT INTO users (id, telegram_id, first_name) SELECT gen_random_uuid(), 1000 + g, 'fan' FROM generate_series(1, 1001) g`)
	for _, format := range []string{"tiers", "ranked"} {
		items, tiers := ids(100), ids(0)
		if format == "tiers" {
			tiers = ids(20)
		}
		tpl, ver := db.template(format, items, tiers)
		db.exec(`INSERT INTO list_results (id, author_id, template_id, version_id, title, status, first_published_at)
			SELECT gen_random_uuid(), id, $1, $2, 'R', 'published', '2026-12-01'::timestamptz + telegram_id * interval '1 second'
			FROM users WHERE first_name = 'fan'`, tpl, ver)
		// The oldest top is the only one with the last item on it, and it is beyond the limit.
		db.exec(`INSERT INTO list_result_entries (result_id, version_id, item_id, tier_id, position)
			SELECT r.id, r.version_id, i.item_id, t.tier_id, i.position + 1
			FROM list_results r
			JOIN users u ON u.id = r.author_id
			JOIN list_template_version_items i ON i.version_id = r.version_id
			LEFT JOIN list_template_version_tiers t ON t.version_id = r.version_id AND t.position = i.position % 20
			WHERE r.template_id = $1 AND (i.position < 99 OR u.telegram_id = 1001)`, tpl)
		db.exec(`ANALYZE list_results, list_result_entries, list_template_version_items`)
		best := time.Hour
		for range 3 {
			start := time.Now()
			tops, scores, err := read.NewRepository(db.pool).RatingScores(ctx, tpl)
			if err != nil {
				t.Fatal(err)
			}
			best = min(best, time.Since(start))
			if tops != domain.MaxRatingTops || len(scores) != 100 {
				t.Fatalf("%s: %d tops, %d scores", format, tops, len(scores))
			}
			for _, s := range scores {
				if want := 1000; s.ItemID == items[99] && s.People != 0 || s.ItemID != items[99] && s.People != want {
					t.Fatalf("%s: %+v", format, s)
				}
			}
		}
		t.Logf("%s: %v", format, best)
		if best > 300*time.Millisecond {
			t.Errorf("%s: %v for 1,000 tops of 100 items", format, best)
		}
	}
}
