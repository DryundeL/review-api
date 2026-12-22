# Library tracker: status, progress, quick rating, history — design

Status: approved 2026-12-22. Extends
[user completions](2026-12-17-user-completions-design.md).

## Intent

Today a user can only mark a work as completed, so there is little reason to return between
reviews. The tracker gives a daily reason: what I plan, what I am in the middle of, where I
stopped. It comes before the paid plan (Review Hub Plus), whose statistics need a history of
changes that cannot be reconstructed later. That is why history is recorded from day one.

Success: users come back to update entries. Weekly users who change at least one entry can be
counted from the history table.

## Goals

- One entry per user and work: status, progress, quick rating.
- Statuses: `planned`, `in_progress`, `completed`, `dropped`.
- History of changes, recorded by the server.
- Profile tab "Library" with status and type filters replaces the completions tab.
- Existing marks become `completed` with their original dates.
- Server and client can be released separately.

## Non-goals

- Billing, Plus limits, statistics screens, a history screen or endpoint.
- Import from Shikimori / MyAnimeList (next project), release reminders, recommendations.
- Per-episode records, rewatches, user-chosen dates, notes, custom statuses.
- Points or achievements for tracking: they would reward meaningless taps.

## Anti-goals

- A private profile leaking its library.
- Quick ratings changing the public average, which stays an average of published reviews.
- Two sources of truth for "completed".
- Losing existing marks or their dates.

## Approaches

1. **Current state only.** Smallest, but past activity can never be shown.
2. **Current state plus a change history** (chosen by the user). One more table and rules for
   corrections; data for yearly summaries accumulates immediately.
3. **A record per episode / chapter.** Most precise and allows rewatches, but the catalog has only
   totals, not episode lists, and the write volume is far higher.

In every approach the existing table is extended. A second table next to it would let
"completed" and "in progress" disagree.

## Data

Owned by the `library` module. Next free migration number (`00050` at the time of writing).

`user_completions` is altered in place and keeps its name: the previous binary still inserts into
it during a deploy, and a rename would break an image rollback.

| Column | Rule |
|---|---|
| `status` | `TEXT NOT NULL DEFAULT 'completed'`, CHECK on the four codes |
| `progress` | `INTEGER NULL`, CHECK 0..100000 |
| `rating` | `SMALLINT NULL`, CHECK 1..10 |
| `started_at` | `TIMESTAMPTZ NULL` |
| `completed_at` | `TIMESTAMPTZ NULL DEFAULT NOW()`, set exactly when status is `completed` (CHECK) |
| `updated_at` | `TIMESTAMPTZ NOT NULL DEFAULT NOW()` |

Backfill: `completed_at = updated_at = created_at`. The defaults keep inserts from the previous
binary valid. Indexes: `(user_id, updated_at DESC, reviewable_id DESC)` and
`(user_id, status, updated_at DESC, reviewable_id DESC)`.

`library_events`: `id BIGINT` identity, `user_id`, `reviewable_type`, `reviewable_id`,
`from_status`, `to_status`, `from_progress`, `to_progress`, `from_rating`, `to_rating`, `source`
(`user` / `review` / `backfill`), `occurred_at`. The composite foreign key to `user_completions`
is ON DELETE CASCADE, so removing an entry, a user or a work removes its history. Indexes:
`(user_id, occurred_at)` and `(user_id, reviewable_type, reviewable_id, id DESC)`.
Each existing mark gets one `backfill` event at its original date.

The down migration deletes entries that are not `completed`, then drops the columns and the events
table. It loses tracker data and is for development only. In production, roll back the image and
keep the schema; the old version would then show every entry as completed until it is rolled
forward.

## Rules

**Status**
- `started_at` is set on the first move to `in_progress` and then kept.
- `completed_at` is set on the move to `completed`, kept on a repeat, cleared on leaving it.
- Any status may follow any other.

**Progress**
- The unit follows the type: episodes for `series`, `dorama`, `anime_series`, `cartoon_series`;
  chapters for `manga`, `manhwa`, `manhua`, `comic`, `light_novel`; pages for `book`.
- Films and games have no progress; sending it is a validation error.
- The value is absolute, not a delta, so a retried request is harmless.
- It may exceed the catalog total, which can be outdated. The client then hides the total.
- A positive progress without a status turns an absent or `planned` entry into `in_progress`.
  It does not change `completed` or `dropped`.
- Reaching the total never completes the work; the client offers to do it.
- Completing does not rewrite progress. Completed entries are shown without a counter.

**Rating**
- 1..10, optional, separate from the review rating and never part of the public average.
- If the user has a published review of the work, the client shows the review rating instead and
  links to the review. The quick rating stays stored and returns if the review is unpublished.

**Creation:** a new entry needs a status or a positive progress. A rating alone is an error.

**History**
- One event per request that changed something; an unchanged request writes nothing.
- Entry and event are written in one transaction, with the entry row locked.
- If the entry's latest event has source `user` and is less than 10 minutes old, a new `user`
  change is merged into it: only `to_*` is updated. `occurred_at` stays at the first change, so
  steady tapping cannot stretch one event forever. If nothing differs in the end, the event is
  deleted. This absorbs mis-taps and limits growth from repeated "+1".
