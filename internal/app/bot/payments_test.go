package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	billingcontract "review-api/internal/modules/billing/contract"
	"review-api/internal/modules/users/contract"
)

var testUserID = uuid.MustParse("6f9619ff-8b86-4011-b42d-00c04fc964ff")

type fakeBilling struct {
	calls    *[]string
	err      error
	receipt  billingcontract.StarsReceipt
	checked  billingcontract.StarsPreCheckout
	recorded billingcontract.StarsPayment
	refunded string
}

func (f *fakeBilling) CheckStarsPayment(_ context.Context, q billingcontract.StarsPreCheckout) error {
	*f.calls = append(*f.calls, "check")
	f.checked = q
	return f.err
}

func (f *fakeBilling) RecordStarsPayment(_ context.Context, p billingcontract.StarsPayment) (billingcontract.StarsReceipt, error) {
	*f.calls = append(*f.calls, "record")
	f.recorded = p
	return f.receipt, f.err
}

func (f *fakeBilling) RecordStarsRefund(_ context.Context, chargeID string) error {
	*f.calls = append(*f.calls, "refund")
	f.refunded = chargeID
	return f.err
}

type payerUsers struct {
	fakeUsers
	calls *[]string
}

func (p *payerUsers) EnsureUser(ctx context.Context, profile contract.TelegramProfile) error {
	*p.calls = append(*p.calls, "ensure")
	return p.fakeUsers.EnsureUser(ctx, profile)
}

type paymentBot struct {
	app     *App
	users   *payerUsers
	billing *fakeBilling
	logs    *bytes.Buffer
	calls   []string // users, billing and Telegram calls in order
	bodies  map[string]map[string]any
	status  int // non-zero makes Telegram reject every call with this code
}

