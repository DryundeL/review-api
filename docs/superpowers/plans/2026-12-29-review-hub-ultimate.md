# review-hub ultimate, Stage 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Sell review-hub ultimate for Telegram Stars and by card, and give subscribers exclusive cosmetics, a nameplate, a badge and longer reviews.

**Architecture:** A new `billing` module stores payments in one table; "active" is the view `ultimate_users`. The view `author_cosmetics` hides Ultimate items of people without a subscription, and every read of equipped items goes through it. Telegram and YooKassa are reached through two small ports; the bot and the worker call the module's public methods.

**Tech Stack:** Go, Echo v4, pgx v5, Goose, Redis; React 19, react-query, zod in `review-app`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-29-review-hub-ultimate-design.md`

## Global Constraints

- Stars: 50 `XTR`, `subscription_period` 2592000, title `review-hub ultimate`, payload `ultimate:<uuid>`. Card: 99 RUB for 30 days, stored in kopecks (9900).
- Active: not refunded and `expires_at > now() - interval '1 day'`. Buying again: Stars only when no paid day is left, card with at most 3 paid days and no unexpired Stars payment.
- 10 payment links an hour per user, Stars and card together. If Redis fails, answer 503.
- Review text: 20,000 characters, 50,000 with Ultimate; request 640K.
- Card payment is never shown or mentioned inside Telegram (Mini App, bot).
- Logs carry payment id and user id only. Keys never reach logs, errors or responses.
- `billing` does not import `internal/app/bot`; the bot client implements its port. Other modules get `billing` through interfaces in their `Dependencies`.
- Code, comments and commits in English; UI and bot texts in Russian and English.
- Work on branch `ultimate-stage-1` in both repositories, one commit per task. Nothing is pushed or merged without the owner's word: a push to `main` deploys.
- Do not touch the deleted `docs/frontend-*.md` in the working tree. Stage files by path.
- Integration tests: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race ./<package>`.

**Two corrections to the spec**, found while planning:

The owner approved both on 2026-12-29; the spec is updated.

1. "People who liked a top" has no page or endpoint. The place meant is comments under a top.
2. The spec lets the bot's `/terms` name the 99 RUB price. The bot is inside Telegram, where digital goods are sold for Stars only, so `/terms` and the terms inside the Mini App leave the card out; the website shows both.

## Review Focus

1. A payment already refunded at the provider but missing in our table → the daily check must not give access (Tasks 5, 6).
2. Two card payments confirmed at the same moment → 60 days, none lost (Task 5).
3. Telegram cannot deliver "Ultimate is active" (bot blocked or a timeout) → the payment stays stored, the bot goes on (Task 4).
4. A subscription ends while the editor is open with 30,000 characters → a clear message, the text stays (Task 9).
5. A client sends an Ultimate item's code or id straight to the API without a subscription → refused (Task 2).

## Files

| Path | Responsibility |
|---|---|
| `migrations/00055_ultimate.sql` | table, views, columns, 26 items |
| `internal/modules/billing/contract/` | types and errors for the bot, app and worker |
| `internal/modules/billing/internal/domain/` | period and purchase rules, payload |
| `internal/modules/billing/internal/application/{ports,command,query}/` | use cases |
| `internal/modules/billing/internal/infrastructure/{postgres,yookassa}/` | storage, YooKassa client |
| `internal/modules/billing/internal/delivery/http/` | endpoints |
| `internal/app/bot/{payments.go,client.go,updates.go,bootstrap.go}` | Telegram side |
| `review-app/src/entities/ultimate/` | status, checkout calls |
| `review-app/src/shared/ui/UserName/` | nickname with nameplate and badge |
| `review-app/src/pages/UltimatePage/` | the page |

---

### Task 1: Migration 00055

**Files:** create `migrations/00055_ultimate.sql`, `internal/modules/billing/internal/infrastructure/postgres/migration_integration_test.go` (copy the `testDB` helper of `gamification/.../write/economy_integration_test.go`).

**Interfaces (produces):** `ultimate_payments`, `ultimate_users(user_id)`, `author_cosmetics(user_id, background, avatar_frame, backdrop, nameplate, badge)`, `shop_items.ultimate_only`, `gamification_profiles.equipped_nameplate`, `.equipped_badge`.

