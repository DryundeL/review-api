# Library Tracker API Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn completion marks into library entries with status, progress and quick rating, and record every change in a history table.

**Architecture:** The `library` module keeps its layers. `user_completions` is extended in place; `library_events` holds history. Pure domain functions decide the next state and how history merges; a command handler applies them in one transaction with the entry row locked. The old completion endpoints become a thin view over the same data.

**Tech Stack:** Go 1.27, pgx v5, Goose, Echo v4, PostgreSQL.

**Spec:** `docs/superpowers/specs/2026-12-22-library-tracker-design.md`

This plan covers delivery step 1 (API). The client gets its own plan in `review-app`.

## Global Constraints

- Statuses: `planned`, `in_progress`, `completed`, `dropped`. Progress 0..100000. Rating 1..10.
- Units: `episodes` for `series`, `dorama`, `anime_series`, `cartoon_series`; `chapters` for `manga`, `manhwa`, `manhua`, `comic`, `light_novel`; `pages` for `book`; none for films and games.
- Merge window: 10 minutes from the event's `occurred_at`, which merging never changes.
- `user_completions` keeps its name, and an insert of only `(user_id, reviewable_type, reviewable_id)` stays valid.
- Quick ratings never enter `MediaRating`.
- `library` reads review data only through the `reviews` contract, never its table.
- All responses `Cache-Control: no-store`; JSON camelCase; page limit default 20, max 50; offset max 10000.
- Errors: 400 for an unreadable body; 401; 404 `NOT_FOUND`; 422 `VALIDATION_ERROR` with `details.field`.
- No new dependencies. Code, comments, docs and commits in English.
- Integration tests need `TEST_DATABASE_URL`; a skipped test does not count as passed.
- Work on branch `feat/library-tracker`. A push to `main` deploys, so nothing is pushed without the user's go-ahead.

## Review Focus

1. Two devices create the same entry at once: one entry, both requests succeed, history is consistent (Task 3).
2. The entry is removed while another request changes it: no 500, and no event without an entry (Task 3).
3. `progress` sent as `7.5`, `"7"` or a number beyond int64: 422 on `progress`, never 500 (Task 6).
4. The catalog total is missing or below the user's progress: progress is kept, total is `null` or the catalog value (Task 5).
5. The work is deleted from the catalog before the insert: 404 (Task 3).

## Files

Paths without a prefix are under `internal/modules/library/`.

| File | Responsibility |
|---|---|
| `migrations/00050_library_tracker.sql` | Columns, history table, backfill |
| `internal/domain/entry.go` | Statuses, units, `Apply` |
| `internal/domain/event.go` | Snapshots and `MergeEvent` |
| `internal/application/command/change.go` | Transactional change |
| `internal/application/command/completion.go` | Old mark / unmark and entry removal |
| `internal/infrastructure/write/repository.go` | Locked load, insert, update, delete, events |
| `internal/application/query/library.go` | Entry and list queries, review ratings |
| `internal/infrastructure/read/repository.go` | Entry, list and counts; old completion reads |
| `internal/delivery/http/library.go` | New endpoints and JSON |
| `internal/modules/reviews/...` | Batch rating lookup |

---

### Task 1: Migration

**Files:**
- Create: `migrations/00050_library_tracker.sql`
- Test: `internal/infrastructure/write/migration_integration_test.go`

**Interfaces:**
- Produces: columns `status, progress, rating, started_at, completed_at, updated_at` on `user_completions`; table `library_events(id, user_id, reviewable_type, reviewable_id, from_status, to_status, from_progress, to_progress, from_rating, to_rating, source, occurred_at)`.

- [ ] **Step 1: Write failing tests**
  - `TestTrackerMigrationKeepsMarks`: migrate to 49, insert a mark with `created_at = '2026-01-02T00:00:00Z'`, migrate to latest. Assert `status = 'completed'`, `completed_at = updated_at = created_at`, `progress`, `rating` and `started_at` NULL, and exactly one event with `from_status` NULL, `to_status = 'completed'`, `source = 'backfill'`, `occurred_at = created_at`.
  - `TestOldInsertFormStillWorks`: at latest, insert the three key columns only. Assert `status = 'completed'` and `completed_at` not NULL.
  - `TestTrackerConstraints`: SQLSTATE 23514 for status `paused`, rating 11, progress -1, `completed` with NULL `completed_at`, and `planned` with a `completed_at`.
  - `TestHistoryGoesWithEntry`: deleting the entry, the user or the movie leaves zero events for it.
  - `TestTrackerMigrationDown`: with one `planned` and one `completed` entry, `database.MigrateDownTo(ctx, pool, 49)` leaves only the completed one and no `library_events`.
