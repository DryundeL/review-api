# Notifications Rework Design

Status: approved 2026-12-27.

## Intent

Notifications should make people come back, not mute the bot. Fewer cards and pushes, texts that say
who did what, and news about battles and tops, which had none.

## What was wrong

- A repeated like or follow notified again every time, so anyone could spam anyone.
- Thirty likes made thirty cards and thirty pushes.
- The owner got "new follower" right after approving the request; the requester got nothing.
- Texts repeated themselves: "Лайк / Новый лайк на ваш обзор: @ann · «X»".
- A push had nothing to tap.

## Quantity

| Type | Card | Repeats |
|---|---|---|
| `like`, `list_like` | one per review or top while unread | one person counts once per object, forever |
| `follow` | one while unread | one person counts once, forever |
| `battle_vote` | one per battle while unread | first vote only |
| `follow_request` | one per person while unread | a new request moves the unread card up |
| `comment`, `comment_reply`, `follow_approved` | one per event | none |

- The bot writes only when a card appears. An unread card is updated silently and moves to the top.
- Reading a card closes it: the next event opens a new one.
- `list_like`, `battle_vote` and `follow_approved` are new, on by default, with their own switches.
- Approving a request notifies the requester and no longer the owner.
- Votes in battles are anonymous everywhere, so their card has no names, only the total.

## Texts

Built on read from stored facts (type, person, count, title), so both languages and later edits of
wording apply to old cards too. Present tense in Russian, which needs no gender.

| Type | Russian | English |
|---|---|---|
| `like` | @ann ставит лайк обзору «X» / @ann и ещё 4 ставят лайк обзору «X» | @ann (and 4 others) liked your review “X” |
| `list_like` | … лайк топу «X» | … liked your top “X” |
| `battle_vote` | В битве «X» первый голос / В битве «X» уже 12 голосов | First vote / 12 votes in your battle “X” |
| `comment` | @ann комментирует обзор «X» | @ann commented on your review “X” |
| `comment_reply` | @ann отвечает на ваш комментарий | @ann replied to your comment |
| `follow` | @ann подписывается на вас / @ann и ещё 4 подписываются на вас | @ann (and 4 others) followed you |
| `follow_request` | @ann хочет подписаться на вас | @ann wants to follow you |
| `follow_approved` | @ann принимает вашу заявку | @ann accepted your follow request |

In the app a comment also shows its first 140 characters with `||spoilers||` hidden. The bot does not
send comment text, as before. A push is the sentence and an "Открыть" button to the page.

## API

`GET /v1/notifications` keeps every field; `title` and `body` get the new texts. Added: `count`,
`actors` (up to 3), `subject`, `excerpt`, `resultId`, `battleId`. The current app keeps working.

## Approaches

1. **One row per card, updated while unread (picked).** The list, the unread counter and paging stay
   as they are; a partial unique index keeps one open card.
2. A row per event, grouped on read: paging and the unread counter would have to group as well.
3. Digests on a schedule: needs a scheduler, and the first like would come hours late.

## Left out

Frontend changes (described in `docs/frontend-notifications.md`), comments on tops, achievements,
quiet hours, removing a card when a like is taken back, and merging cards created before this change.
An excerpt keeps the text the comment had when it was written.
