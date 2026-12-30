# review-hub ultimate, Stage 3 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Subscribers make battles with up to 8 options and an end, templates with up to 100 items and 20 tiers, and see one common rating made of everybody's tops.

**Architecture:** The end of a battle is one nullable column; whether it has ended is always decided by the database clock. Hard limits grow for everyone, the free limits are checked in the commands through the existing `billing.IsUltimate`. The rating is counted on request: SQL gives one score per item, a pure domain function turns scores into the entries the existing board already draws.

**Tech Stack:** Go, Echo v4, pgx v5, Goose; React 19, react-query, zod in `review-app`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-30-ultimate-battles-tier-lists-design.md`

## Global Constraints

- Free: 2-4 options, 50 items, 10 tiers, no end. Ultimate: 8 options, 100 items, 20 tiers, an end after 1, 3 or 7 days.
- Only the author needs the subscription. Voting, making, saving and copying a top never ask for it.
- The end of a subscription never deletes, hides or shortens a battle, a template or a top. It hides only the common rating.
- Refusal: 422 `VALIDATION_ERROR`, reason `ultimate_required`, field `options`, `durationDays`, `items` or `tiers`. A vote after the end: 409 `BATTLE_ENDED`.
- The app decides by `ended` from the server, never by the clock of the device. That clock is used only for the text "2 days left".
- An unknown subscription status allows the bigger size in the app and the server decides (same rule as `reviewBodyLimit`).
- Code, comments and commits in English; UI and bot texts in Russian and English through `tr(ru, en)`.
- Work on branch `ultimate-stage-3` in both repositories (`review-app`: create it from `17f8a44`); one commit per task, in the order of this plan, because the release pushes the commits in parts. Nothing is pushed without the owner's word: a push to `main` deploys.
- Do not touch the deleted `docs/frontend-*.md` (review-api) and the untracked `.claude/` (review-app). Stage files by path.
- Integration tests: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race ./<package>`. Never print `.env`.
- Frontend checks: `npm test`, `npm run test:ssr`, `npm run lint`, `npm run build`, run in parallel (the build before `test:ssr`).

**Refinements of the spec**, found while planning:

1. **Release order.** The released app refuses a battle with more than 4 options (`parseBattles.ts`: `.max(4)`), and one such battle fails the whole feed. So the app learns to read first, then the backend, then the editors. The spec is corrected.
2. **The end is checked in the statement after the lock.** Probed on PostgreSQL: a clock comparison inside `SELECT … FOR NO KEY UPDATE` is computed before the wait and lets a late vote through.
3. **The number of tops** is known only after the rating is loaded, and the spec loads it only when the tab opens. The tab says "Common rating" and gets "· 34" after the first opening.
4. **"1000+"** is shown when `topsCount` is 1000: the server never returns more.
5. **Tabs.** The tabs on the page of tops have no arrow keys; the new ones get them.
6. **The Ultimate link in the battle editor** opens a new tab only on the website. Inside Telegram a new tab is another browser without a sign-in, so there it opens in place and the existing "unsaved changes" question protects the form.

## Review Focus

1. A vote waits for the lock while the battle ends → 409, no vote is stored (Task 3).
2. A page with a running battle stays open past the end, the person votes → the card reloads itself and shows the result, in the feed too (Task 1).
3. The subscription ended, the template has 80 items: replace 5 and save → saved; add one → refused, the rest of the edit stays on the screen (Tasks 4, 7).
4. The template was changed after tops were made: removed items and tiers, other order → the rating has no holes and no error (Task 5).
5. A half-made top in the first tab, then the rating, then back → the arrangement is there, and leaving still asks (Task 2).

## Files

| Path | Responsibility |
|---|---|
| `migrations/00057_bigger_battles_lists.sql` | `battles.ends_at`, wider positions |
| `internal/modules/battles/` | options, end, results for everyone after it |
| `internal/modules/feed/` | the same rule in the feed |
| `internal/modules/lists/internal/domain/rating.go` | scores → entries |
| `internal/modules/lists/internal/infrastructure/read/rating.go` | one score per item |
| `internal/modules/lists/internal/application/query/rating.go` | who may see the rating |
| `review-app/src/widgets/BattleCard/` | rows, time left, winner |
| `review-app/src/pages/ListTemplatePage/ui/{TemplateTabs,CommonRating}.tsx` | tabs and the rating |
| `review-app/src/features/promote-ultimate/model/useWithoutUltimate.ts` | "known to have no subscription" |