- [ ] **Step 2: Run** `go test ./internal/modules/library/internal/infrastructure/write/ -run 'Tracker|OldInsert|History' -v`. Expected: FAIL, missing column `status`.
- [ ] **Step 3: Write the migration**
  - Up: add the columns with the defaults and checks from the spec's Data section; the completion check is `(status = 'completed') = (completed_at IS NOT NULL)`; set `completed_at = updated_at = created_at`; create `library_events` with the composite `ON DELETE CASCADE` key; add the four indexes from the spec; insert the backfill events.
  - Down: drop `library_events`, delete entries whose status is not `completed`, drop the indexes and columns.
- [ ] **Step 4: Run** `go test ./internal/modules/library/... -v`. Expected: PASS, including the existing rollback-to-40 test.
- [ ] **Step 5: Commit** `feat(library): add tracker columns and change history`

### Task 2: Domain rules

**Files:**
- Create: `internal/domain/entry.go`, `internal/domain/event.go`
- Test: `internal/domain/entry_test.go`, `internal/domain/event_test.go`

**Interfaces:**
- Produces:

```go
type Status string // StatusPlanned, StatusInProgress, StatusCompleted, StatusDropped
type Unit string   // UnitNone "", UnitEpisodes, UnitChapters, UnitPages
type Source string // SourceUser "user", SourceReview "review"

func ParseStatus(raw string) (Status, error) // FieldError "status"
func UnitFor(mediaType string) Unit

// OptionalInt: Set=false keeps the value; Set=true with nil Value clears it.
type OptionalInt struct { Set bool; Value *int }
type Change struct { Status *Status; Progress, Rating OptionalInt }

type State struct {
	Status                 Status
	Progress, Rating       *int
	StartedAt, CompletedAt *time.Time
	UpdatedAt              time.Time
}

// Apply returns the next state and whether anything changed. current is nil for a new entry.
func Apply(current *State, mediaType string, change Change, now time.Time) (State, bool, error)

type Snapshot struct { Status Status; Progress, Rating *int }
func (s State) Snapshot() Snapshot

type Event struct {
	ID         int64
	From       *Snapshot // nil when the event created the entry
	To         Snapshot
	Source     Source
	OccurredAt time.Time
}

type EventAction int // EventInsert, EventUpdate, EventDelete

// MergeEvent decides how a change is recorded, given the entry's latest event (may be nil).
func MergeEvent(last *Event, from *Snapshot, to Snapshot, source Source, now time.Time) (EventAction, Event)
```

- [ ] **Step 1: Write table tests for `Apply`**

| Case | Expected |
|---|---|
| nil + status `planned` | planned, no dates, changed |
| nil + progress 3, `anime_series` | `in_progress`, `StartedAt = now` |
| nil + progress 0 only; nil + rating 8 only | `FieldError{"status"}` |
| empty change | `FieldError{"body"}` |
| planned + progress 1 | `in_progress` |
| completed + progress 5; dropped + progress 5 | status unchanged |
| in_progress → completed | `CompletedAt = now`, progress and `StartedAt` kept |
| completed → completed | not changed, both dates kept |
| completed → in_progress | `CompletedAt` nil, original `StartedAt` kept |
| progress on `movie` or `game`, including null | `FieldError{"progress"}` |
| progress -1, 100001; rating 0, 11 | `FieldError` naming the field |
| rating set, then cleared with null | nil rating |
| same values again | not changed, `UpdatedAt` kept |

  Also assert `UnitFor` for all of `catalogcontract.Types()`.
- [ ] **Step 2: Write table tests for `MergeEvent`**

| Latest event | Change | Expected |
|---|---|---|
| nil | any | insert |
| `user`, 9m59s old | `user`, differs from its `From` | update: `From` and `OccurredAt` kept, `To` new |
| `user`, 10m old | `user` | insert |
| `review` or `backfill` | `user` | insert |
| `user`, 1m old | `review` | insert |
| `user`, 1m old | `user`, back to its `From` | delete |
| `user`, 1m old, `From` nil | `user` | update, never delete |