- [ ] **Step 1: Failing test** `TestUltimateMigration`:
  - 26 rows with `ultimate_only`, all with price 0; the 14 badge codes equal `badge_` + each of `catalogcontract.Types()`.
  - `ultimate_users` for `expires_at` of now + 1h, now − 23h, now − 25h, and a refunded one of now + 1h: present, present, absent, absent. Two active payments give one row.
  - `author_cosmetics`: a user with an ordinary frame and `ultimate_emerald_backdrop` has both while active; `avatar_frame` only after expiry; both again after a new payment.
  - Inserting an item with `ultimate_only AND reward_only`, or with `ultimate_only` and price 5, fails.
  - Down and up again works with an equipped Ultimate item; ordinary equipped items survive.
- [ ] **Step 2:** Run it. Expected: FAIL, version 55 is missing.
- [ ] **Step 3: Write the migration.** Payments:

```sql
CREATE TABLE ultimate_payments (
    provider TEXT NOT NULL,
    payment_id TEXT NOT NULL,
    subscription_id UUID NULL,
    user_id UUID NOT NULL REFERENCES users (id),
    telegram_id BIGINT NULL,
    amount INT NOT NULL,
    currency TEXT NOT NULL,
    paid_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    refunded_at TIMESTAMPTZ NULL,
    PRIMARY KEY (provider, payment_id),
    CONSTRAINT ultimate_payments_provider_chk CHECK (
        (provider = 'stars' AND currency = 'XTR' AND subscription_id IS NOT NULL AND telegram_id IS NOT NULL)
        OR (provider = 'yookassa' AND currency = 'RUB')
    ),
    CONSTRAINT ultimate_payments_amount_chk CHECK (amount > 0),
    CONSTRAINT ultimate_payments_period_chk CHECK (expires_at > paid_at)
);
CREATE INDEX ultimate_payments_active_idx ON ultimate_payments (user_id, expires_at) WHERE refunded_at IS NULL;
CREATE INDEX ultimate_payments_subscription_idx ON ultimate_payments (subscription_id, paid_at);

CREATE VIEW ultimate_users AS
SELECT DISTINCT user_id FROM ultimate_payments
WHERE refunded_at IS NULL AND expires_at > now() - interval '1 day';

CREATE VIEW author_cosmetics AS
SELECT p.user_id,
    CASE WHEN p.equipped_background = ANY (h.codes) THEN NULL ELSE p.equipped_background END AS background,
    CASE WHEN p.equipped_avatar_frame = ANY (h.codes) THEN NULL ELSE p.equipped_avatar_frame END AS avatar_frame,
    CASE WHEN p.equipped_backdrop = ANY (h.codes) THEN NULL ELSE p.equipped_backdrop END AS backdrop,
    CASE WHEN p.equipped_nameplate = ANY (h.codes) THEN NULL ELSE p.equipped_nameplate END AS nameplate,
    CASE WHEN p.equipped_badge = ANY (h.codes) THEN NULL ELSE p.equipped_badge END AS badge
FROM gamification_profiles p
CROSS JOIN LATERAL (
    SELECT CASE WHEN EXISTS (SELECT 1 FROM ultimate_users u WHERE u.user_id = p.user_id)
        THEN '{}'::text[]
        ELSE ARRAY(SELECT code FROM shop_items WHERE ultimate_only) END AS codes
) h;
```

  Also: extend `shop_items_kind_chk` with `nameplate`, `badge`; replace `shop_items_price_chk` so that `reward_only` and `ultimate_only` both need price 0 and exclude each other; add the two `equipped_*` columns with the same code check as the others. Items, `sort_order` 9000 to 9025 in this order (id `c0000001-0001-4000-8000-` + 12 hex digits from `000000000001`):
  - `ultimate_<family>_<slot>` for family `emerald`, `sapphire`, `amethyst` and slot `frame`, `background`, `backdrop`, `nameplate`; titles `Emerald frame`, `Emerald background` and so on.
  - `badge_<type>`; titles `Manga badge`, `Light novel badge` and so on.

  Down: views, clear equipped Ultimate codes, delete items, columns, old constraints, table. Down loses payments; say so in a comment.