---

## Release part 1: the app can read (review-app)

### Task 1: Bigger and finished battles

**Files:**
- Modify: `src/entities/battle/{api/parseBattles.ts,model/types.ts,model/results.ts,index.ts}`, `src/features/vote-battle/model/{useVoteBattle.ts,voteCache.ts}`, `src/widgets/BattleCard/{BattleCard.tsx,BattleCard.css}`
- Create: `src/entities/battle/model/timeLeft.ts`, `server/battle-card.test.mjs`
- Test: `parseBattles.test.ts`, `results.test.ts`, `timeLeft.test.ts`, `voteCache.test.ts`, `src/entities/review/api/parseRemote.test.ts`

**Interfaces:**
- Produces: `BattlePoll` gets `endsAt?: string` and `ended: boolean` (missing in the answer → `false`); options 2 to 8
- Produces: `battleLeaders(options: readonly { id: string; votesCount?: number }[]): string[]` (every option with the most votes; empty when votes are hidden or all zero); `timeLeftText(endsAt: string, now: number): string`

- [ ] **Step 1: Failing tests.**

```ts
// parseBattles.test.ts and the feed in parseRemote.test.ts
assert.equal(parse({ ...battle, options: eight }).options.length, 8);
assert.throws(() => parse({ ...battle, options: [...eight, ninth] }));
assert.equal(parse(battle).ended, false); // an answer of the old server
const done = parse({ ...battle, endsAt: "2026-12-31T10:00:00Z", ended: true });
assert.deepEqual([done.endsAt, done.ended], ["2026-12-31T10:00:00Z", true]);
// results.test.ts
assert.deepEqual(leaders(3, 1), ["0"]);
assert.deepEqual(leaders(2, 1, 2), ["0", "2"]);
assert.deepEqual(leaders(0, 0), []);
assert.deepEqual(leaders(undefined, undefined), []);
// timeLeft.test.ts, now = 0, "До конца: …" / "… left"
// 30 min and a moment already past → "До конца меньше часа"; 5 h → "До конца: 5 часов";
// 24 h → "До конца: 24 часа"; 71 h 59 min → "До конца: 3 дня"; 7 days → "До конца: 7 дней"
```

- [ ] **Step 2: Run** `npm test`. Expected: the new tests fail.
- [ ] **Step 3: Implement.** Up to 24 hours: hours, rounded up. Above: days, rounded to the nearest. `replaceInFeed` also carries `endsAt` and `ended`; add this to its test.
- [ ] **Step 4: Failing card tests** in `server/battle-card.test.mjs` (jsdom and vite as in `list-items-upload.test.mjs`, session stub as in `profile-tabs.test.mjs`):
  - 5 and 8 options → container has `battle-card__options--rows`; 2 and 4 → it has not.
  - finished, votes 3/1, a guest → "Завершена", every option `disabled`, one option with `battle-card__option--winner` and the hidden text "Победитель".
  - finished 2/2 → "Ничья", two marked options. Finished 0/0 → "Завершена, никто не проголосовал", none marked.
  - running with an end → "До конца"; without an end → no such text.
  - `PUT /vote` answers 409 `BATTLE_ENDED` → `GET /battles/:id` is asked once, the card in the feed shows the result, no error text is left.
- [ ] **Step 5: Implement.** After `BATTLE_ENDED`, `useVoteBattle` calls `fetchBattle` and puts the answer into the same three caches as a vote; if this read fails, the text is "Голосование завершено" / "Voting has ended". Winner: gold border (`--color-gold`) and a star next to the title; meaning is never given by colour alone. The time text has `suppressHydrationWarning`: server and browser count it a moment apart.
- [ ] **Step 6: Run** all frontend checks. Expected: PASS, the existing SSR battle tests unchanged.
- [ ] **Step 7: Commit** `feat(battles): show up to 8 options, the time left and the winner`

### Task 2: The common rating of a template

