# review-hub ultimate, stage 3 Design: bigger battles and tier lists, battle end, common rating

Status: approved by the owner on 2026-12-30. Plan: `docs/superpowers/plans/2026-12-30-ultimate-battles-tier-lists.md`.

## Intent

Stage 3 of the subscription (see `2026-12-29-review-hub-ultimate-design.md`). Battles and tier lists of a
subscriber should bring more people together: more to choose from, a moment when the battle is decided, and one
rating made of everybody's tops. The purpose is our assumption; the owner did not object to it.

## Goals

- A battle of a subscriber has up to 8 options and may end after 1, 3 or 7 days.
- After the end nobody can vote, and everybody sees the votes and the winner.
- A template of a subscriber has up to 100 items and 20 tiers.
- A template of a subscriber shows the common rating of all public tops made from it.
- Only the author needs the subscription. Anyone can vote, and anyone can make a top from a big template.

## Non-goals and anti-goals

- No tournament: the owner excluded it.
- No list of voters: a vote stays private.
- No picture of a top for Telegram: covers are on foreign sites, this is separate work.
- No notification about the end of a battle, no early closing, no change of the end after publication.
- Nothing that is free today becomes paid: 2-4 options, 50 items, 10 tiers, battles without an end.
- The end of a subscription never deletes, hides or shortens a battle, a template or a top.

## Approaches

The owner chose 2.

1. **Size only.** 8 options, 100 items, 20 tiers. The least work, but a big battle still never has a result.
2. **Size and results.** The same plus the end of a battle and the common rating. Gives people a reason to come back.
3. **Tournament.** Rounds where winners meet. The most work: rounds, timers and a separate page.

**How the common rating is made:**

1. **Counted on request from the newest 1,000 tops (proposed).** Always correct after a top is changed, hidden or
   deleted; no new tables. At most 100,000 rows are read for one template.
2. Stored sums changed with each top. Fast at any size, but every change, removal and moderation action must keep them right.

## Decisions

Everything in this table is a call of the author of this document, open to correction.

| Question | Decision |
|---|---|
| Can a vote be changed | Yes, as today, until the end |
| Votes before the end | As today: the votes per option are seen by the author and by those who voted, others see the total |
| Equal votes | Every leader is marked and the card says "Draw" |
| No votes | "Finished, nobody voted", no winner |
| Subscription ends during a battle | The battle goes on and ends on time |
| Subscription ends, template above the free size | It can be edited, but items or tiers above the free size cannot be added |
| Copying a template above the free size | Needs the subscription: a copy is a new template |
| Subscription ends, common rating | Not shown, like frames; returns after a payment. The tops stay |
| Whose tops count | One per person, the one published last. Drafts, link-only and hidden ones do not count |
| When the rating appears | After tops of 3 people. Before that: "The rating appears after 3 tops. Now: 1" |
| An item placed by fewer than 3 people | Shown under the rating as "Few votes" |
| Collections (no places, no tiers) | No common rating: there is nothing to average |

## What people see

**Battle editor.** After the fourth option a subscriber keeps adding, up to 8. Below is "When does it end": never
(default), 1, 3 or 7 days. Without a subscription both places say what Ultimate gives and link to its page in a new
tab, because the form is not saved. The confirmation names the chosen end.

**Battle card.** 2-4 options look as today. 5-8 options are rows: a small picture, the title, the percent and a bar;
eight pictures in two columns would not fit on a phone screen. The bottom line says "2 days left"; in the last
hour, "less than an hour left".

**Finished battle.** The label "Finished", the winner in a gold frame with a star, percents for everybody, guests
included. Options cannot be pressed.

**Template editor.** Counters show the limit of this person: `62/100` or `50/50`. At the free limit a line explains
that Ultimate gives 100 items and 20 tiers.

**Template page.** Two tabs: "Make your own" (as today, opens first) and "Common rating · 34". The rating uses the
board people know: tiers with items, or a numbered list. Unsaved work in the first tab survives switching.
A top made from such a template links to its common rating.

**Ultimate page.** A section on battles and tier lists. The bot's terms in both languages and the invoice text name them too.

## Server

### Battles

- Migration: `battles.ends_at TIMESTAMPTZ NULL`, later than `created_at`; option positions 0-7 instead of 0-3.
- `POST /v1/battles` accepts an optional `durationDays`: 1, 3 or 7, anything else is 422. The server counts the end from its
  own clock; a date from the client is never accepted.
- More than 4 options or a `durationDays` needs the subscription, asked before the transaction and only then. Refusal: 422
  with the field `options` or `durationDays` and the reason `ultimate_required`. More than 8 is `too_many` for everyone.