- [ ] **Step 4:** Run the test. Expected: PASS. Run `EXPLAIN` of the view joined to 20 users: index scans on `gamification_profiles` and `ultimate_payments`.
- [ ] **Step 5:** Commit `feat(billing): add ultimate payments, views and shop items`.

### Task 2: Ultimate items in the shop and in every author response

**Files:** modify in `gamification`: `contract/cosmetics.go`, `internal/domain/shop_item.go`, `internal/application/{ports/repository.go,command/equip.go,command/create_shop_item.go,query/cosmetics.go}`, `internal/infrastructure/{read/repository.go,read/shop_cache.go,write/repository.go}`, `internal/delivery/http/handler.go`; `users/internal/delivery/http/handler.go`; and for the author objects:

| Module | Queries (`internal/infrastructure/read/`) | Gets |
|---|---|---|
| feed | `repository.go`, 3 selects | nameplate, badge |
| reviews | `reviews.go`, 3 selects | nameplate, badge |
| reviews | `comments.go` | avatarFrame, nameplate, badge |
| search | `repository.go`: reviews | nameplate, badge |
| search | `repository.go`: `TopAuthors`, `SearchUsers` | avatarFrame, nameplate, badge |
| lists | `lists.go`, `templates.go`, `results.go` (author and template author), `reactions.go` (comments) | avatarFrame, nameplate, badge |
| battles | `repository.go` | avatarFrame, nameplate, badge |
| social | `repository.go`: followers, following, requests | avatarFrame, nameplate, badge |

  with their `ports` types and JSON authors. Tests: `gamification/.../write/ultimate_integration_test.go`, `internal/http/routes/ultimate_cosmetics_integration_test.go`.

**Interfaces (produces):**
- `contract.Cosmetics` gains `Badge`, and the profile answer of `users` gets `badge` (no nameplate there); `domain.KindNameplate = "nameplate"`, `domain.KindBadge = "badge"`
- `ports.ShopItem.UltimateOnly bool`; JSON `ultimateOnly`, omitted when false
- `WalletWriter.Equip(ctx, userID uuid.UUID, slots ports.EquipSlots) (Profile, error)`, `EquipSlots{Background, AvatarFrame, Backdrop, Nameplate, Badge *string}`: five positional pointers would be easy to mix up
- JSON `nameplate`, `badge`, `avatarFrame` in author objects: image URLs through `CosmeticURL`, omitted when empty

- [ ] **Step 1: Failing tests**
  - Without a subscription: `Purchase` of an Ultimate item → `ErrNotFound`, balance unchanged; `Equip` → `ErrNotOwned`; taking off → allowed.
  - With one: equipping each of 5 slots works; a badge code in the nameplate slot → `ErrNotOwned`.
  - After expiry `GetMe`, `GetCosmetics` and the answer of `Equip` for another slot do not contain the Ultimate item, and the stored choice is still there.
  - `NextSort` ignores Ultimate items; the admin endpoint rejects a price for one with 422.
  - `TestUltimateCosmeticsEverywhere`: one author with an ordinary frame, an Ultimate nameplate and badge; table over every response above. Active: all three URLs. Expired: only the frame.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement.** `OwnsCode` accepts a purchase, or `ultimate_only` with the user in `ultimate_users`. `Purchase` refuses `UltimateOnly` like `RewardOnly`. Replace every `gamification_profiles gp` join in reads by `author_cosmetics ac`, keeping `LEFT JOIN` and `COALESCE`. `Equip` updates, then reads the view in the same transaction. `TopAuthors`: join after the grouping, not inside it. Cache key becomes `gamification:shop:active:v5`.
- [ ] **Step 4:** Run both tests and `go test ./internal/modules/...`. Expected: PASS. `grep -rn "equipped_" --include='*.go' internal | grep -v _test` shows only `UPDATE` statements in `gamification/.../write/repository.go`.
- [ ] **Step 5:** Commit `feat(gamification): show ultimate cosmetics of active subscribers`.

### Task 3: Billing module and buying with Stars

**Files:** create the `billing` module; modify `internal/app/{modules.go,bootstrap.go}`, `internal/http/routes/api.go`, `internal/platform/config/{config.go,config_test.go}`, `.env.example`, `deploy/env.example`, `internal/app/bot/client.go`.

**Interfaces (produces):**

