package write_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/command"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/modules/library/internal/infrastructure/testdb"
	"review-api/internal/modules/library/internal/infrastructure/write"
	"review-api/internal/platform/transaction"
)

var start = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

// clock is a settable time source.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func seriesKey(t *testing.T, pool *pgxpool.Pool) catalogcontract.Key {
	t.Helper()
	id := uuid.New()
	testdb.Exec(t, pool, `INSERT INTO anime_series (id, title, info) VALUES ($1, 'S', '{"releaseStatus":"completed"}')`, id)
	return catalogcontract.Key{Type: "anime_series", ID: id}
}

func progress(v int) domain.Change {
	return domain.Change{Progress: domain.OptionalInt{Set: true, Value: &v}}
}

func status(s domain.Status) domain.Change { return domain.Change{Status: &s} }

func newChange(pool *pgxpool.Pool, now func() time.Time) *command.ChangeHandler {
	return command.NewChangeHandler(write.NewRepository(pool), transaction.NewPgxManager(pool), now)
}

func TestChangeWritesEntryAndEvent(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	c := &clock{start}
	h := newChange(pool, c.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	for i, step := range []struct {
		after  time.Duration
		value  int
		events int
	}{{0, 3, 1}, {time.Minute, 4, 1}, {11 * time.Minute, 5, 2}} {
		c.now = start.Add(step.after)
		state, err := h.Handle(ctx, user, work, progress(step.value), domain.SourceUser)
		if err != nil || state.Status != domain.StatusInProgress || *state.Progress != step.value {
			t.Fatalf("step %d: %+v %v", i, state, err)
		}
		if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events`); n != step.events {
			t.Fatalf("step %d: %d events, want %d", i, n, step.events)
		}
		if n := countRows(t, pool, `SELECT to_progress FROM library_events ORDER BY id DESC LIMIT 1`); n != step.value {
			t.Fatalf("step %d: latest event has progress %d", i, n)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions WHERE status = 'in_progress' AND progress = 5
		AND started_at = $1 AND completed_at IS NULL AND updated_at = $2`, start, start.Add(11*time.Minute)); n != 1 {
		t.Fatal("stored entry differs")
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE from_status = 'in_progress' AND from_progress = 4 AND source = 'user'`); n != 1 {
		t.Fatal("second event does not start from the previous state")
	}
}

func TestChangeUndoneLeavesNoEvent(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	c := &clock{start}
	h := newChange(pool, c.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	for _, step := range []struct {
		after time.Duration
		value int
	}{{0, 3}, {time.Hour, 4}, {time.Hour + time.Minute, 3}} {
		c.now = start.Add(step.after)
		if _, err := h.Handle(ctx, user, work, progress(step.value), domain.SourceUser); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events`); n != 1 {
		t.Fatalf("%d events, want only the creation", n)
	}
}

func TestChangeNoopWritesNothing(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	c := &clock{start}
	h := newChange(pool, c.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	for _, at := range []time.Time{start, start.Add(time.Hour)} {
		c.now = at
		if _, err := h.Handle(ctx, user, work, progress(3), domain.SourceUser); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events`); n != 1 {
		t.Fatalf("%d events", n)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions WHERE updated_at = $1`, start); n != 1 {
		t.Fatal("updated_at moved without a change")
	}
}

type brokenEvents struct{ ports.Writer }

func (brokenEvents) SaveEvent(context.Context, domain.Completion, domain.EventAction, domain.Event) error {
	return errors.New("no history")
}

func TestChangeRollsBackWithEvent(t *testing.T) {
	pool := testdb.Pool(t, 0)
	h := command.NewChangeHandler(brokenEvents{write.NewRepository(pool)}, transaction.NewPgxManager(pool), time.Now)
	if _, err := h.Handle(context.Background(), testdb.User(t, pool, 1), seriesKey(t, pool), progress(3), domain.SourceUser); err == nil {
		t.Fatal("want an error")
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 0 {
		t.Fatal("entry was saved without its event")
	}
}

func TestConcurrentCreate(t *testing.T) {
	pool := testdb.Pool(t, 0)
	h := newChange(pool, time.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	var wg sync.WaitGroup
	for i := 1; i <= 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := h.Handle(context.Background(), user, work, progress(i), domain.SourceUser); err != nil {
				t.Errorf("progress %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 1 {
		t.Fatalf("%d entries", n)
	}
	stored := countRows(t, pool, `SELECT progress FROM user_completions`)
	if n := countRows(t, pool, `SELECT to_progress FROM library_events ORDER BY id DESC LIMIT 1`); n != stored {
		t.Fatalf("history ends at %d, entry has %d", n, stored)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE from_status IS NULL`); n != 1 {
		t.Fatalf("%d creation events", n)
	}
}

func TestConcurrentChangeAndRemove(t *testing.T) {
	pool := testdb.Pool(t, 0)
	h := newChange(pool, time.Now)
	remove := command.NewRemoveHandler(write.NewRepository(pool))
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := h.Handle(context.Background(), user, work, progress(i), domain.SourceUser); err != nil {
				t.Errorf("change %d: %v", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := remove.Handle(context.Background(), user, work); err != nil {
				t.Errorf("remove %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	entries := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`)
	created := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE from_status IS NULL`)
	if entries != created {
		t.Fatalf("%d entries but %d creation events", entries, created)
	}
}

func TestChangeUnknownWork(t *testing.T) {
	pool := testdb.Pool(t, 0)
	h := newChange(pool, time.Now)
	user := testdb.User(t, pool, 1)
	for name, key := range map[string]catalogcontract.Key{
		"random id": {Type: "movie", ID: uuid.New()},
		// A real movie id under the wrong type is just as unknown.
		"wrong type": {Type: "game", ID: testdb.Movie(t, pool, "M")},
	} {
		if _, err := h.Handle(context.Background(), user, key, status(domain.StatusPlanned), domain.SourceUser); !errors.Is(err, contract.ErrNotFound) {
			t.Errorf("%s: want ErrNotFound, got %v", name, err)
		}
	}
}

func TestMarkKeepsFirstTimeAndUnmarkIsIdempotent(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	c := &clock{start}
	mark := command.NewMarkHandler(newChange(pool, c.Now), domain.SourceUser)
	unmark := command.NewUnmarkHandler(write.NewRepository(pool))
	user, work := testdb.User(t, pool, 1), catalogcontract.Key{Type: "movie", ID: testdb.Movie(t, pool, "M")}
	for i := 0; i < 2; i++ {
		c.now = start.Add(time.Duration(i) * time.Hour)
		if at, err := mark.Handle(ctx, user, work); err != nil || !at.Equal(start) {
			t.Fatalf("mark %d: %v %v", i, at, err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := unmark.Handle(ctx, user, work); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 0 {
		t.Fatalf("%d rows", n)
	}
}

func TestUnmarkKeepsUnfinished(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	h := newChange(pool, time.Now)
	repo := write.NewRepository(pool)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	if _, err := h.Handle(ctx, user, work, progress(3), domain.SourceUser); err != nil {
		t.Fatal(err)
	}
	if err := command.NewUnmarkHandler(repo).Handle(ctx, user, work); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 1 {
		t.Fatal("unmark removed an unfinished entry")
	}
	if err := command.NewRemoveHandler(repo).Handle(ctx, user, work); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 0 {
		t.Fatal("remove kept the entry")
	}
}

func TestReviewCompletesUnfinishedEntry(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	h := newChange(pool, time.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	if _, err := h.Handle(ctx, user, work, progress(3), domain.SourceUser); err != nil {
		t.Fatal(err)
	}
	published := command.NewMarkHandler(h, domain.SourceReview)
	for i := 0; i < 2; i++ { // the second call is a redelivery
		if _, err := published.Handle(ctx, user, work); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions WHERE status = 'completed' AND progress = 3`); n != 1 {
		t.Fatal("entry is not completed")
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE source = 'review'`); n != 1 {
		t.Fatalf("%d review events", n)
	}
}

func TestStatusSlipKeepsDates(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	c := &clock{start}
	h := newChange(pool, c.Now)
	user, work := testdb.User(t, pool, 1), seriesKey(t, pool)
	for _, step := range []struct {
		after  time.Duration
		status domain.Status
	}{{0, domain.StatusCompleted}, {720 * time.Hour, domain.StatusInProgress}, {720*time.Hour + 5*time.Second, domain.StatusCompleted}} {
		c.now = start.Add(step.after)
		if _, err := h.Handle(ctx, user, work, status(step.status), domain.SourceUser); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions
		WHERE status = 'completed' AND completed_at = $1 AND updated_at = $1 AND started_at IS NULL`, start); n != 1 {
		t.Fatal("a corrected slip changed the entry's dates")
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events`); n != 1 {
		t.Fatalf("%d events", n)
	}
}