- [ ] **Step 3: Run** `go test ./internal/modules/library/internal/domain/ -v`. Expected: FAIL, undefined names.
- [ ] **Step 4: Implement.** Compare `*int` fields by value. `Apply` must not modify `current`.
- [ ] **Step 5: Run** the same command. Expected: PASS.
- [ ] **Step 6: Commit** `feat(library): add tracker status, progress and history rules`

### Task 3: Transactional write path

**Files:**
- Create: `internal/application/command/change.go`
- Modify: `internal/application/command/completion.go`, `internal/application/ports/repository.go`, `internal/infrastructure/write/repository.go`, `module.go`
- Test: `internal/application/command/completion_test.go`, `internal/infrastructure/write/repository_integration_test.go`

**Interfaces:**
- Consumes: everything from Task 2; `transaction.Manager`; existing `domain.Completion` as the entry key.
- Produces:

```go
// ports.Writer. Load, Insert, Update and the event methods require a transaction in ctx.
Load(ctx context.Context, key domain.Completion) (*domain.State, error) // FOR UPDATE; nil when absent
Insert(ctx context.Context, key domain.Completion, s domain.State) (bool, error) // false on conflict
Update(ctx context.Context, key domain.Completion, s domain.State) error
LastEvent(ctx context.Context, key domain.Completion) (*domain.Event, error)
SaveEvent(ctx context.Context, key domain.Completion, action domain.EventAction, e domain.Event) error
Delete(ctx context.Context, key domain.Completion) error
DeleteCompleted(ctx context.Context, key domain.Completion) error // only status = completed

func NewChangeHandler(repo ports.Writer, tx transaction.Manager, now func() time.Time) *ChangeHandler
func (h *ChangeHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key, change domain.Change, source domain.Source) (domain.State, error)

func NewMarkHandler(change *ChangeHandler, source domain.Source) *MarkHandler // Handle signature unchanged
func NewUnmarkHandler(repo ports.Writer) *UnmarkHandler                       // uses DeleteCompleted
func NewRemoveHandler(repo ports.Writer) *RemoveHandler
func (h *RemoveHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) error
```

- [ ] **Step 1: Write failing integration tests**
  - `TestChangeWritesEntryAndEvent`: progress 3 on a new series gives `in_progress` and one event; progress 4 a minute later keeps one event with `to_progress = 4`; progress 5 eleven minutes after the first gives a second event. Use the injected clock.
  - `TestChangeNoopWritesNothing`: the same change twice leaves one event and the same `updated_at`.
  - `TestChangeRollsBackWithEvent`: a `ports.Writer` wrapper whose `SaveEvent` fails leaves no entry.
  - `TestConcurrentCreate`: 10 goroutines send different progress for one new work. All succeed, there is one entry, and the latest event's `to_progress` equals the stored progress.
  - `TestConcurrentChangeAndRemove`: 20 parallel change / remove pairs return no error, and every event has an entry.
  - `TestChangeUnknownWork`: `ErrNotFound` for a random id and for a movie id under type `game`.
  - `TestUnmarkKeepsUnfinished`: Unmark on `in_progress` keeps it; on `completed` removes it. Remove deletes either.
  - Keep `TestMarkKeepsFirstTimeAndUnmarkIsIdempotent`, moved onto the handlers.
- [ ] **Step 2: Run** `go test ./internal/modules/library/... -run 'Change|Concurrent|Unmark|Mark' -v`. Expected: FAIL to compile.
- [ ] **Step 3: Implement the repository.** Follow `lists` for `transaction.TxFromContext`. Insert uses `ON CONFLICT DO NOTHING` and writes `completed_at` explicitly, because its column default is for the old binary only. SQLSTATE 23503 becomes `contract.ErrNotFound`.
- [ ] **Step 4: Implement `ChangeHandler`.** In one transaction: load, `Apply`, stop if unchanged, insert or update, `LastEvent`, `MergeEvent`, `SaveEvent`. If `Insert` returns false, load and apply again, at most 3 attempts, then return an error.
- [ ] **Step 5: Wire `module.go`:** the HTTP mark uses `SourceUser`, the `review.published` consumer uses `SourceReview`.
- [ ] **Step 6: Run** `go test -race ./internal/modules/library/... -v`. Expected: PASS.
- [ ] **Step 7: Commit** `feat(library): change entries with history in one transaction`