```go
// billing/contract
const (ProviderStars = "stars"; ProviderYooKassa = "yookassa"; PriceStars = 50; Period = 30 * 24 * time.Hour)
var ErrInvalid, ErrNotFound, ErrAlreadyActive, ErrForeignInvoice, ErrLinkUsed, ErrAlreadyRefunded, ErrLimited, ErrUnavailable error

type StarsInvoice struct { Title, Description, Payload string; Price int; Period time.Duration }
type StarsPreCheckout struct { TelegramID int64; Currency, Payload string }
type StarsPayment struct {
	ChargeID, Currency, Payload string
	TelegramID int64
	Amount     int
	PaidAt     time.Time
	ExpiresAt  time.Time // zero when Telegram sent no expiration
}
type StarsReceipt struct { First bool; PaidUntil time.Time } // First: the first stored payment of this subscription
type StarTransaction struct { StarsPayment; Refund bool }

// billing.Module
IsUltimate(ctx, userID uuid.UUID) (bool, error)
CheckStarsPayment(ctx, contract.StarsPreCheckout) error
RecordStarsPayment(ctx, contract.StarsPayment) (contract.StarsReceipt, error)
RecordStarsRefund(ctx, chargeID string) error

// billing/internal/application/ports, implemented by *bot.Client
type StarsGateway interface {
	CreateInvoiceLink(ctx, contract.StarsInvoice) (string, error)
	RefundStars(ctx, telegramID int64, chargeID string) error // ErrAlreadyRefunded for CHARGE_ALREADY_REFUNDED
	CancelStarsRenewal(ctx, telegramID int64, chargeID string) error
	StarTransactions(ctx, offset, limit int) ([]contract.StarTransaction, error)
}
type Access struct { Active bool; Provider string; PaidUntil, StarsUntil *time.Time }
type Payments interface {
	Access(ctx, userID uuid.UUID) (Access, error)
	SubscriptionOwner(ctx, subscriptionID uuid.UUID) (uuid.UUID, bool, error)
	LockUser(ctx, userID uuid.UUID) error // FOR NO KEY UPDATE on users; ErrNotFound
	Insert(ctx, domain.Payment) (bool, error) // false: already stored
	Find(ctx, provider, paymentID string) (domain.Payment, error)
	FirstCharge(ctx, userID, subscriptionID uuid.UUID) (string, error)
	MarkRefunded(ctx, provider, paymentID string, at time.Time) error // keeps an earlier refunded_at
}
```

- HTTP: `GET /v1/billing/ultimate` as in the spec, `cardPrice.amount` in kopecks; `POST /v1/billing/ultimate/invoice` → `{ "url" }`. Codes: 409 `ALREADY_ACTIVE`, 429 `RATE_LIMITED`, 503 `UNAVAILABLE`. `Cache-Control: no-store`.
- Config: `SupportUsername` from `SUPPORT_USERNAME`, required, checked by `validBotUsername`.

- [ ] **Step 1: Failing tests**
  - Domain: `ParsePayload` accepts `ultimate:<uuid>` only; `CanBuyStars` at expiry +1 min in the future → no, in the extra day → yes; `CheckStarsPayment` refuses another payload, `RUB`, 3 days + 1 min left, a subscription id paid by someone else; accepts exactly 3 days left, and the owner of the id.
  - Repository and command: the same charge recorded twice → one row, `First` true then an unchanged receipt; a renewal has `First` false and moves `PaidUntil`; a refund ends access; zero `ExpiresAt` → `PaidAt` + 30 days and one error in the log; an unknown payer → `ErrNotFound`.
  - HTTP: 401 without a user; the 11th link in an hour → 429; the gateway fails → 503 without its text.
  - `bot.Client` against a fake transport: `createInvoiceLink` sends `provider_token: ""`, `currency: "XTR"`, one price, `subscription_period: 2592000`. `getStarTransactions`: `source.type = "user"`, `transaction_type = "invoice_payment"` → payment; `receiver.type = "user"` → `Refund`; others are left out.
  - Config: missing or invalid `SUPPORT_USERNAME` → error.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement.** The link must start with `https://t.me/` or `ErrUnavailable`. Limit key `rl:billing:<userID>` through `ratelimit.Allow`. Wire `billing` in `WireModules` before `reviews`, with `bot.NewClient(cfg.App.TelegramBotToken)`. In the pre-checkout the limit is 3 paid days, not the stricter rule of the link: an old link may still be opened.
