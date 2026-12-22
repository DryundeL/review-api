# Top Achievements Design

## Intent

Review blocks no longer exist, so the three achievements for writing them cannot be earned.
Replace them with a larger set about tops, to encourage people to build tops and rate others'.

"Top" means any list result: tier list, ranked top or collection.

## Goals

- Hide `wordsmith_10`, `wordsmith_50`, `wordsmith_100` for everyone, including users who unlocked them.
  Rows, unlocks and granted points stay.
- Add the 18 achievements below and credit existing public tops and likes, rewards included.

## Non-goals

- Points for each published top or like: only achievement rewards.
- Achievements for templates, views or comments.
- App changes: the list comes from the API. Icons are uploaded to the server separately
  (`/storage/achievements/{code}.webp`); the app shows the first letter until then.

## Catalog

| Code | Title | Description | Metric | Target | Points | Sort |
|---|---|---|---|---|---|---|
| `top_1` | First top | Publish your first top | `tops_published` | 1 | 5 | 320 |
| `top_3` | Warming up | Publish 3 tops | `tops_published` | 3 | 10 | 330 |
| `top_5` | Curator | Publish 5 tops | `tops_published` | 5 | 15 | 340 |
| `top_10` | List lover | Publish 10 tops | `tops_published` | 10 | 20 | 350 |
| `top_20` | Top master | Publish 20 tops | `tops_published` | 20 | 25 | 360 |
| `top_50` | Top legend | Publish 50 tops | `tops_published` | 50 | 50 | 370 |
| `top_100` | Hall of fame | Publish 100 tops | `tops_published` | 100 | 75 | 380 |
| `top_format_tiers` | Tier maker | Publish a tier list | `tops_format_tiers` | 1 | 5 | 390 |
| `top_format_ranked` | Ranker | Publish a ranked top | `tops_format_ranked` | 1 | 5 | 400 |
| `top_format_collection` | Collector | Publish a collection | `tops_format_collection` | 1 | 5 | 410 |
| `top_liked_10` | Tastemaker | Receive 10 likes on your tops | `top_likes_received` | 10 | 5 | 420 |
| `top_liked_25` | Good taste | Receive 25 likes on your tops | `top_likes_received` | 25 | 10 | 430 |
| `top_liked_50` | Trendsetter | Receive 50 likes on your tops | `top_likes_received` | 50 | 15 | 440 |
| `top_liked_100` | Top star | Receive 100 likes on your tops | `top_likes_received` | 100 | 25 | 450 |
| `top_liked_250` | Living legend | Receive 250 likes on your tops | `top_likes_received` | 250 | 50 | 460 |
| `top_fan_10` | Top fan | Like 10 tops | `top_likes_given` | 10 | 5 | 470 |
| `top_fan_50` | Connoisseur | Like 50 tops | `top_likes_given` | 50 | 15 | 480 |
| `top_fan_100` | Top judge | Like 100 tops | `top_likes_given` | 100 | 25 | 490 |

## Rules

- A top counts once, when it first becomes both published and public: on publish, or when an
  unlisted top is switched to public. Republishing changes nothing.
- A like counts once per user and top, for both sides. Own likes and dislikes do not count.
- Likes on unlisted tops do not count. A like given before the top went public counts only if repeated.
- A top hidden by a moderator (itself or its template) does not count when it is switched to public.
  After it is unhidden, it counts once the author publishes it again.
- Metrics never go down, as for reviews: unpublishing, deleting or removing a like takes nothing back.

## Approaches

1. **Events through the outbox (picked).** `lists` emits events in the write transaction and
   `gamification` consumes them, as it does for reviews. Reliable and keeps module boundaries.
2. Direct call from `lists` to `gamification`: less code, but couples the modules.
3. Counting tops when achievements are read: no events, but no moment to grant points.

## Backfill

The migration writes metric events, metrics, unlocks and points with SQL, using the same source
keys as the consumer, so later events cannot count anything twice. Outbox messages are not used
for this: a worker of the previous release would mark them sent without a subscriber.
Only tops that are published, public, not deleted and not hidden (nor their template) are credited.
Likes given while a top was unlisted are credited too: past visibility is not stored.
Activity between the migration and the start of the new release is not credited until repeated.
