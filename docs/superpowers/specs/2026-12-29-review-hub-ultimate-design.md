# review-hub ultimate, stage 1 Design

Status: approved by the owner on 2026-12-29.

## Intent

A paid subscription, **review-hub ultimate**, about $1 a month. It pays for the project and gives
active authors a way to stand out. Stage 1 takes the money and ships everything that needs no new
content features, so that people pay for something real from the first day.

The whole subscription is four stages, each with its own design and release:

1. **This document:** payment, Ultimate cosmetics, nameplate, badge, longer reviews.
2. Custom avatar, photos in reviews.
3. Bigger battles and tier lists.
4. Adding titles by a link to a source.

## Goals

- Buy with Telegram Stars from the Mini App and the website, renewed automatically every month.
- Buy with a card or SBP on the website through YooKassa, for people who use the site through email and have no Stars.
- A payment gives access once, however many times Telegram delivers it.
- Every advantage is checked on the server. The frontend only shows or hides.
- Other people see the nameplate and the badge wherever they see the nickname.

## Non-goals and anti-goals

- No crypto (see Approaches), no trial, yearly plan, promo codes or gifts.
- No card data in our system: a card is entered only on the provider's page.
- No cancel button of ours: Telegram has one, and a card payment does not renew itself. No page for refunds: an admin request is enough.
- Nothing that is free today becomes paid.
- The end of a subscription never deletes, hides or shortens anything a person published.
- The Ultimate page lists only what already works, never stages 2-4.

## Constraints

- Telegram requires Stars for digital goods sold in a bot or Mini App. Cards are therefore offered
  only on the website and never shown inside the Mini App.
- A Stars subscription has one possible period: 30 days (`subscription_period` = 2592000).
- `pre_checkout_query` must be answered within 10 seconds. Access is given only after
  `successful_payment`.
- The bot must answer `/paysupport` and show its terms.
- Two repositories: `review-api` (Go) and `review-app` (React). Bounded contexts talk through
  `contract`; read queries may join tables of other contexts, as feed and search do today.

## Approaches

**Payment** (the owner asked for Stars, YooKassa and crypto; 1 and 2 are in):

1. **Telegram Stars.** Telegram renews, cancels and handles cards. About $0.65 of $1 is left.
2. **YooKassa on the website.** Cards and SBP. The owner is registered as self-employed, which YooKassa
   accepts. 3.5% plus VAT on the fee for cards; SBP is priced individually.
3. **Crypto: left out.** Since 1 September 2026 the law 282-FZ forbids accepting digital currency for
   goods and services in Russia, with exceptions such as foreign trade, and restricts advertising it.
   Read in legal commentaries, not in the text of the law. Telegram forbids it in Mini Apps as well.
4. Paddle: foreign cards, but 5% + 50¢ leaves about $0.45 of $1.

**How a card pays for a month:**

1. **One payment for 30 days, repeated by hand (proposed).** Nothing is stored for later charges, there
   is nothing to cancel, and any provider can do it.
2. Automatic charges: more convenient, but YooKassa switches them on by request, and they need consent
   to later charges, a cancel button and handling of declined cards. Can be added later without
   changing the data.

**Where the state of a subscription lives:**

1. **Only payments are stored; "active" is computed (picked).** One table, nothing to keep in step.
   A repeated delivery is a conflict on the primary key, a refund is one column.
2. A `subscriptions` row with a status next to payments: two records of one fact that can disagree.
3. A flag on `users` cleared by a worker: access would end when the job runs, not when it should.

**How Ultimate cosmetics work:**

1. **Shop items with `ultimate_only`, hidden on read (picked).** The shop, equipping, images and the
   admin list work as they are. The choice stays stored, so it returns after a renewal.
2. Granting items as purchases and taking them back at the end: a job, and the choice is lost.
3. Separate tables for nameplates and badges: the same equip rules a second time.

## Payment

### Data

New module `billing`, migration `00055`. One table for both ways to pay:

| `ultimate_payments` | |
|---|---|
| `provider` TEXT | `stars` or `yookassa` |
| `payment_id` TEXT | `telegram_payment_charge_id` or the provider's id; primary key with `provider` |
| `subscription_id` UUID NULL | Stars: from the invoice payload, the same for all renewals |
| `user_id` UUID | references `users`, no cascade: financial records outlive a mistake |
| `telegram_id` BIGINT NULL | Stars: the payer, needed for a refund |
| `amount` INT, `currency` TEXT | what was paid: Stars (`XTR`) or kopecks (`RUB`) |
| `paid_at`, `expires_at` TIMESTAMPTZ | for Stars `expires_at` is `subscription_expiration_date` |
| `refunded_at` TIMESTAMPTZ NULL | |

View `ultimate_users(user_id)` is the only definition of "active": a payment that is not refunded,
with `expires_at > now() - interval '1 day'`. The extra day covers the time between the end of a
period and the renewal message. An index on `(user_id, expires_at) WHERE refunded_at IS NULL`.

### Buying with Stars

1. `POST /v1/billing/ultimate/invoice` calls `createInvoiceLink` and returns `{ "url": ... }`.
   Title `review-hub ultimate`, currency `XTR`, 50 Stars, 30 days, payload `ultimate:<new uuid>`.
   At most 10 links an hour per user. While `expires_at` is in the future the answer is 409.
2. The Mini App opens the link with `openInvoice`. The website shows it as a link to Telegram: a
   window opened after a request is blocked by browsers.
3. The bot gets `pre_checkout_query`. It makes sure the payer has a profile (as `/start` does) and
   approves when the currency is `XTR` and the payload is ours. It refuses when the payer has more
   than 3 paid days left, or when another person already paid with this subscription id. Telegram does
   not say whether renewals ask too; they come at the end of a period, so neither rule stops them.
4. The bot gets `successful_payment` and stores the row; a known payment id changes nothing. After
   the first payment of a subscription it writes "Ultimate is active until ..." to the payer.
5. The page asks for the status every 2 seconds for up to a minute after `paid`, and on focus.

Rules:

- **The payer gets the subscription**, not the person who created the link. A forwarded link cannot
  give one person's money to another by surprise, and the payload carries no user data.
- The amount is stored and not compared: we set it when creating the link, and renewals keep the old
  price after a price change.
- In the extra day after `expires_at` buying is allowed again, for those who cancelled. The page says
  that the renewal may still be on its way.
- If `subscription_expiration_date` is missing, the period is 30 days from the message, with an error
  in the log.
- A database error keeps the update in the queue, as today, so a payment is not lost. A rejected
  answer to an expired pre-checkout is logged and skipped, otherwise it would block the bot.
- Logs contain the payment id and the user id, never names.
- Once a day the worker reads recent `getStarTransactions` and the recent YooKassa payments, and stores
  those that are missing. This covers a renewal Telegram did not announce, and a bot or API that was
  down for more than a day: both services stop repeating a message after 24 hours.

### Buying with a card

1. The website shows "Pay by card or SBP" next to Stars. The Mini App does not.
2. `POST /v1/billing/ultimate/checkout` creates a YooKassa payment: 99 RUB (a constant, like the price
   in Stars), `capture: true`, redirect confirmation, our user id in `metadata`, a new UUID as
   `Idempotence-Key`. It returns the address of the YooKassa page. The same limit of 10 an hour. The
   person returns to `/ultimate`, which asks for the status as after Stars.
3. YooKassa calls `POST /v1/billing/webhooks/yookassa`. Its notifications are **not signed**, so the
   body only supplies an id. We read that payment from the YooKassa API with our keys and trust only
   the answer: status `succeeded`, currency `RUB`, a known user in `metadata`. Then the row is stored.
4. Access lasts 30 days from the payment, or from the end of the current period if that is later.

- A card payment is possible when there is no unexpired Stars subscription and at most 3 paid days are
  left, so nobody pays twice.
- Returning to the page proves nothing: only the answer of the YooKassa API gives access.
- The webhook answers 200 only after the row is stored or the event is not ours; otherwise YooKassa
  repeats it. It checks the form of the id before using it in a request, and is rate limited.
