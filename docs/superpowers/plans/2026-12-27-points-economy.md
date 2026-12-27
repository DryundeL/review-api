# Points Economy Rework Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Lower point income, triple shop prices, add battle achievements and an exclusive set for unlocking everything.

**Architecture:** `battles` writes outbox events in its write transactions and `gamification` consumes them, as for tops. Reward items are `shop_items` rows with `reward_only`, owned through `shop_purchases`. Migration `00053` changes prices, adds the catalog rows and credits past battles.

**Tech Stack:** Go, pgx v5, Goose, Echo v4; React and zod in `review-app`.

**Spec:** `docs/superpowers/specs/2026-12-27-points-economy-design.md`

## Global Constraints

- Catalog values come verbatim from the spec table.
- `gamification` imports `battles/contract` only.
- Source keys, shared by consumer and migration: `ach:battle:<battleId>:published`, `ach:battle_vote_given:<battleId>:<userId>`, `ach:battle_vote_recv:<battleId>:<userId>`.
- Code and comments in English. Commit only on the user's go-ahead.

## Review Focus

1. Parallel deliveries of one author's reviews → never more than 3 paid (Task 1).
2. Points of an activity set to 0 → its achievements still advance (Task 1).
3. A changed vote or an own vote → no progress (Task 2).
4. Buying a reward item by its id → refused, balance untouched (Task 3).
5. Migration down and up → prices and balances are not changed twice (Task 4).

### Task 1: Points and the daily review limit

**Files:** `internal/platform/config/config.go`, `internal/app/modules.go`, `internal/app/worker/bootstrap.go`, `gamification/module.go`, `consumer/{points,published,followed}.go`, `command/grant_points.go`, `ports/repository.go`, `write/repository.go`, `.env.example`, `deploy/env.example`; tests `consumer/points_test.go`, `write/economy_integration_test.go`.

**Interfaces (produces):**
- `POINTS_REVIEW_DAILY_LIMIT`, default 3, 0 means no limit; `PointsConfig.ReviewsPerDay int`
- `WalletWriter.CountGrantsSince(ctx, userID uuid.UUID, reason string, since time.Time) (int, error)`: locks the wallet first
- `GrantPointsHandler.HandleDaily(ctx, userID, amount, reason, sourceKey, perDay int) error`

- [ ] Failing tests: the 4th review of a day pays nothing but advances `reviews_published`; a review outside 24 hours frees a slot; 6 parallel grants pay 3; zero points still advance the metrics.
- [ ] Implement; defaults 5/0/1/2.

### Task 2: Battle events and consumers

**Files:** create `battles/contract/events.go`, `battles/internal/infrastructure/outbox/publisher.go`, `consumer/battles.go`, `consumer/battles_test.go`; modify `battles/internal/application/{ports/ports.go,command/create.go,command/vote.go}`, `battles/internal/infrastructure/write/repository.go`, both `module.go`; test `internal/http/routes/battles_integration_test.go`.

**Interfaces (produces):**
- `EventPublished = "battle.published"` `{id, authorId}`; `EventVoted = "battle.voted"` `{battleId, authorId, userId}`, first vote only
- `Writer.LockOpen(ctx, id) (authorID uuid.UUID, err error)`, `Writer.SetVote(...) (first bool, err error)`
- `NewBattlePublishedHandler(MetricAdvancer)`, `NewBattleVotedHandler(MetricAdvancer)`

- [ ] Failing tests: create writes one event; first vote writes one, a repeated and a changed vote none; consumers advance once per key; own votes nothing.
- [ ] Implement.

### Task 3: Completion set

**Files:** `ports/repository.go`, `write/repository.go`, `read/repository.go`, `command/advance_metric.go`, `delivery/http/handler.go`, both caches (new key versions).

**Interfaces (produces):**
- `ports.ShopItem.RewardOnly bool`, JSON `rewardOnly` (omitted when false)
- `AchievementWriter.GrantCompletionSet(ctx, userID uuid.UUID) error`, called on every applied metric event, so a deactivated achievement or a new set item reaches complete users with their next activity

- [ ] Failing tests: no set while one active achievement is missing; the set after the last; buying it is `ErrNotFound`; equipping it works for the owner only.
- [ ] Implement.

### Task 4: Migration `00053_points_economy.sql`

- [ ] Failing integration test: prices ×3; 11 achievements; credited, deleted, hidden, own votes; consumer event of a credited battle changes nothing; down and up again.
- [ ] Up and Down.

### Task 5: Shop page in `review-app`

**Files:** `src/entities/gamification/{model/types.ts,api/parseGamification.ts,api/parseGamification.test.ts}`, `src/pages/ShopPage/ui/ShopPage.tsx`.

- [ ] `ShopItem.rewardOnly: boolean`, default false; "За все достижения" instead of the price, no buy button; new help text.

### Task 6: Docs and full checks

- [ ] README, CAPABILITY-MAP, `docs/frontend-changes-2026-12-27.md`; `go vet`, `go test -race ./...` with a database, app tests, lint and build.