**Files:**
- Create: `src/pages/ListTemplatePage/ui/{TemplateTabs.tsx,CommonRating.tsx}`, `server/template-rating.test.mjs`
- Modify: `src/entities/list/{api/parseLists.ts,api/listsApi.ts,model/types.ts,index.ts}`, `src/pages/ListTemplatePage/ui/{ListTemplatePage.tsx,ListTemplatePage.css}`, `src/pages/ListResultPage/ui/ListResultPage.tsx`
- Test: `src/entities/list/api/parseLists.test.ts`

**Interfaces:**
- Consumes (built in Task 5): `GET /v1/list-templates/:id/rating` → `{ topsCount, minTops, entries }`; `hasRating` in a template and in `template` of a top
- Produces: `Template.hasRating: boolean`, `Result.template.hasRating: boolean` (missing → `false`); `type TemplateRating = { topsCount: number; minTops: number; entries: Entry[] }`; `fetchTemplateRating(id: string, signal?: AbortSignal): Promise<TemplateRating>`

- [ ] **Step 1: Failing tests.** Parser: a missing `hasRating` is `false`; a rating with a negative `topsCount` or a place 0 is refused. Page, in `template-rating.test.mjs`:
  - `hasRating: false` → no `role="tablist"`, the page is as today.
  - `hasRating: true` → two tabs, "Собрать свой" is selected, the rating is **not** asked.
  - open the second tab → one request, address ends with `?tab=rating`, the tab reads "Общий рейтинг · 34", an item in its tier, an item missing from `entries` under "Мало оценок".
  - `topsCount: 1` → "Рейтинг появится после 3 топов. Сейчас: 1". `topsCount: 1000` → "1000+".
  - 404 → "Рейтинг недоступен"; 500 → "Повторить" asks again.
  - place an item in the first tab, open the rating, come back → the item is still placed and `history.state` still has the mark of the unsaved-changes guard.
  - ArrowRight and ArrowLeft move the choice and the focus; `aria-controls` points at existing panels.
  - a page opened with `?tab=rating` starts on the rating.
- [ ] **Step 2: Run** the parser tests and the new file. Expected: FAIL.
- [ ] **Step 3: Implement.** Both panels stay mounted, the closed one is `hidden`. The tab is component state that starts from `?tab=rating`; the address is changed with `history.replaceState(history.state, "", url)`, because a router navigation would drop the mark of `useUnsavedChangesGuard`. The rating is drawn by `ListBoard` with `layoutFromResult({ ...template, entries })`; `layout.unplaced` is the "Мало оценок" group. Query key `["list-template-rating", id]`, `staleTime` one minute.
- [ ] **Step 4: Link from a top.** `ListResultPage` shows "Общий рейтинг" to `/list-templates/<id>?tab=rating` when `template.id && template.hasRating`.
- [ ] **Step 5: Run** all frontend checks. Expected: PASS.
- [ ] **Step 6: Commit** `feat(lists): show the common rating of a template`

---

## Release part 2: the server (review-api)

### Task 3: Battles with 8 options and an end

**Files:**
- Create: `migrations/00057_bigger_battles_lists.sql`
- Modify: battles `domain/battle.go`, `application/command/create.go`, `application/ports/ports.go`, `infrastructure/{read,write}/repository.go`, `delivery/http/{handler.go,json.go,routes.go}`, `contract/errors.go`, `module.go`; feed `application/ports/feed.go`, `infrastructure/read/repository.go`, `delivery/http/handler.go`; `internal/app/modules.go` (`Ultimate: billingMod`)
- Test: `domain/battle_test.go`, `internal/http/routes/battles_integration_test.go`

**Interfaces:**
- Produces: `domain.New(id, authorID uuid.UUID, question string, options []Option, durationDays int, now time.Time) (Battle, error)` (0 is "no end"), `Battle.EndsAt *time.Time`, `FreeOptions = 4`, `MaxOptions = 8`, `CheckDuration(days int) error`
- Produces: `ports.Ultimate interface { IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error) }`; `CreateHandler.Handle(ctx, authorID, question, in, durationDays *int)`; `contract.ErrEnded`, `contract.ReasonUltimateRequired = "ultimate_required"`
- Produces, JSON of both modules: `endsAt` (RFC 3339, omitted without an end), `ended` (always present)

- [ ] **Step 1: Migration,** for Tasks 3 to 5:

