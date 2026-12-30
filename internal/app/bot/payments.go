package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	billingcontract "review-api/internal/modules/billing/contract"
	"review-api/internal/modules/users/contract"
)

const (
	// preCheckoutTimeout leaves a margin of the 10 seconds Telegram waits for an answer.
	preCheckoutTimeout = 8 * time.Second
	// Updates are handled one by one, so these two hold up the next pre-checkout.
	activeMessageTimeout = 2 * time.Second
	payerTimeout         = time.Second
)

type billingGateway interface {
	CheckStarsPayment(ctx context.Context, q billingcontract.StarsPreCheckout) error
	RecordStarsPayment(ctx context.Context, p billingcontract.StarsPayment) (billingcontract.StarsReceipt, error)
	RecordStarsRefund(ctx context.Context, chargeID string) error
}

// handlePreCheckout must answer in time, so it does nothing but decide and logs after the answer.
func (a *App) handlePreCheckout(ctx context.Context, q *PreCheckoutQuery) error {
	if q.From == nil {
		return nil
	}
	if !validQueryID(q.ID) {
		// It cannot be answered, and a returned error would repeat it forever.
		a.log.Error("pre-checkout skipped, invalid id", a.payer(ctx, q.From.ID))
		return nil
	}
	answerCtx, cancel := context.WithTimeout(ctx, preCheckoutTimeout)
	defer cancel()
	invalidProfile, refused, err := a.answerPreCheckout(answerCtx, q)
	// Repeating these cannot help: Telegram rejected the answer or no longer waits for it.
	var api *APIError
	rejected := errors.As(err, &api) && !api.Temporary()
	late := err != nil && ctx.Err() == nil && errors.Is(answerCtx.Err(), context.DeadlineExceeded)
	if !invalidProfile && refused == nil && !rejected && !late {
		return err
	}
	payer := a.payer(ctx, q.From.ID)
	if invalidProfile {
		a.log.Warn("payer profile is invalid", payer)
	}
	if refused != nil {
		a.log.Warn("pre-checkout refused", payer, "reason", refused)
	}
	if rejected || late {
		a.log.Warn("pre-checkout not answered", payer, "error", err)
		return nil
	}
	return err
}

// answerPreCheckout returns the reason of a refusal apart from err, which means there was no answer.
func (a *App) answerPreCheckout(ctx context.Context, q *PreCheckoutQuery) (invalidProfile bool, refused, err error) {
	invalidProfile, err = a.ensurePayer(ctx, q.From)
	if err != nil {
		return invalidProfile, nil, err
	}
	refused = a.billing.CheckStarsPayment(ctx, billingcontract.StarsPreCheckout{
		TelegramID: q.From.ID, Currency: q.Currency, Payload: q.InvoicePayload,
	})
	var refusal string
	if refused != nil {
		var decided bool
		if refusal, decided = paymentRefusal(isRussian(q.From.LanguageCode), refused); !decided {
			return invalidProfile, nil, refused
		}
	}
	return invalidProfile, refused, a.client.AnswerPreCheckout(ctx, q.ID, refusal)
}

// handleSuccessfulPayment returns only errors a repeated delivery can fix: the offset does not move
// past a returned error, so a permanent one would block the bot.
func (a *App) handleSuccessfulPayment(ctx context.Context, message *Message) error {
	paid := message.SuccessfulPayment
	chargeID := paid.TelegramPaymentChargeID
	if message.From == nil {
		a.log.Error("stars payment skipped, no payer", "payment_id", chargeID)
		return nil
	}
	invalidProfile, err := a.ensurePayer(ctx, message.From)
	if err != nil {
		return err
	}
	if invalidProfile {
		defer func() { a.log.Warn("payer profile is invalid", a.payer(ctx, message.From.ID)) }()
	}
	payment := billingcontract.StarsPayment{
		ChargeID:   chargeID,
		Currency:   paid.Currency,
		Payload:    paid.InvoicePayload,
		TelegramID: message.From.ID,
		Amount:     paid.TotalAmount,
		PaidAt:     unixTime(message.Date),
		ExpiresAt:  unixTime(paid.SubscriptionExpirationDate),
	}
	receipt, err := a.billing.RecordStarsPayment(ctx, payment)
	if errors.Is(err, billingcontract.ErrForeignInvoice) || errors.Is(err, billingcontract.ErrInvalid) ||
		errors.Is(err, billingcontract.ErrNotFound) {
		// One without a date is stored by the daily check, with the date from Telegram's history.
		a.log.Error("stars payment skipped", "payment_id", chargeID, a.payer(ctx, message.From.ID), "error", err)
		return nil
	}
	if err != nil {
		return err
	}
	if !receipt.First || message.Chat.Type != "private" {
		return nil
	}
	// The payment is stored: a message that cannot be delivered must not repeat the update.
	text := activeMessage(isRussian(message.From.LanguageCode), receipt.PaidUntil)
	sendCtx, cancel := context.WithTimeout(ctx, activeMessageTimeout)
	defer cancel()
	if err := a.client.SendMessage(sendCtx, message.Chat.ID, text, nil); err != nil {
		a.log.Warn("ultimate message not delivered", "payment_id", chargeID, a.payer(ctx, message.From.ID), "error", err)
	}
	return nil
}