- Keys are `YOOKASSA_SHOP_ID` and `YOOKASSA_SECRET_KEY`. Without them the button is hidden and the
  endpoints answer 404, so Stars can be released first.
- **Receipts are the owner's work.** YooKassa does not register income of a self-employed person: every
  payment has to be entered in "Мой налог" and the receipt given to the buyer.

### Status

`GET /v1/billing/ultimate` returns `{ "active": bool, "paidUntil": string|null, "priceStars": 50,
"cardPrice": { "amount": int, "currency": string }|null, "provider": "stars"|"yookassa"|null, "supportUrl": "https://t.me/<SUPPORT_USERNAME>" }`.
All billing endpoints except the webhook need a signed-in user.

### Cancelling and refunds

- Cancelling Stars is in Telegram: Settings → My Stars → the subscription. Access stays until the end of
  the paid period. The page explains this. It shows "paid until", not whether renewal is on.
- `POST /v1/admin/billing/refunds` with `{ "provider": ..., "paymentId": ... }` and the admin token. For
  YooKassa it creates a full refund (its fee is not returned) and sets `refunded_at`. For Stars it stops the renewal
  (`editUserStarSubscription` with the **first** charge id of that user and `subscription_id`), refunds
  (`refundStarPayment`), then sets `refunded_at`. Repeating it is safe: "already refunded" counts as
  success. The answer says whether the renewal was stopped, because a refund alone may not stop it.
- A `refunded_payment` message from Telegram and `refund.succeeded` from YooKassa set `refunded_at` too,
  for refunds made outside this endpoint. The second is checked through the API like a payment.

### Bot commands

- `/paysupport`: how to ask for help, with the contact from the new required variable
  `SUPPORT_USERNAME` (a Telegram username), and a request to send the payment receipt.
- `/terms`: what is included, 50 Stars every 30 days until cancelled, where to cancel, what stays
  after the end, refund on request within 7 days of a payment, the contact. The card price is named
  only in the terms on the website: inside Telegram digital goods are sold for Stars.
- Both in Russian and English, chosen as for other commands.

## What subscribers get

### Cosmetics

- `shop_items` gets `ultimate_only`. Such an item has price 0, cannot be bought with points, and
  cannot be `reward_only` as well. Like reward items, they are added by a migration, not by the admin
  endpoint.
- Two new kinds: `nameplate` (a strip behind the nickname) and `badge` (an icon after it).
  `gamification_profiles` gets `equipped_nameplate` and `equipped_badge`.
- Equipping an `ultimate_only` item needs an active subscription instead of a purchase. Taking it off
  is always allowed.
- View `author_cosmetics(user_id, background, avatar_frame, backdrop, nameplate, badge)` returns the
  equipped codes, and NULL for an `ultimate_only` item whose owner is not in `ultimate_users`.
  **Every read** of equipped items goes through it, the owner's own shop page included. This is the
  one place where the end of a subscription hides things.
- The completion set for achievements does not change.

First set, 26 images, drawn as part of this work:

| Kind | Items | Size |
|---|---|---|
| Background | 3 | 1600×600 |
| Backdrop | 3 | 750×1600 |
| Avatar frame | 3 | as existing frames, transparent |
| Nameplate | 3 | 640×96, transparent edges allowed |
| Badge | 14, one per catalog type, `badge_<type>` | 128×128, transparent |

They continue what the app already has:

- Backgrounds, backdrops, frames and nameplates: the dark heraldic look of the completion set (metal
  with an outline, gems, soft rays), in three families so that a frame, background, backdrop and
  nameplate match: **emerald and silver**, **sapphire and gold**, **amethyst and rose gold**. No crown
  and laurel: they mean "all achievements".
- Badges: the flat look of the achievement icons (thick dark green outline, sage, cream and terracotta),
  one clear shape per type, readable at 16 px in both themes.
- The owner sees all of them on real pages in both themes and approves them before the release.

Files are WebP in `storage/gamification/`, outside git, uploaded to the server before the migration.