```sql
ALTER TABLE battles
    ADD COLUMN ends_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT battles_ends_at_chk CHECK (ends_at > created_at);
```

  Then replace each check (drop and add in one `ALTER TABLE`): `battle_options_position_chk` 0-7; `list_template_items_position_chk` and `list_template_version_items_position_chk` 0-99; `list_template_tiers_position_chk` and `list_template_version_tiers_position_chk` 0-19; `list_result_entries_position_chk` 1-100. Down restores the old ranges with `NOT VALID`, so bigger rows neither block it nor disappear, and drops the column.

- [ ] **Step 2: Failing tests.** Alice gets a subscription with a row in `ultimate_payments` (as in `ultimate_cosmetics_integration_test.go`), bob has none; `Ultimate` is the real billing module.
  - 5 options: bob → `options/ultimate_required`, alice → 201. 8: alice → 201. 9: alice → `options/too_many`.
  - `durationDays` 1, 3, 7 → `endsAt` is `createdAt` plus that many days, `ended` false. 0, 2, −1 → `durationDays/invalid`. Bob with 3 → `durationDays/ultimate_required`.
  - a refused battle attaches no image and stores nothing.
  - `UPDATE battles SET created_at = NOW() - INTERVAL '2 days', ends_at = NOW() - INTERVAL '1 second'`: a guest and carol see `ended: true` and votes per option in the battle, the section, the profile and the feed; a vote, a repeated one too, → 409 `BATTLE_ENDED`; counters unchanged.
  - before the end the existing `hidden(...)` check still passes everywhere.
  - **late vote:** `ends_at` one second ahead, a test transaction holds the row with `FOR NO KEY UPDATE` for two seconds, a vote sent meanwhile → 409 and no row in `battle_votes`.
  - the subscription is removed → the running battle still takes votes and keeps its `endsAt`.
- [ ] **Step 3: Run** `go test ./internal/modules/battles/...` and the integration test. Expected: FAIL.
- [ ] **Step 4: Implement.** Order in `Handle`: hard count, duration, then `IsUltimate` before the transaction and only when options > 4 or a duration is given; a nil `Ultimate` is an ordinary author. `SetVote` adds `(SELECT COALESCE(ends_at <= clock_timestamp(), FALSE) FROM battles WHERE id = $1)` to its first query, which runs after `LockOpen`, and returns `ErrEnded` before any other check. Reads use `COALESCE(b.ends_at <= NOW(), FALSE)`; votes are shown to the author, to voters and once ended, in `scanBattle` and in `battleBranch`. `maxWriteBodyBytes = "32K"`.
- [ ] **Step 5: Run** the same and `go vet ./...`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(battles): up to 8 options and an end for subscribers`

### Task 4: Templates with 100 items and 20 tiers

**Files:**
- Modify: lists `contract/errors.go`, `domain/{common.go,template.go}`, `application/command/{save_template.go,template_state.go}`, `application/ports/ports.go`, `delivery/http/routes.go`, `module.go`; `internal/app/modules.go`
- Test: `domain/template_test.go`, `application/command/template_test.go`, `infrastructure/write/{schema,results}_integration_test.go`, `internal/http/routes/lists_integration_test.go`

**Interfaces:**
- Produces: `FreeItems = 50`, `FreeTiers = 10`, `MaxItems = 100`, `MaxTiers = 20`; `func CheckFreeSize(items, tiers, storedItems, storedTiers int) error`; `ports.Ultimate` as in Task 3; `NewSaveTemplateHandler(repo, catalog, images, types, ultimate, tx)`, `NewCopyTemplateHandler(repo, ultimate, tx, quota)`

- [ ] **Step 1: Failing tests.**
  - `CheckFreeSize`: (50,10,0,0) passes; (51,1,0,0) → `items/ultimate_required`; (1,11,0,0) → `tiers/ultimate_required`; (80,1,80,1) and (79,1,80,1) pass; (81,1,80,1) is refused; (60,1,50,1) is refused.
  - domain: 100 items and 20 tiers pass, 101 and 21 → `too_many` (the old 51 and 11 cases move here).
  - command, no subscription: 51 items → refused and nothing attached; a stored 80: reorder, replace 5, remove 1 pass, one more is refused; `RefreshItem`, publish and unpublish pass; copy is refused; `IsUltimate` is **not** asked for a save within 50 and 10. With the subscription all pass.
  - HTTP: a template of 100 items is made by a subscriber, bob without one makes, saves, publishes and copies a top of 100 items.
  - HTTP: a save with 100 titles of 150 escaped emoji is answered 200, not 413.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** The subscription is read before the transaction: in a save only when above a free limit, in a copy always (its size is known only after the lock, and a second connection must not be taken while holding one). The size is compared inside, after `lockOwnTemplate`; in a copy the stored size counts as 0. `maxWriteBodyBytes = "256K"`.
- [ ] **Step 4: Run** `go test ./internal/modules/lists/...` with the database and the route tests. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lists): templates of 100 items and 20 tiers for subscribers`

