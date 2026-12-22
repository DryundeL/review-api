# Top Achievements Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the block achievements with 18 achievements for publishing and liking tops.

**Architecture:** `lists` writes `list_result.published` and `list_result.voted` to the outbox inside its write transactions. Two new `gamification` consumers advance metrics idempotently. A migration swaps the catalog and credits past activity.

**Tech Stack:** Go, pgx v5, Goose, Echo v4.

**Spec:** `docs/superpowers/specs/2026-12-23-top-achievements-design.md`

## Global Constraints

- Catalog codes, titles, descriptions, targets, points and sort values come verbatim from the spec table.
- `gamification` imports `lists/contract` only, never `lists/internal`.
- Source keys, shared by consumer and migration: `ach:top:<resultId>:published`, `ach:top:<resultId>:format`, `ach:top_like_given:<resultId>:<userId>`, `ach:top_like_recv:<resultId>:<userId>`.
- Reward grants use reason `achievement` and source key `achievement:<achievementId>:<userId>`.
- Code and comments in English. Commit only on the user's go-ahead.

## Review Focus

1. Unlisted top switched to public → counted once (Task 1).
2. Publish, unpublish, publish again, or outbox redelivery → counted once (Task 2).
3. Author likes their own top → neither side advances (Task 2).
4. Event for a top already credited by the migration → no double count (Task 3).
5. Backfill for a user with no `gamification_profiles` row → row created, points granted (Task 3).

---

### Task 1: Events from `lists`

**Files:**
- Create: `internal/modules/lists/contract/events.go`, `internal/modules/lists/internal/infrastructure/outbox/publisher.go` (as in `reviews`, aggregate type `list_result`)
- Modify: `internal/modules/lists/internal/application/ports/ports.go`, `.../application/command/result.go`, `.../application/command/reactions.go`, `.../infrastructure/write/reactions.go`, `internal/modules/lists/module.go`
- Test: `.../application/command/result_test.go`, `.../infrastructure/write/reactions_integration_test.go`; update constructor calls in the other `write/*_integration_test.go`

**Interfaces (produces):**
- `contract.EventResultPublished = "list_result.published"`, payload `{id, authorId, format}`
- `contract.EventResultVoted = "list_result.voted"`, payload `{resultId, authorId, userId, isLike}`; `isLike` is `"true"`/`"false"`
- `ports.Publisher{ Publish(ctx, eventName, aggregateID string, payload any) error }`
- `ports.OpenResult{ AuthorID uuid.UUID; Visibility domain.Visibility }`, returned by `LockOpenResult` instead of the author id
- `NewResultHandler(repo, publisher, tx, quota)`, `NewReactionHandler(repo, comments, publisher, tx)`

- [ ] Failing unit tests: public publish emits one event with the format; unlisted publish emits none; `SetVisibility` unlisted → public emits one; public → public emits none; a publisher error fails the publish.
- [ ] Failing integration tests: a vote on a public top writes one `list_result.voted` outbox row with the author id; a vote on an unlisted top writes none.
- [ ] Emit from the shared `update` path when the result was not published and public before `fn` and is after it, in the same transaction. Emit votes after `UpsertVote`, public tops only.
- [ ] Run `go test ./internal/modules/lists/...`. Expected: PASS.

### Task 2: Consumers in `gamification`

**Files:**
- Create: `internal/modules/gamification/internal/application/consumer/top_published.go`, `top_voted.go`, `tops_test.go`
- Modify: `internal/modules/gamification/module.go` (subscribe both)

**Interfaces:**
- Consumes: events of Task 1, `AdvanceMetricHandler.Handle(ctx, userID, metric, delta, sourceKey) (bool, int, error)`
- Produces: `NewTopPublishedHandler(advance)`, `NewTopVotedHandler(advance)`, each with `Handle(ctx, eventName string, payload []byte) error`

- [ ] Failing tests: publish advances `tops_published` and `tops_format_<format>` by 1; an unknown format advances only `tops_published`; redelivery changes nothing; a like advances `top_likes_given` for the voter and `top_likes_received` for the author; a dislike and an own like advance nothing; malformed JSON returns an error; invalid ids are skipped without an error.
- [ ] Implement with the source keys above. Formats: `tiers`, `ranked`, `collection`.
- [ ] Run `go test ./internal/modules/gamification/...`. Expected: PASS.

### Task 3: Migration, backfill and docs

**Files:**
- Create: `migrations/00051_top_achievements.sql`, `internal/modules/gamification/internal/infrastructure/write/top_achievements_integration_test.go`
- Modify: `CAPABILITY-MAP.md` (gamification consumers), `README.md` (new icon codes)

- [ ] Failing integration tests: migrate to 50, seed tops and votes, migrate to 51. Assert the 3 old rows are inactive and 18 new ones active; a public top and its like are credited with unlocks and points; draft, unlisted, deleted and hidden tops, dislikes and own likes are not; a user without a gamification profile gets one; a consumer event for a credited top changes nothing.
- [ ] Up, in order: deactivate the 3 old rows; insert the 18 rows with fixed ids `a0000001-0001-4000-8000-000000000020` to `...031`; insert `achievement_metric_events`; aggregate them into `user_achievement_metrics`; insert `user_achievements`; insert `point_grants`; add the sums to `gamification_profiles`, creating missing rows. The format comes from `list_template_versions`.
- [ ] Down: reactivate the 3 old rows; delete the new unlocks, metrics, metric events and catalog rows. Granted points stay, because they may be spent; their `point_grants` rows stay too, so a repeated Up does not pay twice. Up therefore adds to balances only the grants it inserted (`INSERT ... RETURNING`).
- [ ] Run `go vet ./...` and `go test -race ./...` with `TEST_DATABASE_URL`. Expected: PASS, integration tests not skipped.
