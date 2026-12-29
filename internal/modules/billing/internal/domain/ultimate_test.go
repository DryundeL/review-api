package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParsePayload(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	if got, ok := ParsePayload(NewPayload(id)); !ok || got != id {
		t.Fatalf("own payload = %v, %v", got, ok)
	}
	for _, payload := range []string{
		"", "ultimate", "ultimate:", id.String(), "other:" + id.String(),
		"ultimate:" + strings.ReplaceAll(id.String(), "-", ""),
		"ultimate:{" + id.String() + "}", "ultimate:urn:uuid:" + id.String(),
		"ultimate:" + id.String() + " ", "Ultimate:" + id.String(),
		"ultimate:" + uuid.Nil.String(),
	} {
		if _, ok := ParsePayload(payload); ok {
			t.Errorf("accepted %q", payload)
		}
	}
}

func TestPurchaseRules(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		left          time.Duration
		stars, prepay bool
	}{
		"a minute left":           {time.Minute, false, true},
		"just ended":              {0, true, true},
		"extra day":               {-23 * time.Hour, true, true},
		"three days left":         {3 * 24 * time.Hour, false, true},
		"three days and a minute": {3*24*time.Hour + time.Minute, false, false},
	} {
		until := now.Add(tc.left)
		if got := CanBuyStars(&until, now); got != tc.stars {
			t.Errorf("%s: CanBuyStars = %v", name, got)
		}
		if got := CanPrepay(&until, now); got != tc.prepay {
			t.Errorf("%s: CanPrepay = %v", name, got)
		}
	}
	soon, later := now.Add(time.Minute), now.Add(prepayWindow+time.Minute)
	for name, tc := range map[string]struct {
		paid, stars *time.Time
		want        bool
	}{
		"nothing paid":           {nil, nil, true},
		"card, a minute left":    {&soon, nil, true},
		"card, over three days":  {&later, nil, false},
		"stars, a minute left":   {&soon, &soon, false},
		"stars ended, card left": {&soon, &now, true},
	} {
		if got := CanBuyCard(tc.paid, tc.stars, now); got != tc.want {
			t.Errorf("%s: CanBuyCard = %v", name, got)
		}
	}
	if !CanBuyStars(nil, now) || !CanPrepay(nil, now) {
		t.Error("a user without a subscription must be able to buy")
	}
}
