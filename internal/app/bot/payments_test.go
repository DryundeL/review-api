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
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	billingcontract "review-api/internal/modules/billing/contract"
	"review-api/internal/modules/users/contract"
)

var testUserID = uuid.MustParse("6f9619ff-8b86-4011-b42d-00c04fc964ff")

type fakeBilling struct {
	calls    *[]string
	err      error
	hang     bool          // the check ends only with its context
	left     time.Duration // time to the deadline of the last check
	receipt  billingcontract.StarsReceipt
	checked  billingcontract.StarsPreCheckout
	recorded billingcontract.StarsPayment
	refunded string
}

func (f *fakeBilling) CheckStarsPayment(ctx context.Context, q billingcontract.StarsPreCheckout) error {
	*f.calls = append(*f.calls, "check")
	f.left = timeLeft(ctx)
	f.checked = q
	if f.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

func (f *fakeBilling) RecordStarsPayment(_ context.Context, p billingcontract.StarsPayment) (billingcontract.StarsReceipt, error) {
	*f.calls = append(*f.calls, "record")
	f.recorded = p
	if p.PaidAt.IsZero() {
		return billingcontract.StarsReceipt{}, billingcontract.ErrInvalid
	}
	return f.receipt, f.err
}

func (f *fakeBilling) RecordStarsRefund(_ context.Context, chargeID string) error {
	*f.calls = append(*f.calls, "refund")
	f.refunded = chargeID
	return f.err
}

// timeLeft is zero without a deadline.
func timeLeft(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	return time.Until(deadline)
}

type payerUsers struct {
	fakeUsers
	calls  *[]string
	idErr  error
	hang   bool          // EnsureUser ends only with its context
	left   time.Duration // time to the deadline of the last EnsureUser
	idLeft time.Duration // the same for UserID
}

func (p *payerUsers) EnsureUser(ctx context.Context, profile contract.TelegramProfile) error {
	*p.calls = append(*p.calls, "ensure")
	p.left = timeLeft(ctx)
	if p.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	return p.fakeUsers.EnsureUser(ctx, profile)
}

func (p *payerUsers) UserID(ctx context.Context, _ int64) (uuid.UUID, error) {
	*p.calls = append(*p.calls, "user id")
	p.idLeft = timeLeft(ctx)
	if p.idErr != nil {
		return uuid.Nil, p.idErr
	}
	return testUserID, nil
}

type paymentBot struct {
	app     *App
	users   *payerUsers
	billing *fakeBilling
	logs    *bytes.Buffer
	calls   []string // users, billing and Telegram calls in order
	bodies  map[string]map[string]any
	status  int           // non-zero makes Telegram reject every call with this code
	left    time.Duration // time to the deadline of the last Telegram call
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
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b.left = timeLeft(r.Context())
		return http.DefaultTransport.RoundTrip(r)
	})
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

func (b *paymentBot) assertLog(t *testing.T, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(b.logs.String(), part) {
			t.Errorf("log lacks %q: %s", part, b.logs)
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
		{billingcontract.ErrNotFound, "/paysupport", "/paysupport"},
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
			// The id is only for the log, so Telegram gets its answer first.
			if want := []string{"ensure", "check", "answerPreCheckoutQuery", "user id"}; !slices.Equal(b.calls, want) {
				t.Errorf("%v/%s: calls = %v, want %v", tc.err, lang, b.calls, want)
			}
			b.assertLog(t, "pre-checkout refused", "user_id="+testUserID.String())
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
	b.assertLog(t, "pre-checkout not answered", "user_id="+testUserID.String())
	b.assertPrivacy(t)
}

func TestPreCheckoutInvalidIDIsSkipped(t *testing.T) {
	t.Parallel()
	for name, id := range map[string]string{"empty": "", "too long": strings.Repeat("1", 257)} {
		b := newPaymentBot(t)
		update := preCheckout("en")
		update.PreCheckoutQuery.ID = id
		if err := b.app.handle(context.Background(), update); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if want := []string{"user id"}; !slices.Equal(b.calls, want) {
			t.Errorf("%s: calls = %v, want %v", name, b.calls, want)
		}
		b.assertLog(t, "pre-checkout skipped", "user_id="+testUserID.String())
		b.assertPrivacy(t)
	}
}

// Telegram waits 10 seconds, for the profile, the decision and the answer together.
func TestPreCheckoutDeadline(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
		t.Fatal(err)
	}
	for name, left := range map[string]time.Duration{"profile": b.users.left, "billing": b.billing.left, "answer": b.left} {
		if left <= 0 || left > 8*time.Second {
			t.Errorf("%s: time left = %v, want at most 8s", name, left)
		}
	}
	if b.left > b.users.left {
		t.Errorf("answer has %v, more than the %v left for the profile", b.left, b.users.left)
	}
}