- [ ] **Step 4:** Run `go test ./internal/modules/billing/... ./internal/app/... ./internal/platform/config/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(billing): sell ultimate for telegram stars`.

### Task 4: Bot payments and commands

**Files:** create `internal/app/bot/{payments.go,payments_test.go}`; modify `client.go`, `updates.go`, `bootstrap.go` and their tests.

**Interfaces:**
- Consumes: the three Stars methods of `billing.Module` (Task 3) as `billingGateway`; `users.Module.UserID`.
- Produces: `Update.PreCheckoutQuery`, `Message.{Date int64, SuccessfulPayment, RefundedPayment}`, `Client.AnswerPreCheckout(ctx, id string, refusal string) error` (empty refusal means ok), `actionPaySupport`, `actionTerms`.

- [ ] **Step 1: Failing tests**
  - `getUpdates` asks for `message`, `callback_query`, `pre_checkout_query`.
  - Pre-checkout: profile ensured, then ok; each contract error → its own refusal text in the payer's language; a database error → returned, so the update is repeated; a 400 answer (expired query) → logged, next update handled.
  - `successful_payment`: profile ensured, then recorded with `message.date`; `ErrForeignInvoice` → logged as an error and skipped, or it would block the bot forever; message sent for `First` only; a storage error is returned; **a failed message of any kind is logged and not returned**.
  - `refunded_payment` calls `RecordStarsRefund`; an unknown charge is logged and skipped.
  - A payment message with no text never reaches `classifyMessage`.
  - `/paysupport` and `/terms` in both languages contain `@<SUPPORT_USERNAME>`; `/terms` contains `50`, `30`, `7` and neither `RUB` nor `₽`.
- [ ] **Step 2:** Run `go test ./internal/app/bot/`. Expected: FAIL.
- [ ] **Step 3: Implement.** Handle payments before `loginStartID`. `/terms` states: what is included, 50 Stars every 30 days until cancelled, Settings → My Stars, what stays after the end, refund on request within 7 days, the contact. Add both to `SetMyCommands`.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit `feat(bot): accept stars payments`.

### Task 5: Buying with a card through YooKassa

**Files:** create `billing/internal/infrastructure/yookassa/{client.go,client_test.go}`, `billing/internal/application/command/{checkout.go,sync_card_payment.go}` with tests; modify billing HTTP, module, config, both env examples.

**Interfaces (produces):**

```go
type CardPayment struct {
	ID, Status, Currency string // Status is YooKassa's: pending, waiting_for_capture, succeeded, canceled
	Amount, Refunded     int    // kopecks
	UserID               uuid.UUID // from metadata.user_id; uuid.Nil when absent
	PaidAt               time.Time // captured_at
}
type CardGateway interface {
	Create(ctx, userID uuid.UUID) (confirmationURL string, err error)
	Payment(ctx, id string) (CardPayment, error)
	Refund(ctx, CardPayment) (status string, err error)
	Succeeded(ctx, since time.Time) ([]CardPayment, error)
}
SyncCardPayment.Handle(ctx, paymentID string) error // read from the API, then store or mark refunded
```

- `POST /v1/billing/ultimate/checkout` → `{ "url" }`; `POST /v1/billing/webhooks/yookassa`, body limit 64K, no user.
- Config `YOOKASSA_SHOP_ID`, `YOOKASSA_SECRET_KEY`: both or none, else startup fails.

