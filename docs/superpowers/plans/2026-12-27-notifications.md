# Notifications Rework Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Group notifications, stop repeats, add battle votes, top likes and approved requests, and rewrite the texts.

**Architecture:** `notifications` stores facts and one open card per group (partial unique index); `notification_actors` remembers who was already counted. Texts are rendered from the facts on read and for a push. `battles` and `lists` expose small public refs, as `reviews` does.

**Tech Stack:** Go, pgx v5, Goose, Echo v4.

**Spec:** `docs/superpowers/specs/2026-12-27-notifications-design.md`

## Global Constraints

- Existing response fields stay; `title` ≤ 128 and `body` 1–1024 characters (the current app validates this).
- Battle voters are never named or stored in `actor_id`.
- The bot never sends comment text.
- No changes in `review-app`. `docs/frontend-*.md` in Russian, everything else in English. Commit only on the user's go-ahead.

## Review Focus

1. The same event delivered twice → one card, one push, same count (Task 2).
2. Like, unlike, like again, also after the card was read → nothing new (Task 2).
3. A vote for a deleted or hidden review, top or battle → skipped, the outbox is not blocked (Task 3).
4. Cards created before the migration → new texts, still open the review (Task 2).
5. A missing or invalid `MINI_APP_URL` → a push without a button (Task 3).

---

### Task 1: Texts

**Files:** Modify `internal/modules/notifications/internal/domain/render.go`, `render_test.go`.

**Interfaces (produces):** `domain.Type*` constants, `domain.Types []string`, `domain.Facts{Type, Actor, Subject string; Count int}`, `Title(i18n.Locale, Facts) string`, `Body(i18n.Locale, Facts) string`, `Excerpt(string) string`.

- [x] Failing table test: every sentence of the spec in both languages, counts 1, 2, 5, 11, 21, a card without a subject or an actor; `Excerpt` hides spoilers, joins lines and cuts at 140 characters.
- [x] Implement. `go test ./internal/modules/notifications/...` passes.

### Task 2: Cards

**Files:** Create `migrations/00054_notification_groups.sql`; modify `ports/repository.go`, `write/repository.go`, `command/create_notification.go`, `command/update_prefs.go`, `delivery/http/handler.go` of `notifications`. Test: `internal/http/routes/notifications_integration_test.go`.

**Interfaces (produces):** `InboxRepository.Save(ctx, Notification, Grouping) (created bool, err error)`, `Grouping{Key string; ActorID uuid.UUID; OncePerActor bool; CountActors bool}`, `PrefRepository.Patch(ctx, userID, map[string]bool) error`.

- [x] Failing integration test: two likes → one card with `count` 2, two actors and one push; repeats change nothing, also after reading; a third like after reading opens a new card with only that person; follows group; a legacy row gets the new text.
- [x] Migration, repository, handler. The test passes.

### Task 3: New events and the button

**Files:** Create `battles/contract/ref.go`, `lists/contract/ref.go`, `consumer/battle_voted.go`, `consumer/list_voted.go`; modify `battles/module.go`, `lists/module.go`, their read repositories, `social/.../follow.go`, `consumer/{voted,followed,comment_created,follow_requested}.go`, `reviews/contract/comments.go`, `notifications/module.go`, `internal/app/{modules,worker/bootstrap}.go`.

**Interfaces (produces):** `battles.Module.PublicBattleRef(ctx, id) (contract.BattleRef, error)`, `lists.Module.PublicResultRef(ctx, id) (contract.ResultRef, error)`; `user.followed` gets `approved` and `notificationId` when a request is approved.

- [x] Failing tests: battle card has the total and no actors; top like; approval notifies only the requester; hidden objects are skipped without an error; the button URL for every type; no button without a valid URL.
- [x] Implement, then `go vet ./... && go test -race ./...` with `TEST_DATABASE_URL`.

### Task 4: Frontend document

- [x] Write `docs/frontend-notifications.md`; correct the notification parts of `docs/frontend-comments.md` and `README.md`.