### Task 5: Counting the common rating

**Files:**
- Create: lists `domain/{rating.go,rating_test.go}`, `infrastructure/read/rating.go`, `application/query/rating.go`, `infrastructure/write/rating_integration_test.go`
- Modify: `application/ports/ports.go`, `infrastructure/read/{templates.go,results.go}`, `delivery/http/{json.go,templates.go,handler.go,routes.go}`, `module.go`

**Interfaces:**
- Produces: `type ItemScore struct { ItemID uuid.UUID; People int; Score float64 }` (0 best, 1 worst); `func Rating(t Template, scores []ItemScore) []Entry`; `MinRatingTops = 3`, `MaxRatingTops = 1000`
- Produces: `RatingReader.RatingScores(ctx, templateID uuid.UUID) (tops int, scores []domain.ItemScore, err error)`; `TemplateView.HasRating`, `ResultView.HasRating`
- Produces: the endpoint and flags of Task 2. In a top `hasRating` stands inside `template`, next to `id`, and only when `id` is there

- [ ] **Step 1: Failing domain tests.** `Rating` for current tiers S, A, B, C, D:
  - scores 0, 0.25, 1 → S, A, D; 0.125 (exactly between S and A) → A; 0.124 → S; one tier → everything in it.
  - fewer than 3 people → not in the entries; an id that is not in the template → skipped.
  - equal scores → more people first, then the order of the template; `0.1+0.2` and `0.3` are equal.
  - positions are 1..n inside each tier, and 1..n in a numbered list, which has no `TierID`.
- [ ] **Step 2: Implement** `Rating`. Scores are rounded to 9 digits before comparing. Tier index: `floor(score*(tiers-1) + 0.5 + 1e-6)`.
- [ ] **Step 3: Failing integration tests** (tops written with SQL, times set directly):
  - 2 people → `topsCount` 2, no entries; 3 → entries.
  - two public tops of one person → only the later one counts. Draft, link-only, hidden and deleted tops do not count.
  - tops of two versions, where the second has other tiers and one item removed: values are taken within their own version, the removed item is absent, an item added later is judged only by tops of the new version.
  - numbered list X, Y, Z, W, V: three tops hold only X, Y and three only Z, Y → Y (0.25), X, Z (0.375 each: first in three, the middle of the places left in the other three); W and V are not in the entries.
  - collection, draft, unpublished template, author without a subscription → 404 and `hasRating` false; the subscription is back → 200. A hidden template → 404 for others. A guest reads a public and a link-only one.
  - 1,001 people → `topsCount` 1000 and the oldest top does not count.
  - 1,000 tops of 100 items → under 300 ms (skipped with `-short`; without `-race`).
- [ ] **Step 4: Implement the query.** Tried on generated data, 1,000 tops of 100 items: about 100 ms for both formats. Without `MATERIALIZED` on `sizes` PostgreSQL counts the items again for each of the 100,000 rows: 400 ms. `$2` is `MaxRatingTops`, `$3` is "numbered list".