- [ ] **Step 1: Failing tests**
  - Client (`httptest`): Basic auth, `Idempotence-Key`, amount `"99.00"`/`RUB`, `capture: true`, `confirmation.type: "redirect"`, `return_url` = `MINI_APP_URL` origin + `/ultimate`, `metadata.user_id`; `"99.00"` parses to 9900 without floats; an error never contains the key; a non-https `confirmation_url` → error.
  - Sync: `pending`, `canceled`, `USD`, no `user_id`, unknown user → nothing stored, no error. `succeeded` → stored; twice → once. `Refunded == Amount` → an existing row gets `refunded_at`, **a missing one is not stored**; a partial refund changes nothing.
  - Period: from `PaidAt`, or from the current end when it is later. **Two different payments in parallel → 60 days.**
  - Checkout: refused with an unexpired Stars payment, and with 3 days + 1 min left.
  - Webhook: `payment.succeeded` uses `object.id`, `refund.succeeded` uses `object.payment_id`; other events → 200; id not matching `^[0-9a-f-]{36}$` → 400 with no request sent; a forged id (API answers 404) → 200, nothing stored; API or database error → 503.
  - Without keys: checkout and webhook 404, `cardPrice` null.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement.** Base `https://api.yookassa.ru/v3`, 10 s timeout, no redirects, answer up to 1 MB. `Succeeded`: `GET /payments?status=succeeded&captured_at.gte=<RFC3339>&limit=100`, following `next_cursor`. `LockUser` first inside the transaction that computes the period.
- [ ] **Step 4:** Run `go test -race ./internal/modules/billing/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(billing): sell ultimate by card through yookassa`.

### Task 6: Refunds and the daily check

**Files:** create `billing/internal/application/command/{refund.go,sync_payments.go}` with tests; modify billing HTTP and module, `internal/app/worker/bootstrap.go`.

**Interfaces (produces):** `POST /v1/admin/billing/refunds` `{provider, paymentId}` → `{ "refunded": bool, "renewalStopped": bool }`; `billing.Module.SyncPayments(ctx) error`.

- [ ] **Step 1: Failing tests**
  - Stars: renewal cancelled with the **first** charge of that user and subscription, then the given charge refunded, then `refunded_at`. A failed cancel → refund still goes, `renewalStopped: false`. `ErrAlreadyRefunded` → success. A failed refund → error, row unchanged.
  - YooKassa: an already full refund → no second request, row marked; status `succeeded` → marked; `pending` → `refunded: false`, row unchanged until the webhook. Key `refund:<paymentId>`.
  - Unknown payment 404; without the admin token 401.
  - Check: a missing Stars payment is stored once; **one whose id also appears as a refund is not stored**, and a stored one gets `refunded_at`; an unknown payer is logged and does not stop the rest; Stars failing does not stop YooKassa.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement.** Read all Stars transactions in pages of 100 before storing any, since a refund comes later in the list; comment `shortcut: reads the whole history daily, keep an offset when it passes 10,000`. YooKassa: the last 3 days through `SyncCardPayment`. The worker runs the check at start and every 24 hours, in the pattern of `gcTicker`.
- [ ] **Step 4:** Run `go test ./internal/modules/billing/... ./internal/app/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(billing): refund payments and restore missed ones`.

### Task 7: Longer reviews

**Files:** modify `reviews/internal/domain/{review.go,review_test.go}`, `reviews/internal/application/command/{create_review.go,save_draft.go,publish_review_test.go}`, `reviews/internal/delivery/http/{reviews.go,reviews_test.go}`, `reviews/module.go`, `internal/app/modules.go`.

**Interfaces:**
- Consumes: `billing.Module.IsUltimate` as `reviews.UltimateLookup` in `Dependencies.Ultimate`; nil (worker) means the ordinary limit.
- Produces: `domain.MaxBodyLen = 20000`, `domain.MaxUltimateBodyLen = 50000`, `NewReview(authorID, media, draft, maxBody int)`, `(*Review).SaveDraft(draft, maxBody int)`.

- [ ] **Step 1: Failing tests:** 20,001 characters fail without and pass with a subscription, 50,000 pass, 50,001 fail; after expiry a stored 30,000 draft publishes and saving it again gives `body`/`too_long`; a lookup error → 500, nothing saved; a 600 KB request is accepted, 700 KB → 413.
- [ ] **Step 2:** Run `go test ./internal/modules/reviews/...`. Expected: FAIL.
- [ ] **Step 3: Implement.** Ask for the limit before the transaction, so that one request does not hold two connections. `Publish` checks against `MaxUltimateBodyLen`. `maxWriteBodyBytes = "640K"`.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit `feat(reviews): allow 50,000 characters with ultimate`.

### Task 8 (`review-app`): Nameplate and badge next to nicknames