### Task 4: Review ratings by user

**Files:**
- Modify: `internal/modules/reviews/contract/ref.go`, `internal/modules/reviews/module.go`, `internal/modules/reviews/internal/infrastructure/read/reviews.go` and the reader port it implements
- Test: an integration test next to the existing ones in `internal/modules/reviews/internal/infrastructure/read/`

**Interfaces:**
- Produces:

```go
// reviews/contract
type UserRating struct { ReviewID uuid.UUID; Rating int }

// reviews.Module: published reviews only; works without one are absent from the map.
func (m *Module) UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]contract.UserRating, error)
```

- [ ] **Step 1: Write failing test** `TestUserMediaRatings`: a published review (rating 9) is returned with its id; a draft, another user's review and a key with the wrong type are absent; empty input returns an empty map without a query.
- [ ] **Step 2: Run** `go test ./internal/modules/reviews/... -run UserMediaRatings -v`. Expected: FAIL, undefined method.
- [ ] **Step 3: Implement** as one query joining `unnest($2::text[], $3::uuid[])`, reading the public `rating`, not `draft_rating`.
- [ ] **Step 4: Run** the same command. Expected: PASS.
- [ ] **Step 5: Commit** `feat(reviews): expose a user's published ratings by work`

### Task 5: Read path

**Files:**
- Create: `internal/application/query/library.go`, `internal/application/query/library_test.go`
- Modify: `internal/application/ports/repository.go`, `internal/infrastructure/read/repository.go`
- Test: `internal/infrastructure/read/repository_integration_test.go`

**Interfaces:**
- Consumes: `domain.State`, `domain.UnitFor`, `UserMediaRatings` from Task 4.
- Produces:

```go
// ports
type Entry struct {
	Media         catalogcontract.MediaObjectRef
	State         domain.State
	ProgressTotal *int
	Review        *reviewscontract.UserRating
}
type Filter struct { Status domain.Status; Type string; Limit, Offset int } // zero values: no filter
type StatusCounts struct { Planned, InProgress, Completed, Dropped int64 }
type Page struct { Items []Entry; Total int64; Counts StatusCounts }
type RatingReader interface {
	UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]reviewscontract.UserRating, error)
}

// ports.Reader gains
Entry(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*Entry, error) // nil: no entry; ErrNotFound: no such work
Library(ctx context.Context, userID uuid.UUID, f Filter) (Page, error)

// query
func NewEntryHandler(repo ports.Reader, ratings ports.RatingReader) *EntryHandler
func (h *EntryHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*ports.Entry, error)
func NewLibraryHandler(repo ports.Reader, ratings ports.RatingReader) *LibraryHandler
func (h *LibraryHandler) Handle(ctx context.Context, userID uuid.UUID, f ports.Filter) (ports.Page, error)
```

- [ ] **Step 1: Write failing integration tests**
  - `TestLibraryFiltersOrderAndCounts`: entries in all four statuses across two types. No status: `updated_at` descending. `completed`: `completed_at` descending. `type` narrows items, total and counts; `status` narrows items and total but not counts. Another user's entries never appear.
  - `TestLibraryCountsOnEmptyPage`: a status without entries returns no items, total 0 and the real counts.
  - `TestEntryTotals`: episodes for a series, chapters for a manga, pages for a book; nil for a movie and for a series without `episodes`; progress 14 with total 12 returns both unchanged.
  - `TestEntryAbsentAndUnknown`: nil for an untracked work, `ErrNotFound` for an unknown one.
  - `TestCompletionsIgnoreOtherStatuses`: old `List` and `Status` see only `completed` entries, dated and ordered by `completed_at`.