### Where they are shown

The author objects of these responses get optional `nameplate` and `badge` image URLs, and
`avatarFrame` where it is missing today:

| Place | Today | After |
|---|---|---|
| Feed, reviews, review search | frame, backdrop | + nameplate, badge |
| Comments under reviews and tops, tops and templates, battles | photo only | + frame, nameplate, badge |
| Followers, following, requests, user search, popular authors | photo only | + frame, nameplate, badge |
| Profile | background, frame, backdrop | + badge; no nameplate over the background |
| Notifications | photo only | no change |

The frontend gets one component for the nickname with its nameplate and badge, used in all these rows.
The text keeps enough contrast in both themes. Both images are decoration and hidden from screen
readers, as frames are now.

### Longer reviews

- 50,000 characters instead of 20,000, counted as now. The request size limit grows from 256K to
  640K, which fits under the 1 MB limit of nginx.
- The limit is chosen by the server when a draft is created or saved. Reviews ask `billing` through a
  small interface, like other module dependencies.
- After the subscription ends a published long review stays as it is. Saving an edit needs 20,000 or
  less. A long draft saved earlier can still be published.
- The editor checks the length on save by the limit from the status, and before publishing an unchanged
  draft does not check it. Its own 256K request limit grows to 640K too.
- The editor shows the limit from the status. Until the status is known it allows 50,000 and leaves
  the decision to the server, so a subscriber never sees a false error.

## Pages

New page `/ultimate`, for signed-in users, linked from the desktop account menu, the own profile next
to the shop link, settings and locked items:

```
review-hub ultimate
50 ⭐ every 30 days

✓ Ultimate frames, backgrounds and backdrops
✓ A nameplate behind your nickname
✓ A badge: one of 14
✓ Reviews up to 50,000 characters

▸ Terms (opens here, same as /terms; the website adds the card)
☐ I have read and accept the terms
[ Subscribe for 50 ⭐ ]        → active: "Paid until 28 January" and how to cancel
[ 99 ₽ for 30 days: card or SBP ]    website only
Support
```

The buttons work only after the box is checked: Telegram asks for consent to the terms before a purchase.

In the shop, nameplates and badges become two more sections. Ultimate items show "Ultimate" instead
of a price; without a subscription their button leads to `/ultimate`.

## Tests

- Payment stored once when delivered twice; a renewal extends access; a refund ends it.
- Pre-checkout: foreign payload, wrong currency, more than 3 paid days left, a link used by someone
  else; approved in the last 3 days.
- YooKassa: a forged or repeated webhook, an unpaid payment, a malformed id, early renewal adds 30 days to
  the end, refused during a Stars subscription.
- Daily check stores a missing payment once.
- Access at the borders: before the end, within the extra day, after it.
- An expired subscription hides Ultimate items in every listed response and keeps ordinary ones; the
  choice returns after a new payment.
- Ultimate items can be neither bought with points nor equipped without a subscription.
- Review of 20,001 and 50,000 characters with and without a subscription; publishing an old long draft.
- Frontend: parsing of new fields, limit by status.

## Release

1. Frontend first: today's version rejects the whole shop when it meets an unknown kind.
2. Images to the server, `SUPPORT_USERNAME` to the environment, then migration, API, worker and bot.
3. The owner buys with Stars, checks access, refunds it through the admin endpoint, then buys again and
   keeps it. Sales are open to everyone from the start; the owner's renewal comes first.
4. YooKassa is switched on by adding its keys, after a payment and a refund in its test shop.

**Not confirmed by Telegram's documentation:** that every renewal sends `successful_payment` with the
same payload (the fields `is_recurring` and `is_first_recurring` imply it), and that a refund does not
stop the renewal. The daily check covers the first; the admin endpoint stops the renewal itself.

## Left to the builder

File layout inside `billing`, SQL details of the views, names of components, exact wording of texts,
styling of the nameplate, sort order of new items, and error codes in the style of existing ones.

## Left out

Automatic card charges, a list of payments for the user or admin, showing whether renewal is on, and reminders before the end.