**Files:** create `src/shared/ui/UserName/{UserName.tsx,UserName.css,index.ts}`; modify `src/shared/ui/index.ts`, `src/shared/lib/cosmeticImageUrls.ts`, parsers and types in `src/entities/{battle,list,review,search,user,gamification}`, `src/shared/api/authPayload.ts`, and the nicknames in `Feed/FeedAuthor`, `BattleCard/BattleAuthorLink`, `ListCard`, `ReviewComments`, `RightRail`, `UserHeader`, `ReviewPage`, `SearchPage` (authors and reviews), `ProfilePage` (followers, following), `features/follow-user/ui/FollowRequests`, `ListTemplatePage`, `ListResultPage`. Tests: the parsers' tests, `server/shop-assets.test.mjs`.

**Interfaces (produces):**
- `UserName({ children: ReactNode; nameplate?: string; badge?: string; className?: string })`
- `cosmeticImageUrls` also returns `nameplate`, `badge`; `ShopItemKind` gains `"nameplate" | "badge"`; `ShopItem.ultimateOnly: boolean`, default false; equipped and equip input gain both slots

- [ ] **Step 1: Failing tests:** each parser keeps valid `avatarFrame`, `nameplate`, `badge` and drops `//evil.test/a.webp`; the shop accepts the new kinds; SSR of `UserName`: images have `alt=""` and `aria-hidden`, the text is in the markup, nothing extra without cosmetics.
- [ ] **Step 2:** Run `npm test` and `npm run test:ssr`. Expected: FAIL.
- [ ] **Step 3: Implement.** Nameplates are dark in both themes, so text over one is always white with a dark shadow. The name is cut with an ellipsis before the badge, the badge never shrinks (16 px, 20 px in the profile). The profile passes the badge only. Pass `frameUrl` to `UserAvatar` where it is missing.
- [ ] **Step 4:** Run tests, `npm run lint`, `npm run build`. Expected: PASS. Look at 320 px width with a 32-character name in both themes.
- [ ] **Step 5:** Commit `feat(profile): show nameplates and badges next to nicknames`.

### Task 9 (`review-app`): Status and review limit

**Files:** create `src/entities/ultimate/{index.ts,model/types.ts,model/reviewLimit.ts,model/reviewLimit.test.ts,api/ultimateApi.ts,api/parseUltimate.ts,api/parseUltimate.test.ts}`; modify `src/features/create-review/model/{validate.ts,validate.test.ts}`, `src/pages/CreateReviewPage/ui/CreateReviewPage.tsx`, `src/shared/lib/reviewBody.ts`, `package.json` (add `src/entities/ultimate/{api,model}/*.test.ts` to `test`).

**Interfaces (produces):**

```ts
type UltimateStatus = {
  active: boolean; paidUntil: string | null; priceStars: number;
  cardPrice: { amount: number; currency: string } | null;
  provider: "stars" | "yookassa" | null; supportUrl: string;
};
const ULTIMATE_QUERY_KEY = ["ultimate"];
fetchUltimate(signal?): Promise<UltimateStatus>
createStarsInvoice(): Promise<string>   // only https://t.me/
createCardCheckout(): Promise<string>   // only https://
reviewBodyLimit(status: UltimateStatus | undefined): number // 50_000 unless active is false
toCreatePayload(draft, status, maxBody: number)
```

- [ ] **Step 1: Failing tests:** the limit for undefined, active and inactive; `toCreatePayload` with 20,001 characters and both limits, message names the limit it used; request over 640 KB refused; the parser rejects a `javascript:` support URL and an invoice URL on another host.
- [ ] **Step 2:** Run `npm test`. Expected: FAIL.
- [ ] **Step 3: Implement.** The draft session is created once, so read the limit through a ref. Publishing passes 50,000 when the draft is unchanged. On a `too_long` answer for the body invalidate `ULTIMATE_QUERY_KEY`, keep the text, and show the limit with a link to `/ultimate`.
- [ ] **Step 4:** Run tests, lint, build. Expected: PASS.
- [ ] **Step 5:** Commit `feat(reviews): follow the ultimate text limit in the editor`.

### Task 10 (`review-app`): The `/ultimate` page and locked items

