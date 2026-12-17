# User completions ("read / watched / played") — design

Status: approved 2026-12-17.

## Intent

A user marks a catalog work as completed. The profile gets a separate tab listing those works,
so a profile shows taste beyond the reviews a person bothered to write.

## Goals

- Mark / unmark a work as completed (idempotent).
- Profile tab: completed works of a user, newest first, filter by type, with total count.
- Publishing a review marks the work as completed automatically.
- Existing published reviews are backfilled.

## Non-goals

- "In progress" / "plan to" statuses, progress, dates chosen by the user, ratings on the mark.
- Verb per type ("read" / "watched" / "played"): the client derives it from the type code.

## Anti-goals

- A private profile leaking its completions.
- A catalog delete blocked by completions.
- Unmarking touching the review, or deleting a review removing the mark.

## Approaches

1. **New `library` module with its own table** (chosen). Owns `user_completions`, consumes
   `review.published`. Clean BC boundaries; room for more statuses later.
2. Store the flag inside `reviews` (e.g. an empty "completion-only" review). Rejected: mixes two
   concepts, breaks "one review per work" semantics and review counters.
3. Put it in `catalog`. Rejected: catalog owns works, not per-user state.

## Design

- Table `user_completions(user_id, reviewable_type, reviewable_id, created_at)`,
  PK `(user_id, reviewable_type, reviewable_id)`, index `(user_id, created_at DESC)`.
  `user_id` FK to `users` ON DELETE CASCADE. Work reference checked by the existing
  `catalog_reviewable_check` trigger; deleting a work deletes its completions (new AFTER DELETE
  trigger per catalog table).
- Backfill from published reviews (`published_at`, falling back to `created_at`).
- API:
  - `PUT /media-objects/:type/:id/completion` → 200 `{completed: true, completedAt}`.
  - `DELETE /media-objects/:type/:id/completion` → 204.
  - `GET /media-objects/:type/:id/completion` (auth) → `{completed, completedAt}`.
  - `GET /profiles/:id/completions?type=&limit=&offset=` behind `ProfileAccess`.
  - `GET /profile/completions` for the caller.
  - List response: `{items: [{mediaObject: {id, type, title, originalTitle, posterUrl}, completedAt}], total}`.
- Consumer of `review.published`: same idempotent upsert as PUT (keeps the first `created_at`).
  The event fires only on draft→published, so editing a public review does not re-mark;
  unpublishing and republishing after a manual unmark does re-mark (accepted).
- Pagination limit/offset like other profile tabs (limit ≤ 50, offset ≤ 10 000).

## Constraints

- Migration numbered `00045` to stay after `feat/review-counters` (00041–00044).