```sql
WITH people AS (
    SELECT DISTINCT ON (r.author_id) r.id, r.version_id, r.first_published_at
    FROM list_results r
    WHERE r.template_id = $1 AND r.status = 'published' AND r.visibility = 'public'
        AND r.deleted_at IS NULL AND r.moderation_hidden_at IS NULL
    ORDER BY r.author_id, r.first_published_at DESC, r.id DESC
), tops AS MATERIALIZED (
    SELECT id, version_id FROM people ORDER BY first_published_at DESC, id DESC LIMIT $2
), sizes AS MATERIALIZED (
    SELECT v.version_id,
        (SELECT COUNT(*) FROM list_template_version_items i WHERE i.version_id = v.version_id) AS items,
        (SELECT COUNT(*) FROM list_template_version_tiers x WHERE x.version_id = v.version_id) AS tiers
    FROM (SELECT DISTINCT version_id FROM tops) v
), placed AS (
    SELECT t.id, COUNT(e.item_id) AS n
    FROM tops t LEFT JOIN list_result_entries e ON e.result_id = t.id GROUP BY t.id
)
SELECT (SELECT COUNT(*) FROM tops)::int, vi.item_id, COUNT(e.item_id)::int,
    AVG(CASE
        WHEN NOT $3 THEN vt.position::float8 / GREATEST(s.tiers - 1, 1)
        WHEN e.item_id IS NULL THEN ((p.n + 1 + s.items)::float8 / 2 - 1) / GREATEST(s.items - 1, 1)
        ELSE (e.position - 1)::float8 / GREATEST(s.items - 1, 1) END)
FROM tops t
JOIN sizes s USING (version_id)
JOIN placed p ON p.id = t.id
JOIN list_template_version_items vi ON vi.version_id = t.version_id
LEFT JOIN list_result_entries e ON e.result_id = t.id AND e.item_id = vi.item_id
LEFT JOIN list_template_version_tiers vt ON vt.version_id = t.version_id AND vt.tier_id = e.tier_id
GROUP BY vi.item_id
```

  With tiers an item nobody placed has a NULL average: scan it as 0 people. Leave a comment `shortcut: counted on every request, cache for a minute if a template gets thousands of views an hour`.
- [ ] **Step 5: The rest.** `hasRating` is one SQL expression used by both reads: published, not a collection, `EXISTS (SELECT 1 FROM ultimate_users s WHERE s.user_id = t.author_id)`. The query handler opens the template through `GetTemplateHandler`, so the access rule stays in one place. The answer uses `private(c, isOwner)`.
- [ ] **Step 6: Run** the lists tests with the database and `go test ./...`. Expected: PASS.
- [ ] **Step 7: Commit** `feat(lists): common rating of a template`

---

## Release part 3: the app can create (review-app)

### Task 6: Battle editor

**Files:**
- Create: `src/features/promote-ultimate/model/useWithoutUltimate.ts`
- Modify: `src/pages/CreateBattlePage/{model/battleDraft.ts,model/createError.ts,ui/CreateBattlePage.tsx,ui/CreateBattlePage.css}`, `src/entities/battle/model/types.ts`, `src/features/promote-ultimate/index.ts`
- Test: `battleDraft.test.ts`, `createError.test.ts`, create `server/battle-editor.test.mjs`

**Interfaces:**
- Produces: `useWithoutUltimate(): boolean`, true only when a signed-in person is known to have no subscription; `refetchOnWindowFocus: "always"`, a failed read is "unknown"
- Produces: `BattleDraft.durationDays: 1 | 3 | 7 | null`; `BattleInput.durationDays?: 1 | 3 | 7`; `maxOptions(withoutUltimate: boolean): 4 | 8`

- [ ] **Step 1: Failing tests.** `toBattleInput` omits `durationDays` for "never"; a chosen duration makes the draft dirty; 8 options are ready, 9 are not. `createError`: `options/ultimate_required` → "Больше 4 вариантов — с review-hub ultimate", `durationDays/ultimate_required` → "Срок битвы — с review-hub ultimate". Page:
  - subscriber: "Добавить вариант" works up to 8; the choice of the end has 4 values; the confirmation says "Голосование закончится через 3 дня".
  - without: the button is gone at 4, a line says "До 8 вариантов и срок битвы — с review-hub ultimate" with a link; the durations are disabled, "Без срока" is chosen.
  - the link has `target="_blank" rel="noopener"` on the website and none inside Telegram (`isInsideTelegram()`).
  - the server refuses with `ultimate_required` → the text is shown, the form is kept, the subscription is asked again.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** The end is a `fieldset` of radio buttons, "Когда закончится". `newDraft` and `isDraftDirty` cover the new field.
- [ ] **Step 4: Run** all frontend checks. Expected: PASS.
- [ ] **Step 5: Commit** `feat(battles): 8 options and an end in the editor`

### Task 7: Template editor