**Files:** create `src/pages/UltimatePage/{index.ts,ui/UltimatePage.tsx,ui/UltimatePage.css}`; modify `src/app/router.tsx`, `src/shared/lib/{publicRoutes.ts,publicRoutes.test.ts,refreshHome.ts}`, `src/shared/platform/{types.ts,telegram.ts}`, `src/vite-env.d.ts`, `src/widgets/{AppShell/AppShell.tsx,BottomNavigation/AccountMenu.tsx}`, `src/pages/{ProfilePage,SettingsPage,ShopPage}`, `server/shop-assets.test.mjs`.

**Interfaces (produces):** `PlatformAdapter.openInvoice?: (url: string) => Promise<"paid" | "cancelled" | "failed" | "pending">`, set only when the Telegram client has it.

- [ ] **Step 1: Failing tests:** `/ultimate` is client-only and not public; SSR of the shop: an Ultimate item shows "Ultimate", links to `/ultimate` without a subscription and has "Надеть" with one; the page: both buttons disabled until the box is checked, no card button and no `₽` in Telegram, no card button with `cardPrice: null`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement** the layout of the spec.
  - Mini App: `openInvoice`; without it, and on the website, the first click fetches the link and a visible link "Открыть в Telegram" appears.
  - Card: `window.location.assign(url)`.
  - After `paid`, `pending`, or a return to the page: ask every 2 s for up to a minute, and on focus; then "Платёж ещё обрабатывается" with a retry button. Success also refreshes `gamification-me`.
  - Active: "Оплачено до …"; Stars: how to cancel in Telegram; card: the pay button returns when 3 days are left. In the extra day: the renewal may still be on its way.
  - `ALREADY_ACTIVE` refreshes the status instead of showing an error.
- [ ] **Step 4:** Run tests, lint, build; open the page in both themes at 375 px and on desktop. Expected: PASS.
- [ ] **Step 5:** Commit `feat(ultimate): add the subscription page`.

### Task 11: The 26 images

**Files:** `storage/gamification/{ultimate_*,badge_*}.webp`; SVG sources in `storage/art-src/` (both git-ignored; sources are not uploaded).

- [ ] **Step 1:** Look at `complete_{frame,background,backdrop}.webp` and at the achievement icons first; take colours and outline widths from them.
- [ ] **Step 2:** Draw the emerald family (4) and the badges `movie`, `book`, `game`; **show the owner and wait for a yes** before drawing the other 19.
- [ ] **Step 3:** Draw the rest. Sizes: background 1600×600, backdrop 750×1600, frame 512×512, nameplate 640×96, badge 128×128.
- [ ] **Step 4: Check:** `magick identify` for sizes and transparency; badges ≤15 KB, nameplates ≤30 KB, others ≤100 KB; white text on the middle of a nameplate and of a backdrop has a contrast of at least 4.5:1; 14 badges told apart at 16 px in both themes; the frame's opening matches `complete_frame`.
- [ ] **Step 5:** Screenshots of a local feed, profile, comments and shop in both themes. The owner approves.

### Task 12: Docs, full check, release

**Files:** `README.md`, `CAPABILITY-MAP.md` (new `billing` row, review limit), `deploy/README.md` (variables, images, webhook).

- [ ] **Step 1:** Write the docs. Remind that every card payment is entered in "Мой налог" by the owner.
- [ ] **Step 2:** `gofmt -l cmd internal migrations`, `go vet ./...`, `go test -race ./...` with a database; `npm test`, `npm run test:ssr`, `npm run lint`, `npm run build`. All clean. A test bot and the YooKassa test shop locally: pay, see access, refund, see it gone.
- [ ] **Step 3:** A review of both branches, payments and access first.
- [ ] **Step 4: Release, each step on the owner's word:**
  1. Merge and push `review-app`.
  2. Owner: `SUPPORT_USERNAME` in the server's `.env`. Without it API, bot and worker do not start. Images to the server's `storage/gamification/`.
  3. Merge and push `review-api`; check health, `/ultimate`, `/terms`, `/paysupport`.
  4. Owner buys with Stars; refund through the admin endpoint; access is gone and the renewal is off; owner buys again and keeps it.
  5. Owner: test-shop keys, webhook `https://<site domain>/api/v1/billing/webhooks/yookassa` for `payment.succeeded` and `refund.succeeded`, one payment and refund; then the real keys.
- [ ] **Step 5:** On the first renewal, after 30 days, check that a second row with the same `subscription_id` appeared. Telegram does not document this message.
