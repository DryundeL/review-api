// Package domain holds the rules of review-hub ultimate: payments, their payload and when to buy again.
package domain

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// prepayWindow is how early the next period can be paid for.
const prepayWindow = 3 * 24 * time.Hour

const payloadPrefix = "ultimate:"

// Payment is one paid period. SubscriptionID and TelegramID are set for Stars only.
type Payment struct {
	Provider       string
	ID             string
	SubscriptionID *uuid.UUID
	UserID         uuid.UUID
	TelegramID     *int64
	Amount         int
	Currency       string
	PaidAt         time.Time
	ExpiresAt      time.Time
	RefundedAt     *time.Time
}

var cardPaymentID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// IsCardPaymentID checks the form of a YooKassa payment id.
func IsCardPaymentID(id string) bool {
	return cardPaymentID.MatchString(id)
}

func NewPayload(subscriptionID uuid.UUID) string {
	return payloadPrefix + subscriptionID.String()
}

func ParsePayload(payload string) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimPrefix(payload, payloadPrefix))
	// uuid.Parse accepts several spellings; only the one we send is ours.
	if err != nil || id == uuid.Nil || payload != NewPayload(id) {
		return uuid.Nil, false
	}
	return id, true
}

// CanBuyStars allows a new Stars subscription only when no paid day is left: its period starts at once.
func CanBuyStars(paidUntil *time.Time, now time.Time) bool {
	return paidUntil == nil || !paidUntil.After(now)
}

// CanPrepay allows a payment when at most three paid days are left.
func CanPrepay(paidUntil *time.Time, now time.Time) bool {
	return paidUntil == nil || !paidUntil.After(now.Add(prepayWindow))
}

// CanBuyCard refuses while a Stars subscription runs: Telegram renews it, so a card would pay twice.
func CanBuyCard(paidUntil, starsUntil *time.Time, now time.Time) bool {
	return CanBuyStars(starsUntil, now) && CanPrepay(paidUntil, now)
}
