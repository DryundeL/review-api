package bot

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	billingcontract "review-api/internal/modules/billing/contract"
	"review-api/internal/modules/users/contract"
)

type billingGateway interface {
	CheckStarsPayment(ctx context.Context, q billingcontract.StarsPreCheckout) error
	RecordStarsPayment(ctx context.Context, p billingcontract.StarsPayment) (billingcontract.StarsReceipt, error)
	RecordStarsRefund(ctx context.Context, chargeID string) error
}

// handlePreCheckout must answer within 10 seconds, so it does nothing but decide.
func (a *App) handlePreCheckout(ctx context.Context, q *PreCheckoutQuery) error {
	if q.From == nil {
		return nil
	}
	userID, err := a.ensurePayer(ctx, q.From)
	if err != nil {
		return err
	}
	var refusal string
	if err := a.billing.CheckStarsPayment(ctx, billingcontract.StarsPreCheckout{
		TelegramID: q.From.ID, Currency: q.Currency, Payload: q.InvoicePayload,
	}); err != nil {
		var refused bool
		if refusal, refused = paymentRefusal(isRussian(q.From.LanguageCode), err); !refused {
			return err
		}
		a.log.Warn("pre-checkout refused", "user_id", userID, "reason", err)
	}
	return a.ignorePermanent(a.client.AnswerPreCheckout(ctx, q.ID, refusal), "pre-checkout not answered")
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
	userID, err := a.ensurePayer(ctx, message.From)
	if err != nil {
		return err
	}
	payment := billingcontract.StarsPayment{
		ChargeID:   chargeID,
		Currency:   paid.Currency,
		Payload:    paid.InvoicePayload,
		TelegramID: message.From.ID,
		Amount:     paid.TotalAmount,
		PaidAt:     time.Unix(message.Date, 0),
	}
	if paid.SubscriptionExpirationDate > 0 {
		payment.ExpiresAt = time.Unix(paid.SubscriptionExpirationDate, 0)
	}
	receipt, err := a.billing.RecordStarsPayment(ctx, payment)
	if errors.Is(err, billingcontract.ErrForeignInvoice) || errors.Is(err, billingcontract.ErrInvalid) ||
		errors.Is(err, billingcontract.ErrNotFound) {
		a.log.Error("stars payment skipped", "payment_id", chargeID, "user_id", userID, "error", err)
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
	if err := a.client.SendMessage(ctx, message.Chat.ID, text, nil); err != nil {
		a.log.Warn("ultimate message not delivered", "payment_id", chargeID, "user_id", userID, "error", err)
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

// ensurePayer creates the profile as /start does and returns the user id for logs. A profile that
// cannot be stored is not an error: billing then decides by what is already stored.
func (a *App) ensurePayer(ctx context.Context, from *User) (uuid.UUID, error) {
	if err := a.users.EnsureUser(ctx, telegramProfile(from)); err != nil {
		if !errors.Is(err, contract.ErrInvalidProfile) {
			return uuid.Nil, err
		}
		a.log.Warn("payer profile is invalid")
	}
	userID, err := a.users.UserID(ctx, from.ID)
	if errors.Is(err, contract.ErrNotFound) {
		return uuid.Nil, nil
	}
	return userID, err
}

// paymentRefusal is false for errors that do not decide the payment.
func paymentRefusal(ru bool, err error) (string, bool) {
	var russian, english string
	switch {
	case errors.Is(err, billingcontract.ErrForeignInvoice):
		russian = "Этот счёт не подходит. Откройте страницу Ultimate и попробуйте ещё раз."
		english = "This invoice is not valid. Open the Ultimate page and try again."
	case errors.Is(err, billingcontract.ErrNotFound):
		russian = "Не удалось найти ваш профиль. Отправьте боту /start и попробуйте ещё раз."
		english = "Your profile was not found. Send /start to the bot and try again."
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

Что входит: особые фоны, рамки и подложки, плашка за ником, значок и обзоры до 50 000 символов.

Цена: %d Stars каждые 30 дней, пока вы не отмените подписку.
Отмена: Настройки → Мои звёзды → подписка. Доступ сохраняется до конца оплаченного периода.

После окончания: оформление Ultimate скрывается и вернётся после новой оплаты. Опубликованные длинные обзоры остаются, но сохранить их правку можно только в пределах 20 000 символов.

Возврат: по запросу в течение 7 дней после оплаты.
Контакт: @%s`, billingcontract.PriceStars, support)
	}
	return fmt.Sprintf(`review-hub ultimate terms

Included: exclusive backgrounds, avatar frames and backdrops, a nameplate, a badge and reviews up to 50,000 characters.

Price: %d Stars every 30 days until you cancel.
Cancelling: Settings → My Stars → the subscription. Access stays until the end of the paid period.

After it ends: Ultimate cosmetics are hidden and come back after a new payment. Published long reviews stay, but an edit can only be saved within 20,000 characters.

Refunds: on request within 7 days of a payment.
Contact: @%s`, billingcontract.PriceStars, support)
}