func (a *App) handleRefundedPayment(ctx context.Context, refund *RefundedPayment) error {
	err := a.billing.RecordStarsRefund(ctx, refund.TelegramPaymentChargeID)
	if errors.Is(err, billingcontract.ErrNotFound) {
		a.log.Warn("refund of unknown payment skipped", "payment_id", refund.TelegramPaymentChargeID)
		return nil
	}
	return err
}

// ensurePayer creates the profile as /start does. A profile that cannot be stored is not an
// error: billing then decides by what is already stored.
func (a *App) ensurePayer(ctx context.Context, from *User) (invalidProfile bool, err error) {
	err = a.users.EnsureUser(ctx, telegramProfile(from))
	if errors.Is(err, contract.ErrInvalidProfile) {
		return true, nil
	}
	return false, err
}

// payer is the user id for a log line; an empty attribute, which slog leaves out, when it is not
// known. It reads the database, so it is called only when the payment is already decided.
func (a *App) payer(ctx context.Context, telegramID int64) slog.Attr {
	ctx, cancel := context.WithTimeout(ctx, payerTimeout)
	defer cancel()
	userID, err := a.users.UserID(ctx, telegramID)
	if err != nil {
		return slog.Attr{}
	}
	return slog.Any("user_id", userID)
}

// paymentRefusal is false for errors that do not decide the payment.
func paymentRefusal(ru bool, err error) (string, bool) {
	var russian, english string
	switch {
	case errors.Is(err, billingcontract.ErrForeignInvoice):
		russian = "Этот счёт не подходит. Откройте страницу Ultimate и попробуйте ещё раз."
		english = "This invoice is not valid. Open the Ultimate page and try again."
	case errors.Is(err, billingcontract.ErrNotFound):
		russian = "Не удалось найти ваш профиль. Напишите в поддержку: команда /paysupport в чате с ботом."
		english = "Your profile was not found. Contact support: send /paysupport to the bot."
	case errors.Is(err, billingcontract.ErrLinkUsed):
		russian = "По этой ссылке уже платил другой человек. Получите свою на странице Ultimate."
		english = "Someone else has already paid with this link. Get your own on the Ultimate page."
	case errors.Is(err, billingcontract.ErrAlreadyActive):
		russian = "Ultimate уже оплачен больше чем на 3 дня вперёд. Платить ещё раз пока не нужно."
		english = "Ultimate is already paid for more than 3 days ahead. No need to pay again yet."
	default:
		return "", false
	}
	if ru {
		return russian, true
	}
	return english, true
}

var russianMonths = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

// activeMessage names the month, so the date reads the same everywhere. The date is in UTC.
func activeMessage(ru bool, until time.Time) string {
	until = until.UTC()
	if ru {
		return fmt.Sprintf("Ultimate активен до %d %s %d года.", until.Day(), russianMonths[until.Month()-1], until.Year())
	}
	return "Ultimate is active until " + until.Format("2 January 2006") + "."
}

func paySupportMessage(ru bool, support string) string {
	if ru {
		return fmt.Sprintf("Вопросы по оплате: напишите @%s и приложите чек об оплате из Telegram.", support)
	}
	return fmt.Sprintf("Payment questions: write to @%s and attach the payment receipt from Telegram.", support)
}

func termsMessage(ru bool, support string) string {
	if ru {
		return fmt.Sprintf(`Условия review-hub ultimate

Что входит: своя аватарка, фото в обзорах, особые фоны, рамки и подложки, плашка за ником, значок и обзоры до 50 000 символов. Битвы до 8 вариантов с окончанием через 1, 3 или 7 дней. Тир-листы и топы до 100 элементов и 20 тиров с общим рейтингом. Добавление произведений в каталог по ссылке, до 10 в сутки.

Цена: %d Stars каждые 30 дней, пока вы не отмените подписку.
Отмена: Настройки → Мои звёзды → подписка. Доступ сохраняется до конца оплаченного периода.

После окончания: своя аватарка и оформление Ultimate скрываются и вернутся после новой оплаты. Опубликованные длинные обзоры и фото в них остаются, но сохранить правку можно только в пределах 20 000 символов и без новых фото. Битвы и шаблоны остаются. Большой шаблон можно менять, но не увеличить и не скопировать. Общий рейтинг скрывается до новой оплаты. Добавленные произведения остаются.

Возврат: по запросу в течение 7 дней после оплаты.
Контакт: @%s`, billingcontract.PriceStars, support)
	}
	return fmt.Sprintf(`review-hub ultimate terms

Included: your own avatar, photos in reviews, exclusive backgrounds, avatar frames and backdrops, a nameplate, a badge and reviews up to 50,000 characters. Battles of up to 8 options that end in 1, 3 or 7 days. Tier lists and tops of up to 100 items and 20 tiers with a common rating. Adding titles to the catalog by a link, up to 10 a day.

Price: %d Stars every 30 days until you cancel.
Cancelling: Settings → My Stars → the subscription. Access stays until the end of the paid period.

After it ends: your own avatar and Ultimate cosmetics are hidden and come back after a new payment. Published long reviews and their photos stay, but an edit can only be saved within 20,000 characters and without new photos. Battles and templates stay. A big template can be edited but not enlarged or copied. The common rating is hidden until a new payment. Added titles stay.

Refunds: on request within 7 days of a payment.
Contact: @%s`, billingcontract.PriceStars, support)
}