- An event that created the entry (`from_status` is null) is never deleted by merging.
- When a merged change ends in the status it started from, the entry gets back the `started_at`
  and `completed_at` it had then, and after a full undo also `updated_at`. Without this, tapping a
  wrong status and correcting it would replace the real completion date. The event stores those
  dates in `from_started_at`, `from_completed_at` and `from_updated_at`.

**Published review:** `review.published` sets `completed` with source `review`. An already
completed entry is unchanged. A redelivered event may complete an entry the user has just moved
elsewhere; this matches the current behaviour and is accepted.

## API

All under `/v1`, all responses `Cache-Control: no-store`.

| Request | Access | Result |
|---|---|---|
| `GET /media-objects/:type/:id/library-entry` | Bearer | `{"entry": {...}}` or `{"entry": null}` |
| `PATCH /media-objects/:type/:id/library-entry` | Bearer | 200 `{"entry": {...}}`; creates if absent |
| `DELETE /media-objects/:type/:id/library-entry` | Bearer | 204, also when absent |
| `GET /profile/library` | Bearer | own library |
| `GET /profiles/:id/library` | `ProfileAccess` | that user's library, 404 when hidden |

PATCH body: any of `status`, `progress`, `rating`. An omitted field is unchanged; `null` clears
`progress` or `rating`; `null` status, an empty body and unknown fields are errors.

Entry:

```json
{
  "status": "in_progress",
  "progress": 7,
  "progressTotal": 12,
  "progressUnit": "episodes",
  "rating": 8,
  "reviewRating": null,
  "reviewId": null,
  "startedAt": "2026-12-22T10:00:00Z",
  "completedAt": null,
  "updatedAt": "2026-12-22T18:30:00Z"
}
```

`progressUnit` is `episodes`, `chapters`, `pages` or `null`. `progressTotal` comes from the catalog
and is `null` when unknown.

Lists accept `status`, `type`, `limit` (1..50, default 20) and `offset` (0..10000), like the
current tab. Response: `{"items": [{"mediaObject": {...}, "entry": {...}}], "total": 1,
"statusCounts": {"planned": 0, "inProgress": 1, "completed": 0, "dropped": 0}}`. `statusCounts`
respects `type` but ignores `status`. Order is `completedAt` descending for `status=completed`,
otherwise `updatedAt` descending, with the work id as tie-breaker.

Errors follow the module: 401, 404 for an unknown work or hidden profile, 422 with
`details.field`.

**Compatibility.** The completion endpoints stay until the new client is released:
- GET and the lists treat only `completed` entries as completed, dated by `completedAt`.
- PUT sets `completed`.
- DELETE removes the entry only if it is `completed`.

Removing them is a separate change.

## Server structure

- `library` keeps its layers. The status, progress and merge rules live in `domain` as pure
  functions; the handler loads, applies and saves inside `transaction.Manager`.
- Totals are read through the `catalog_items` view, which the module already uses.
- Review ratings come from a new batch method in the `reviews` contract (user and work keys to
  rating and review id), one query per page. `library` does not read the `reviews` table.
- The user id always comes from the token, never from the body.

## Client (`review-app`)

```
[ Watching v ]    Episode  7 / 12  [+1]    Rating  * 8
```

- The work page shows the status menu, progress and rating in place of the completion button.
  Without an entry it shows "Add to library". Rating is hidden for `planned`.
- Labels follow the type (read / watch / play), in Russian and English.
- "+1" updates immediately, sends one request at a time with the latest value, and restores the
  server value on failure.
- At the known total the client offers "Mark as completed".
- "Remove" asks for confirmation when there is progress or a rating, because history goes too.
- In search, the round button opens the same status menu.
- The profile tab becomes "Library". Old `?tab=completions` links open it filtered to completed.
- Guests see no tracker controls, as today.

## Security and privacy

- `GET /profiles/:id/library` uses the same `ProfileAccess` check as the other tabs, so all
  statuses, including `planned`, are visible to whoever may open the profile.
- History has no endpoint in this stage. When one appears it is for the owner only.
- Removing an entry really deletes its history.
- Writes stay behind the existing per-IP rate limit.

## Tests

- Domain: every status move and its dates, progress per type, creation rules, event merging.
- Repository (integration): concurrent PATCH requests produce one entry and a consistent history;
  cascades on entry, user and work deletion; filters, order and counts.
- Migration: marks keep dates, an insert in the old form still works, one event per mark.
- HTTP: omitted versus `null` fields, validation, private profile, old completion endpoints.
- Consumer: publish completes an in-progress entry; redelivery on a completed one is a no-op.
- Client: parsing, labels, "+1" ordering and rollback on failure, old links.

## Delivery

1. API with migration and `docs/frontend-library.md`; the current client keeps working.
2. Client.
3. Later, removal of the completion endpoints.

## Left to the builder

Names of internal types, exact index set after checking query plans, visual details within the
existing design system.