// Telegram no longer waits for it, so a repeat would only hold up the updates behind it.
func TestPreCheckoutOutOfTimeIsDropped(t *testing.T) {
	t.Parallel()
	for name, hang := range map[string]func(*paymentBot){
		"profile": func(b *paymentBot) { b.users.hang = true },
		"billing": func(b *paymentBot) { b.billing.hang = true },
		"answer": func(b *paymentBot) {
			b.app.client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			// The test server starts outside the bubble: waiting for the network would stop its clock.
			b := newPaymentBot(t)
			hang(b)
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
					t.Errorf("err = %v, want the update dropped", err)
				}
				if spent := time.Since(start); spent != 8*time.Second {
					t.Errorf("spent %v, want 8s", spent)
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if err := b.app.handle(ctx, preCheckout("en")); err == nil {
					t.Error("a stopping bot must keep the update")
				}
			})
			b.assertLog(t, "pre-checkout not answered", "user_id="+testUserID.String())
			if n := strings.Count(b.logs.String(), "\n"); n != 1 {
				t.Errorf("log lines = %d, want 1: %s", n, b.logs)
			}
			b.assertPrivacy(t)
		})
	}
}

func TestPreCheckoutReadsUserIDOnce(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	b.users.err, b.billing.err = contract.ErrInvalidProfile, billingcontract.ErrLinkUsed
	b.status = http.StatusBadRequest
	if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ensure", "check", "answerPreCheckoutQuery", "user id"}; !slices.Equal(b.calls, want) {
		t.Errorf("calls = %v, want %v", b.calls, want)
	}
	b.assertLog(t, "payer profile is invalid", "pre-checkout refused", "pre-checkout not answered")
	if n := strings.Count(b.logs.String(), "user_id="+testUserID.String()); n != 3 {
		t.Errorf("lines with the user id = %d, want 3: %s", n, b.logs)
	}
}

// The user id is only for logs: without it the payer is still answered and the payment stored.
func TestPaymentsWithoutUserID(t *testing.T) {
	t.Parallel()
	for _, idErr := range []error{contract.ErrNotFound, errors.New("db down")} {
		b := newPaymentBot(t)
		b.users.err, b.users.idErr = contract.ErrInvalidProfile, idErr
		b.billing.receipt = billingcontract.StarsReceipt{First: true, PaidUntil: time.Now().Add(time.Hour)}
		if err := b.app.handle(context.Background(), preCheckout("en")); err != nil {
			t.Fatalf("%v: pre-checkout: %v", idErr, err)
		}
		if err := b.app.handle(context.Background(), paymentUpdate("en")); err != nil {
			t.Fatalf("%v: payment: %v", idErr, err)
		}
		want := []string{
			"ensure", "check", "answerPreCheckoutQuery", "user id",
			"ensure", "record", "sendMessage", "user id",
		}
		if !slices.Equal(b.calls, want) {
			t.Errorf("%v: calls = %v, want %v", idErr, b.calls, want)
		}
		if b.users.idLeft <= 0 || b.users.idLeft > time.Second {
			t.Errorf("%v: time for the user id = %v, want at most 1s", idErr, b.users.idLeft)
		}
		if strings.Contains(b.logs.String(), "user_id") {
			t.Errorf("%v: log has an unknown user id: %s", idErr, b.logs)
		}
		b.assertPrivacy(t)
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
		if b.left <= 0 || b.left > 2*time.Second {
			t.Fatalf("time for the message = %v, want at most 2s", b.left)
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

// Billing refuses it, and the daily check stores the payment with the date from the history.
func TestSuccessfulPaymentWithoutDate(t *testing.T) {
	t.Parallel()
	b := newPaymentBot(t)
	update := paymentUpdate("en")
	update.Message.Date = 0
	if err := b.app.handle(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	if !b.billing.recorded.PaidAt.IsZero() {
		t.Fatalf("paid = %v, want zero", b.billing.recorded.PaidAt)
	}
	if want := []string{"ensure", "record", "user id"}; !slices.Equal(b.calls, want) {
		t.Errorf("calls = %v, want %v", b.calls, want)
	}
	b.assertLog(t, "level=ERROR", "stars payment skipped", "payment_id=charge-1", "user_id="+testUserID.String())
	b.assertPrivacy(t)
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
	if calls := []string{"ensure", "record", "user id"}; !slices.Equal(b.calls, calls) {
		t.Fatalf("calls = %v", b.calls)
	}
	b.assertLog(t, "payer profile is invalid", "user_id="+testUserID.String())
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
				perks := map[string][]string{
					"ru": {
						"своя аватарка", "фото в обзорах", "без новых фото", "до 8 вариантов", "1, 3 или 7 дней", "до 100 элементов и 20 тиров",
						"с общим рейтингом", "Битвы и шаблоны остаются", "не увеличить и не скопировать", "Общий рейтинг скрывается до новой оплаты",
						"Добавление произведений в каталог по ссылке, до 10 в сутки", "Добавленные произведения остаются",
					},
					"en": {
						"your own avatar", "photos in reviews", "without new photos", "up to 8 options", "1, 3 or 7 days", "up to 100 items and 20 tiers",
						"with a common rating", "Battles and templates stay", "not enlarged or copied", "The common rating is hidden until a new payment",
						"Adding titles to the catalog by a link, up to 10 a day", "Added titles stay",
					},
				}
				parts = append(parts, perks[lang]...)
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
