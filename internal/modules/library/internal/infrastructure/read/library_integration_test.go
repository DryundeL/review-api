package read_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/modules/library/internal/infrastructure/read"
	"review-api/internal/modules/library/internal/infrastructure/testdb"
)

// seed gives user a library: updated_at order is Dropped, Done new, Watching, Done old, Planned,
// while the two completed entries were finished in the opposite order.
func seed(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) {
	t.Helper()
	add := func(typ, title, status string, completed any, updated string) {
		var id uuid.UUID
		if typ == "movie" {
			id = testdb.Movie(t, pool, title)
		} else {
			id = uuid.New()
			testdb.Exec(t, pool, `INSERT INTO games (id, title, info) VALUES ($1, $2, '{"releaseStatus":"completed"}')`, id, title)
		}
		testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, status, completed_at, updated_at)
			VALUES ($1, $2, $3, $4, $5::text::timestamptz, $6::text::timestamptz)`, user, typ, id, status, completed, updated)
	}
	add("movie", "Planned", "planned", nil, "2026-01-01Z")
	add("movie", "Done old", "completed", "2026-01-09Z", "2026-01-02Z")
	add("game", "Watching", "in_progress", nil, "2026-01-03Z")
	add("game", "Done new", "completed", "2026-01-08Z", "2026-01-04Z")
	add("movie", "Dropped", "dropped", nil, "2026-01-05Z")
}

func titles(items []ports.Entry) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.Media.Title)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLibraryFiltersOrderAndCounts(t *testing.T) {
	pool := testdb.Pool(t, 0)
	user := testdb.User(t, pool, 1)
	seed(t, pool, user)
	seed(t, pool, testdb.User(t, pool, 2))
	all := ports.StatusCounts{Planned: 1, InProgress: 1, Completed: 2, Dropped: 1}
	cases := []struct {
		name   string
		filter ports.Filter
		titles []string
		total  int64
		counts ports.StatusCounts
	}{
		{"all by update", ports.Filter{Limit: 20}, []string{"Dropped", "Done new", "Watching", "Done old", "Planned"}, 5, all},
		{"completed by completion", ports.Filter{Status: domain.StatusCompleted, Limit: 20}, []string{"Done old", "Done new"}, 2, all},
		{"by type", ports.Filter{Type: "game", Limit: 20}, []string{"Done new", "Watching"}, 2, ports.StatusCounts{InProgress: 1, Completed: 1}},
		{"type and status", ports.Filter{Type: "game", Status: domain.StatusCompleted, Limit: 20}, []string{"Done new"}, 1, ports.StatusCounts{InProgress: 1, Completed: 1}},
		{"empty status keeps counts", ports.Filter{Type: "game", Status: domain.StatusPlanned, Limit: 20}, []string{}, 0, ports.StatusCounts{InProgress: 1, Completed: 1}},
		{"page", ports.Filter{Limit: 2, Offset: 1}, []string{"Done new", "Watching"}, 5, all},
		{"past the end", ports.Filter{Limit: 2, Offset: 9}, []string{}, 5, all},
	}
	repo := read.NewRepository(pool)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, err := repo.Library(context.Background(), user, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			if got := titles(page.Items); !equal(got, tc.titles) || page.Total != tc.total || page.Counts != tc.counts {
				t.Fatalf("got %v total %d counts %+v", got, page.Total, page.Counts)
			}
		})
	}
}

func TestEntryTotals(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	user := testdb.User(t, pool, 1)
	repo := read.NewRepository(pool)
	total := func(n int) *int { return &n }
	for _, tc := range []struct {
		table, typ, info string
		want             *int
	}{
		{"anime_series", "anime_series", `{"releaseStatus":"completed","episodes":12}`, total(12)},
		{"anime_series", "anime_series", `{"releaseStatus":"ongoing"}`, nil},
		{"manga", "manga", `{"releaseStatus":"completed","chapters":200,"volumes":20}`, total(200)},
		{"light_novels", "light_novel", `{"releaseStatus":"completed","chapters":30}`, total(30)},
		{"books", "book", `{"releaseStatus":"completed","pages":416}`, total(416)},
		{"movies", "movie", `{"releaseStatus":"completed","runtime":120}`, nil},
	} {
		key := catalogcontract.Key{Type: tc.typ, ID: uuid.New()}
		testdb.Exec(t, pool, `INSERT INTO `+tc.table+` (id, title, info) VALUES ($1, 'W', $2::text::json)`, key.ID, tc.info)
		testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, status, progress, completed_at)
			VALUES ($1, $2, $3, 'in_progress', 14, NULL)`, user, key.Type, key.ID)
		entry, err := repo.Entry(ctx, user, key)
		if err != nil || entry == nil {
			t.Fatalf("%s: %+v %v", tc.typ, entry, err)
		}
		if (entry.ProgressTotal == nil) != (tc.want == nil) || (tc.want != nil && *entry.ProgressTotal != *tc.want) {
			t.Errorf("%s %s: total %v", tc.typ, tc.info, entry.ProgressTotal)
		}
		// Progress beyond the catalog total is the user's data and stays as it is.
		if entry.State.Progress == nil || *entry.State.Progress != 14 || entry.State.Status != domain.StatusInProgress {
			t.Errorf("%s: state %+v", tc.typ, entry.State)
		}
	}
}

func TestEntryAbsentAndUnknown(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	user, other := testdb.User(t, pool, 1), testdb.User(t, pool, 2)
	movie := testdb.Movie(t, pool, "M")
	testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'movie', $2)`, other, movie)
	repo := read.NewRepository(pool)
	if entry, err := repo.Entry(ctx, user, catalogcontract.Key{Type: "movie", ID: movie}); err != nil || entry != nil {
		t.Fatalf("untracked: %+v %v", entry, err)
	}
	if _, err := repo.Entry(ctx, user, catalogcontract.Key{Type: "game", ID: movie}); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestCompletionsIgnoreOtherStatuses(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	user := testdb.User(t, pool, 1)
	seed(t, pool, user)
	repo := read.NewRepository(pool)
	items, total, err := repo.List(ctx, user, "", 20, 0)
	if err != nil || total != 2 || len(items) != 2 || items[0].Media.Title != "Done old" || items[1].Media.Title != "Done new" {
		t.Fatalf("total %d items %+v err %v", total, items, err)
	}
	if day := items[0].CompletedAt.UTC().Format("2006-01-02"); day != "2026-01-09" {
		t.Fatalf("completed on %s", day)
	}
	page, err := repo.Library(ctx, user, ports.Filter{Status: domain.StatusPlanned, Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	planned := page.Items[0].Media
	if at, err := repo.Status(ctx, user, catalogcontract.Key{Type: planned.Type, ID: planned.ID}); err != nil || at != nil {
		t.Fatalf("planned entry reported as completed: %v %v", at, err)
	}
}
