# Achievement Notifications Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tell users about unlocked achievements in the inbox and through the bot.

**Architecture:** `unlock.granted` gains `title`; a new consumer in notifications turns it into a card
through `CreateNotificationHandler`. Unread achievements share the card `achievement`; a separate
repeat key `achievement:<id>` in `notification_actors` makes each one count once.

**Tech Stack:** Go, pgx, goose, PostgreSQL.

**Spec:** `docs/superpowers/specs/2027-01-02-achievement-notifications-design.md`

## Global Constraints

- Code, comments and migrations in English; `docs/frontend-*.md` in Russian. No frontend code.
- Nothing is committed without the owner's go-ahead.

## Review Focus

- The same event delivered twice, before and after the card was read: nothing changes.
- An event without `title` (published by the old version during a deploy): a text without quotes.
- Two achievements from one review: one push, `count = 2`.
- Migration down and up with achievement cards present.
- The switch is off: no card and no push.

### Task 1: Type, texts and storage

**Files:** modify `notifications/internal/domain/render.go`, `application/ports/repository.go`,
`application/command/{create_notification,links}.go`, `infrastructure/write/repository.go`; create
`migrations/00059_achievement_notifications.sql`. Tests: `render_test.go`, `create_notification_test.go`.

**Produces:** `domain.TypeAchievement = "achievement"`; `CreateInput.AchievementID *uuid.UUID`;
`ports.Grouping.OnceKey string` (empty: the repeat check uses `Key`).

- [ ] Tests: both texts for counts 1, 3 and no title; the card has no actor, `Grouping{Key: "achievement", OnceKey: "achievement:<id>", ActorID: recipient, OncePerActor: true, CountActors: true}`; the button opens `/achievements`. Run, see them fail.
- [ ] Implement; column `user_notification_settings.achievement_enabled BOOLEAN NOT NULL DEFAULT TRUE`. Run `go test ./internal/modules/notifications/...`.

### Task 2: Event

**Files:** modify `gamification` `advance_metric.go`, `ports/repository.go` (`UnlockCandidate.Title`),
`ListUnlockable`; create `notifications/internal/application/consumer/unlocked.go`; modify
`notifications/module.go`. Tests: `advance_metric_test.go`, `internal/http/routes/notifications_integration_test.go`.

**Produces:** payload `{userId, achievementId, code, title}`; `consumer.NewUnlockedHandler(create)`.

- [ ] Tests: the payload has the title; integration covers the Review Focus. Run, see them fail.
- [ ] Implement, then run the whole suite with `TEST_DATABASE_URL`, `go vet ./...` and `gofmt -l`.

### Task 3: Frontend document

- [ ] Write `docs/frontend-achievement-notifications.md`: contract, link, icon, settings group, checklist.