func newPaymentBot(t *testing.T) *paymentBot {
	t.Helper()
	b := &paymentBot{logs: &bytes.Buffer{}, bodies: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		method := path.Base(r.URL.Path)
		b.calls = append(b.calls, method)
		b.bodies[method] = body
		if b.status != 0 {
			w.WriteHeader(b.status)
			_, _ = io.WriteString(w, `{"ok":false,"description":"rejected"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(srv.Close)
	client := NewClient("123456:abcDEF_token-1")
	client.base = srv.URL
	b.users = &payerUsers{calls: &b.calls}
	b.billing = &fakeBilling{calls: &b.calls}
	b.app = &App{
		users: b.users, billing: b.billing, client: client,
		log:             slog.New(slog.NewTextHandler(b.logs, nil)),
		supportUsername: "review_support",
		miniAppURL:      "https://app.example.com",
		miniAppName:     "Review Hub",
	}
	return b
}

// assertPrivacy checks that no log line names the payer.
func (b *paymentBot) assertPrivacy(t *testing.T) {
	t.Helper()
	for _, secret := range []string{"Annabel", "annabel_handle", "abcDEF_token", "telegram_id"} {
		if strings.Contains(b.logs.String(), secret) {
			t.Errorf("log contains %q: %s", secret, b.logs)
		}
	}
}

func payer(lang string) *User {
	return &User{ID: 42, FirstName: "Annabel", Username: "annabel_handle", LanguageCode: lang}
}

func preCheckout(lang string) Update {
	return Update{PreCheckoutQuery: &PreCheckoutQuery{
		ID: "q1", From: payer(lang), Currency: "XTR", TotalAmount: 50, InvoicePayload: "ultimate:x",
	}}
}

func paymentUpdate(lang string) Update {
	return Update{Message: &Message{
		From: payer(lang), Chat: Chat{ID: 42, Type: "private"}, Date: 1_800_000_000,
		SuccessfulPayment: &SuccessfulPayment{
			Currency: "XTR", TotalAmount: 50, InvoicePayload: "ultimate:x",
			SubscriptionExpirationDate: 1_802_592_000, TelegramPaymentChargeID: "charge-1",
		},
	}}
}

func refundUpdate() Update {
	return Update{Message: &Message{
		Chat:            Chat{ID: 42, Type: "private"},
		RefundedPayment: &RefundedPayment{Currency: "XTR", TotalAmount: 50, TelegramPaymentChargeID: "charge-1"},
	}}
}

func TestPreCheckoutApproves(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ensure", "check", "answerPreCheckoutQuery"}; !slices.Equal(b.calls, want) {
		t.Fatalf("calls = %v, want %v", b.calls, want)
	}
	want := billingcontract.StarsPreCheckout{TelegramID: 42, Currency: "XTR", Payload: "ultimate:x"}
	if b.billing.checked != want {
		t.Fatalf("checked = %+v", b.billing.checked)
	}
	body := b.bodies["answerPreCheckoutQuery"]
	if body["pre_checkout_query_id"] != "q1" || body["ok"] != true || body["error_message"] != nil {
		t.Fatalf("answer = %#v", body)
	}
}

func TestPreCheckoutRefusals(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, tc := range []struct {
		err    error
		ru, en string
	}{
		{billingcontract.ErrForeignInvoice, "счёт", "invoice"},
		{billingcontract.ErrNotFound, "/start", "/start"},
		{billingcontract.ErrLinkUsed, "другой человек", "Someone else"},
		{billingcontract.ErrAlreadyActive, "3 дн", "3 days"},
	} {
		for lang, part := range map[string]string{"ru": tc.ru, "en": tc.en} {
			b := newPaymentBot(t)
			b.billing.err = tc.err
			if err := b.app.handle(context.Background(), preCheckout(lang)); err != nil {
				t.Fatalf("%v: %v", tc.err, err)
			}
			body := b.bodies["answerPreCheckoutQuery"]
			text, _ := body["error_message"].(string)
			if body["ok"] != false || !strings.Contains(text, part) || seen[text] {
				t.Errorf("%v/%s: answer = %#v", tc.err, lang, body)
			}
			seen[text] = true
			b.assertPrivacy(t)
		}
	}
}

func TestPreCheckoutRetries(t *testing.T) {
	t.Parallel()
	dbDown := errors.New("db down")
	for name, setup := range map[string]func(*paymentBot){
		"profile": func(b *paymentBot) { b.users.err = dbDown },
		"billing": func(b *paymentBot) { b.billing.err = dbDown },
		"answer":  func(b *paymentBot) { b.status = http.StatusBadGateway },
	} {
		b := newPaymentBot(t)
		setup(b)
		if err := b.app.handle(context.Background(), preCheckout("en")); err == nil {
			t.Errorf("%s: expected error", name)
		}
		if name != "answer" && slices.Contains(b.calls, "answerPreCheckoutQuery") {
			t.Errorf("%s: answered: %v", name, b.calls)
		}
	}
}

func TestPreCheckoutExpiredQueryIsSkipped(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	b.status = http.StatusBadRequest
	if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.logs.String(), "pre-checkout not answered") {
		t.Fatalf("log = %s", b.logs)
	}
}

func TestSuccessfulPayment(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string]string{
		"ru": "Ultimate активен до 14 февраля 2027 года.",
		"en": "Ultimate is active until 14 February 2027.",
	} {
		b := newPaymentBot(t)
		b.billing.receipt = billingcontract.StarsReceipt{First: true, PaidUntil: time.Unix(1_802_592_000, 0)}
		if err := b.app.handle(context.Background(), paymentUpdate(lang)); err != nil {
			t.Fatal(err)
		}
		if calls := []string{"ensure", "record", "sendMessage"}; !slices.Equal(b.calls, calls) {
			t.Fatalf("calls = %v", b.calls)
		}
		recorded := billingcontract.StarsPayment{
			ChargeID: "charge-1", Currency: "XTR", Payload: "ultimate:x", TelegramID: 42, Amount: 50,
			PaidAt: time.Unix(1_800_000_000, 0), ExpiresAt: time.Unix(1_802_592_000, 0),
		}
		if b.billing.recorded != recorded {
			t.Fatalf("recorded = %+v", b.billing.recorded)
		}
		if text := b.bodies["sendMessage"]["text"]; text != want {
			t.Fatalf("text = %q, want %q", text, want)
		}
	}
}

func TestSuccessfulPaymentWithoutExpiration(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	update := paymentUpdate("en")
	update.Message.SuccessfulPayment.SubscriptionExpirationDate = 0
	// A payment message is never read as a command.
	update.Message.Text = "/start"
	if err := b.app.handle(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	if !b.billing.recorded.ExpiresAt.IsZero() {
		t.Fatalf("expires = %v", b.billing.recorded.ExpiresAt)
	}
	// Not the first payment: no message.
	if calls := []string{"ensure", "record"}; !slices.Equal(b.calls, calls) {
		t.Fatalf("calls = %v", b.calls)
	}
}

func TestSuccessfulPaymentErrors(t *testing.T) {
	t.Parallel()
	for _, permanent := range []error{
		billingcontract.ErrForeignInvoice, billingcontract.ErrInvalid, billingcontract.ErrNotFound,
	} {
		b := newPaymentBot(t)
		b.billing.err = permanent
		if err := b.app.handle(context.Background(), paymentUpdate("en")); err != nil {
			t.Fatalf("%v: %v", permanent, err)
		}
		log := b.logs.String()
		for _, part := range []string{"level=ERROR", "payment_id=charge-1", "user_id=" + testUserID.String()} {
			if !strings.Contains(log, part) {
				t.Errorf("%v: log %q lacks %q", permanent, log, part)
			}
		}
		if slices.Contains(b.calls, "sendMessage") {
			t.Errorf("%v: message sent", permanent)
		}
		b.assertPrivacy(t)
	}

	for name, setup := range map[string]func(*paymentBot){
		"profile": func(b *paymentBot) { b.users.err = errors.New("db down") },
		"storage": func(b *paymentBot) { b.billing.err = errors.New("db down") },
	} {
		b := newPaymentBot(t)
		setup(b)
		if err := b.app.handle(context.Background(), paymentUpdate("en")); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

// A profile Telegram data cannot refresh may still exist, so billing decides.
func TestSuccessfulPaymentWithInvalidProfile(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	b.users.err = contract.ErrInvalidProfile
	if err := b.app.handle(context.Background(), paymentUpdate("en")); err != nil {
		t.Fatal(err)
	}
	if calls := []string{"ensure", "record"}; !slices.Equal(b.calls, calls) {
		t.Fatalf("calls = %v", b.calls)
	}
	b.assertPrivacy(t)
}

func TestSuccessfulPaymentFailedMessageIsNotReturned(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway, -1} {
		b := newPaymentBot(t)
		b.billing.receipt = billingcontract.StarsReceipt{First: true, PaidUntil: time.Now().Add(time.Hour)}
		if status < 0 {
			b.app.client.base = "http://127.0.0.1:1"
		} else {
			b.status = status
		}
		if err := b.app.handle(context.Background(), paymentUpdate("en")); err != nil {
			t.Fatalf("%d: %v", status, err)
		}
		if !strings.Contains(b.logs.String(), "payment_id=charge-1") {
			t.Errorf("%d: log = %s", status, b.logs)
		}
		b.assertPrivacy(t)
	}
}

func TestRefundedPayment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err      error
		wantErr  bool
		wantsLog string
	}{
		{nil, false, ""},
		{billingcontract.ErrNotFound, false, "payment_id=charge-1"},
		{errors.New("db down"), true, ""},
	} {
		b := newPaymentBot(t)
		b.billing.err = tc.err
		err := b.app.handle(context.Background(), refundUpdate())
		if (err != nil) != tc.wantErr || b.billing.refunded != "charge-1" {
			t.Fatalf("%v: err=%v refunded=%q", tc.err, err, b.billing.refunded)
		}
		if !strings.Contains(b.logs.String(), tc.wantsLog) {
			t.Errorf("%v: log = %s", tc.err, b.logs)
		}
		if calls := []string{"refund"}; !slices.Equal(b.calls, calls) {
			t.Errorf("%v: calls = %v", tc.err, b.calls)
		}
	}
}

func TestPaymentCommands(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"/paysupport", "/terms"} {
		var texts []string
		for _, lang := range []string{"ru", "en"} {
			b := newPaymentBot(t)
			err := b.app.handle(context.Background(), Update{Message: &Message{
				From: payer(lang), Chat: Chat{ID: 42, Type: "private"}, Text: command,
			}})
			if err != nil {
				t.Fatal(err)
			}
			text, _ := b.bodies["sendMessage"]["text"].(string)
			parts := []string{"@review_support"}
			if command == "/terms" {
				parts = append(parts, "50 Stars", "30", "7")
			}
			for _, part := range parts {
				if !strings.Contains(text, part) {
					t.Errorf("%s/%s: %q lacks %q", command, lang, text, part)
				}
			}
			for _, banned := range []string{"RUB", "₽", "99", "руб"} {
				if strings.Contains(text, banned) {
					t.Errorf("%s/%s: %q mentions %q", command, lang, text, banned)
				}
			}
			texts = append(texts, text)
		}
		if texts[0] == texts[1] {
			t.Errorf("%s: same text in both languages", command)
		}
	}
}