- [ ] **Step 2: Write failing unit tests** for the handlers with fakes: limit 0 becomes 20 and 100 becomes 50; offset 10001, an unknown type and an unknown status give a `FieldError`; `Review` is attached only to matching works; one rating lookup per page and none for an empty page; a rating lookup failure is returned as an error.
- [ ] **Step 3: Run** `go test ./internal/modules/library/... -run 'Library|Entry|Completions' -v`. Expected: FAIL to compile.
- [ ] **Step 4: Implement.** Take totals from `catalog_items.info` with a `CASE` on type. The existing completions test inserts explicit `created_at` values; make it set `completed_at` instead.
- [ ] **Step 5: Run** `go test ./internal/modules/library/... -v`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(library): read entries with totals, counts and review ratings`

### Task 6: HTTP endpoints, wiring, docs

**Files:**
- Create: `internal/delivery/http/library.go`, `internal/delivery/http/library_test.go`, `docs/frontend-library.md`
- Modify: `internal/delivery/http/handler.go` (`HandlerDeps`), `internal/delivery/http/routes.go`, `module.go`, `internal/app/modules.go`, `internal/http/routes/privacy_integration_test.go`, `docs/frontend-completions.md`, `CAPABILITY-MAP.md`

**Interfaces:**
- Consumes: `ChangeHandler`, `RemoveHandler` (Task 3); `EntryHandler`, `LibraryHandler` (Task 5).
- Produces: the five routes and JSON shapes in the spec's API section; `library.Dependencies.Reviews ports.RatingReader`, re-exported by `library` as an interface type. It is nil in the worker, which serves no HTTP.

- [ ] **Step 1: Write failing handler tests**
  - `TestPatchEntry`: `{"status":"in_progress","progress":7}` reaches the change handler with rating not set and source `user`; `{"rating":null}` arrives as set with a nil value. The 200 body has exactly the spec's entry keys, with explicit `null` for absent values.
  - `TestPatchEntryBadBody`: `[]`, malformed JSON, trailing data, an unknown key and a body over 1 KiB give 400 `VALIDATION_ERROR` "invalid request body", as `PutContentPreferences` in `users` does.
  - `TestPatchEntryRejects`, each 422 with the given `details.field`: `{}` → `body`; `{"status":null}`, `{"status":"paused"}`, `{"status":1}` → `status`; progress `7.5`, `"7"`, `99999999999999999999` → `progress`; rating `"8"` → `rating`.
  - `TestGetEntryAbsent`: body is `{"entry":null}`.
  - `TestDeleteEntry`: 204 with an empty body.
  - `TestLibraryList`: `status`, `type`, `limit` and `offset` are passed on; the body has `items[].mediaObject`, `items[].entry`, `total` and `statusCounts` with keys `planned`, `inProgress`, `completed`, `dropped`.
  - `TestLibraryAuth`: 401 without a token on GET / PATCH / DELETE entry and `/profile/library`; a denying `ProfileAccess` gives 404 and the list handler is not called; `no-store` on every response.
- [ ] **Step 2: Extend `privacy_integration_test.go`:** `/v1/profiles/:id/library` of a private profile is 404 for a guest and a non-follower, and 200 for the owner and an approved follower.
- [ ] **Step 3: Run** `go test ./internal/modules/library/internal/delivery/http/ ./internal/http/routes/ -v`. Expected: FAIL, routes missing.
- [ ] **Step 4: Implement.** Decode through `http.MaxBytesReader` with `DisallowUnknownFields` into `json.RawMessage` fields, so omitted and `null` differ. After a PATCH, build the response with `EntryHandler`; if the entry was removed in between, return 404.
- [ ] **Step 5: Wire** the reviews module into `library.Dependencies` in `internal/app/modules.go`.
- [ ] **Step 6: Write docs.** `docs/frontend-library.md` in Russian like its siblings: endpoints, JSON, units, creation rules, showing `reviewRating` over `rating`, hiding a total below the progress, history removal on delete. Mark `docs/frontend-completions.md` as superseded but still working. Update the `library` row in `CAPABILITY-MAP.md`.
- [ ] **Step 7: Run** `gofmt -l internal migrations`, `go vet ./...`, `go build ./...`, `go test -race ./...` with `TEST_DATABASE_URL` set. Expected: no `gofmt` output, everything passes, no library test skipped.
- [ ] **Step 8: Commit** `feat(library): add tracker endpoints`

## Before Release

- [ ] Run the API locally on a migrated database: create an entry, move progress, complete it, read the library, then check that the old completion endpoints agree.
- [ ] Check `EXPLAIN` for the library list with a few thousand entries for one user; keep the indexes only if they are used.
- [ ] Ask the user before pushing to `main`: it deploys to production and applies the migration.