- A vote after the end is 409 `BATTLE_ENDED`. The end is compared with the database clock after the battle row is locked, so
  a vote that waited for the lock cannot slip in.
- Responses, the feed included, get `endsAt` and `ended`. Votes per option are given to everyone once `ended`. This rule
  stands in two queries (battles and feed); both change together and both are tested.
- The body limit grows from 16K to 32K.

### Tier lists

- Migration: item positions 0-99 in templates and versions, 1-100 in tops; tier positions 0-19 in templates and versions.
- The hard limits become 100 and 20 for everyone; above 50 and 10 the save needs the subscription **or** a size not larger than
  the stored one. The size is compared inside the transaction, after the template row is locked.
  Refusal: 422, field `items` or `tiers`, reason `ultimate_required`.
- Making, saving and copying a top never asks for the subscription.
- The body limit grows from 128K to 256K. The image module already attaches 100 images at once.

### Common rating

`GET /v1/list-templates/:id/rating`, open to whoever can open the template. 404 for a collection or when the author has no
active subscription. The template and the top responses get `hasRating`, so the client does not ask in vain.

```json
{ "topsCount": 34, "minTops": 3, "entries": [{ "itemId": "…", "tierId": "…", "position": 1 }] }
```

`entries` has the shape of a top's own entries, so the existing board draws it. It is empty below `minTops`. Items of the
template that are missing from it are the "Few votes" group.

How it is counted:

- `topsCount` is the number of people, at most 1,000 newest. If there are more, the page says "1000+".
- A top belongs to the version of the template it was made from. Item ids stay the same between versions, so items are
  matched by id; items no longer in the template are skipped. The server refuses to change the catalog work of a saved item,
  so an id always means the same work.
- Each place becomes a number from 0 (best) to 1 (worst) within its own version: the index of the tier divided by the last
  tier index, or the place minus one divided by the number of items minus one. A single tier or item gives 0.
- **Tiers:** the average over the people who placed the item; one who left it out has no opinion. The nearest current tier
  gets the item, and exactly half goes to the lower tier.
- **Numbered lists:** an item left out counts as the middle of the places left. Otherwise a title that one short top put
  first would beat a title everybody ranks second.
- Equal averages: more placements first, then the order of the template.

## Frontend

- The parsers of a battle (own pages and the feed) take `endsAt` and `ended`; the card decides by `ended`, never by the
  clock of the device. After 409 `BATTLE_ENDED` the card loads the battle again and shows the result.
- `LIMITS` of both editors depend on the subscription; a template above the free size keeps its own size as the limit.
- The rating is loaded only when its tab opens. The tab is in the address (`?tab=rating`), so it can be shared.
- Tabs follow the ones on the page of tops: arrows, `aria-selected`, focus.

## Release

The order was changed while planning: the app released today refuses a battle with more than 4 options, and one such
battle in the feed or in the section would replace the whole page with a loading error.

1. Frontend that can read: battle cards, results, the common rating. Nothing visible changes yet.
2. Backend with the migration. The limits only widen, so the code running during the release keeps working.
3. Frontend that can create: both editors and the Ultimate page. Then the bot's terms and the invoice text.
4. Check with a real subscriber: a battle with 8 options and an end, a template with more than 50 items, the rating.

A tab opened before step 1 and never reloaded shows that error once a bigger battle appears; a reload fixes it. After a
rollback of the backend, finished battles take votes again and a template above 50 items cannot be saved; nothing is lost.

## Risks

- **Fake votes.** Several accounts of one person can move a battle or a rating, as today. A visible winner makes it more tempting.
- **Nobody is told about the end.** People learn the result only when they come back. A notification is the first thing to add if battles with an end are liked.
- **A big board on a weak phone.** 100 covers are dragged on one page. Checked by hand before the release.

## Checks

- Battles: 5 and 8 options with and without the subscription, 9 for everyone; each duration and a wrong one; a vote right
  before and after the end, and one that waits for the lock across it; votes seen by a guest before and after, in the
  battle and in the feed; a draw; no votes.
- Tier lists: 51 and 100 items, 11 and 20 tiers with and without the subscription, 101 and 21 for everyone; a big template
  after the end: reorder, replace and remove pass, adding is refused; copying; a top of 100 items made without a subscription.
- Rating: 2 and 3 people; two tops of one person; draft, link-only, hidden and deleted tops; different versions; removed
  item and tier; both formats; an item nobody placed; the author's subscription ended; 1,000 tops of 100 items within 300 ms.
- Frontend: cards of 2, 4, 5 and 8 options, running and finished; both editors for both kinds of people; the tabs from the keyboard;
  unsaved work after switching tabs; both themes; phone and desktop.
- All existing tests, linters and builds of both repositories.
