# User Completions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Users mark catalog works as completed (read / watched / played); the profile gets a completions tab; publishing a review marks the work automatically.

**Architecture:** New BC `library` (`internal/modules/library`) shaped like `social`: domain → command/query handlers → pgx read/write repos → Echo delivery. Owns table `user_completions`. Consumes `review.published` in the worker. Reads titles through the `catalog_items` view.

**Tech Stack:** Go 1.27, pgx v5, Goose, Echo v4.

**Spec:** `docs/superpowers/specs/2026-12-17-user-completions-design.md`

## Global Constraints

- Module id `library`; does not import other modules' `internal`; uses `catalog/contract.ParseKey` for `:type/:id`.
- Migration file `migrations/00045_user_completions.sql`.
- Page: default limit 20, max 50; offset ≤ 10 000, else 422 `VALIDATION_ERROR` field `offset`.
- JSON field names camelCase: `completed`, `completedAt`, `mediaObject{id,type,title,originalTitle,posterUrl}`, `items`, `total`.
- Errors follow `social` `mapError` shape (422 field / 404 / 401). Code, comments, commits in English.

## Review Focus

1. Private profile: `GET /profiles/:id/completions` by a non-follower → 404 via `ProfileAccess` (route test with middleware wired).
2. Marking a non-existent work → 404, not 500 (trigger raises 23503 → map to `ErrNotFound`).
3. Repeated `PUT` keeps the original `completedAt` (ON CONFLICT DO NOTHING + read back).
4. Outbox redelivery of `review.published` → no error, single row.
5. Deleting a catalog work removes its completions; deleting a user cascades.

---

### Task 1: Migration

**Files:** Create `migrations/00045_user_completions.sql`; Test `internal/modules/library/internal/infrastructure/write/repository_integration_test.go` (migrations applied via goose like `reviews/.../top_reviews_integration_test.go`).

- [ ] Up: table `user_completions (user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE, reviewable_type TEXT NOT NULL, reviewable_id UUID NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), PRIMARY KEY (user_id, reviewable_type, reviewable_id))`; index `(user_id, created_at DESC, reviewable_id DESC)`; index `(reviewable_type, reviewable_id)`; trigger `user_completions_reviewable_check` using `catalog_reviewable_check()`; function `catalog_item_drop_completions()` + AFTER DELETE trigger `<table>_drop_completions` on all 14 catalog tables; backfill `INSERT ... SELECT author_id, reviewable_type, reviewable_id, created_at FROM reviews WHERE status='published' ON CONFLICT DO NOTHING`.
- [ ] Down: drop triggers, function, table.
- [ ] Integration tests: insert unknown work fails with 23503; delete work removes row; backfill copies a published review and skips a draft.
- [ ] Commit `feat(library): add user_completions table`.

### Task 2: Domain, write path, commands

**Files:** `internal/modules/library/contract/errors.go` (ErrNotFound, ErrInvalid, FieldError as in social), `internal/domain/completion.go`, `internal/application/ports/repository.go`, `internal/application/command/completion.go`, `internal/infrastructure/write/repository.go`.

**Interfaces (produces):**
- `domain.NewCompletion(userID uuid.UUID, media catalogcontract.Key) (domain.Completion, error)`
- `ports.Writer{ Mark(ctx, domain.Completion) (time.Time, error); Unmark(ctx, userID uuid.UUID, media catalogcontract.Key) error }`
- `command.MarkHandler.Handle(ctx, userID, media) (time.Time, error)`, `command.UnmarkHandler.Handle(ctx, userID, media) error`

- [ ] Unit tests: nil user / zero key rejected; Mark returns stored time; Unmark of absent row is not an error.
- [ ] Write repo: `INSERT ... ON CONFLICT DO NOTHING` then `SELECT created_at`; SQLSTATE 23503 → `contract.ErrNotFound`.
- [ ] Integration test: repeated Mark returns the first `created_at`.
- [ ] Commit.

### Task 3: Read path and queries

**Files:** `internal/application/query/completions.go`, `internal/infrastructure/read/repository.go`.

**Interfaces (produces):**
- `ports.Item{ Media catalogcontract.MediaObjectRef; CompletedAt time.Time }`
- `ports.Reader{ List(ctx, userID uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error); Status(ctx, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error) }`
- `query.ListHandler.Handle(ctx, userID, typeCode, limit, offset)`, `query.StatusHandler.Handle(ctx, userID, media)`

- [ ] Query: `JOIN catalog_items mo ON mo.type = c.reviewable_type AND mo.id = c.reviewable_id`, `ORDER BY c.created_at DESC, c.reviewable_id DESC`; total via separate `COUNT(*)` with the same filter. Unknown `type` → FieldError `type`.
- [ ] Integration tests: order, type filter, total, offset > 10 000 rejected.
- [ ] Commit.

### Task 4: HTTP, consumer, wiring, docs

**Files:** `internal/delivery/http/{handler.go,routes.go,handler_test.go}`, `internal/application/consumer/published.go`, `module.go`, `events.go`; modify `internal/app/modules.go`, `internal/app/worker/bootstrap.go`, `internal/http/routes/api.go`, `CAPABILITY-MAP.md`; create `docs/frontend-completions.md`.

- [ ] Routes: see spec API list; `PUT`/`DELETE`/`GET .../completion` require auth; profile route uses optional auth + `ProfileAccess`; `Cache-Control: no-store` on all.
- [ ] Handler tests (fake handlers): 401 without auth; bad type → 422; PUT 200 body; DELETE 204; list body shape with `total`.
- [ ] Consumer: parse `authorId`, `mediaType`, `mediaObjectId`; malformed ids → nil (skip, like gamification); call Mark; `ErrNotFound` → nil. Unit test with fake writer.
- [ ] Wire module in app, worker `RegisterConsumers`, routes; add row to capability map and event table.
- [ ] `go build ./... && go vet ./...` and full `go test -race ./...` with `TEST_DATABASE_URL`.
- [ ] Commit.