**Files:**
- Modify: `src/pages/ListTemplateEditorPage/{model/templateDraft.ts,ui/ListTemplateEditorPage.tsx,ui/ItemsEditor.tsx,ui/TiersEditor.tsx}`, `src/features/manage-list/model/errorMessage.ts`
- Test: `templateDraft.test.ts`, `errorMessage.test.ts`, `server/list-items-upload.test.mjs`

**Interfaces:**
- Consumes: `useWithoutUltimate()` from Task 6
- Produces: `templateLimits(withoutUltimate: boolean, saved: Pick<Template, "items" | "tiers">): { items: number; tiers: number }`; `ItemsEditor` and `TiersEditor` get `max: number`; `LIMITS` loses `items` and `tiersMax`

- [ ] **Step 1: Failing tests.** `templateLimits`: subscriber or unknown → 100/20; without → 50/10; without, 80 saved items and 12 tiers → 80/12. `ownerActionMessage` for `items/ultimate_required` (copying) and `fieldReasonMessage("ultimate_required")` → "Больше 50 элементов и 10 тиров — с review-hub ultimate". `ItemsEditor` with `max` 50 and 50 items: "50/50", adding is disabled; an upload finished after the limit was reached adds nothing.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** The catalog window says "Достигнут лимит: N элементов" with the real N. At the free limit a line under the list explains Ultimate and links to it. After a refusal the draft stays on the screen and the subscription is asked again.
- [ ] **Step 4: Run** all frontend checks. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lists): bigger templates in the editor`

### Task 8: Ultimate page

**Files:** `src/pages/UltimatePage/ui/{UltimateShowcase.tsx,UltimateShowcase.css}`, `server/ultimate-page.test.mjs`

- [ ] **Step 1: Failing test:** the page has the heading "Битвы и тир-листы" and the texts "до 8 вариантов", "1, 3 или 7 дней", "до 100 элементов и 20 тиров", "общий рейтинг".
- [ ] **Step 2: Implement** a section in `Perks` after "Фото в обзорах": a finished sample battle of 5 options drawn by the real `BattleCard` inside `inert`, as `SampleReview` does, and a short list of the rest. The terms on this page, if they list what is included, get the same words.
- [ ] **Step 3: Run** all frontend checks. Expected: PASS. **Step 4: Commit** `feat(ultimate): tell about battles and tier lists`

---

## Release part 4: texts (review-api)

### Task 9: Bot terms and invoice

**Files:** `internal/app/bot/payments.go`, `payments_test.go`, `internal/modules/billing/internal/application/command/create_stars_invoice.go`

- [ ] **Step 1: Failing test** next to the existing `/terms` one: both languages name 8 options, the end of a battle, 100 items, 20 tiers and the common rating; "After it ends" says that battles and templates stay, a big template can be edited but not enlarged or copied, and the common rating is hidden until a new payment.
- [ ] **Step 2: Implement.** The invoice text gets "большие битвы и тир-листы" / "bigger battles and tier lists"; `TestInvoiceDescriptionFitsTelegram` (255 characters) stays green.
- [ ] **Step 3: Run** `go test ./...`. Expected: PASS. **Step 4: Commit** `feat(bot): name battles and tier lists in the terms`

---

## Final check

- [ ] All tests, linters and builds of both repositories, and the migration up, down and up again on the test database.
- [ ] Live, on this computer with a temporary database: a subscriber makes a battle of 8 with an end and a template of 100 items; three more people make tops; the rating matches one counted by hand; `ends_at` is moved into the past and a guest sees the winner.
- [ ] By eye, both themes, 375 px and desktop: cards of 2, 4, 5 and 8 options, running, finished, draw; both editors with and without the subscription; the tabs from the keyboard.
- [ ] Arranging 100 items with a 6x slowed processor: a dragged item follows the finger without visible stops. If it does not, say so to the owner before the release.
- [ ] The app of release part 1 against the server released today (no new fields) and against the new one: nothing visible breaks.
- [ ] One independent review of both branches with the Review Focus above.

## Release (only on the owner's word)

1. `review-app` up to the commit of Task 2. 2. `review-api` up to the commit of Task 5. 3. `review-app`, the rest. 4. `review-api`, the rest. Each push only after the previous one is deployed and the site answers. Then the check with a real subscriber from the spec.
