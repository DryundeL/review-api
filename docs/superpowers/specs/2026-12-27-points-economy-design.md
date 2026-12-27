# Points Economy Rework Design

Status: approved 2026-12-27 (prices ×3).

## Intent

Points pile up too fast, so shop items are not worth anything. Earn less, sell for more, reward
battles with achievements, and give people who unlocked everything a look that cannot be bought.

## Points

| Activity | Before | After |
|---|---|---|
| Published review | 10 | 5, at most 3 reviews per 24 hours |
| Like received | 2 | 1 |
| New follower | 5 | 2 |
| Like given | 1 | 0, so nobody likes for points |

- The limit is a rolling 24 hours, counted when the grant is made. It bounds points only:
  achievement progress counts every review.
- Zero for an activity turns off its points, never its achievements.
- Balances, purchases and rewards of existing achievements stay as they are.

## Prices

Every shop item, inactive ones included, costs three times more. Prices live only in the database,
so the migration multiplies them instead of setting numbers.

## Battle achievements

Battles and votes give no points themselves.

| Code | Title | Description | Metric | Target | Points | Sort |
|---|---|---|---|---|---|---|
| `battle_1` | First battle | Create your first battle | `battles_published` | 1 | 5 | 500 |
| `battle_5` | Instigator | Create 5 battles | `battles_published` | 5 | 10 | 510 |
| `battle_10` | Arena host | Create 10 battles | `battles_published` | 10 | 15 | 520 |
| `battle_25` | Warlord | Create 25 battles | `battles_published` | 25 | 25 | 530 |
| `battle_voter_10` | Voter | Vote in 10 battles of others | `battle_votes_given` | 10 | 5 | 540 |
| `battle_voter_50` | Referee | Vote in 50 battles of others | `battle_votes_given` | 50 | 15 | 550 |
| `battle_voter_100` | Supreme judge | Vote in 100 battles of others | `battle_votes_given` | 100 | 25 | 560 |
| `battle_crowd_10` | Conversation starter | Collect 10 votes in your battles | `battle_votes_received` | 10 | 5 | 570 |
| `battle_crowd_50` | Crowd puller | Collect 50 votes in your battles | `battle_votes_received` | 50 | 15 | 580 |
| `battle_crowd_100` | Full house | Collect 100 votes in your battles | `battle_votes_received` | 100 | 25 | 590 |
| `battle_crowd_250` | Colosseum | Collect 250 votes in your battles | `battle_votes_received` | 250 | 50 | 600 |

- A vote counts once per user and battle, for both sides. Changing it counts nothing; own votes never count.
- Metrics never go down: deleting a battle takes nothing back.
- Past battles that are neither deleted nor hidden, and votes in them, are credited with rewards.

## Completion set

- A frame, a background and a backdrop: `complete_frame`, `complete_background`, `complete_backdrop`.
- Granted once the user has every active achievement; hidden ones do not count. Kept forever, also
  when achievements are added later.
- Shown in the shop as "For all achievements", with no price and no way to buy.

## Approaches

1. **Reward items are shop items with `reward_only` (picked).** Owning, equipping and showing them
   works as for bought items; only buying is refused.
2. A separate table of rewards: the same ownership and equip rules twice.
3. Deciding ownership on read: a new achievement would take the set away from its owners.

For the review limit: counting recent grants in the same transaction (picked) against a Redis
counter, which would drift from the grants when a delivery is repeated.

## Left out

Taking points or items back, points for tops and battles, and a limit on likes received or followers.
