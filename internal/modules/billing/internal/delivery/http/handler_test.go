package billinghttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/application/query"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/modules/billing/internal/infrastructure/quota"
	"review-api/internal/platform/httpserver"
)

type fakePayments struct {
	ports.Payments
	access   ports.Access
	stored   []domain.Payment
	inserted []domain.Payment
	storeErr error
}

func (f *fakePayments) Find(_ context.Context, provider, id string) (domain.Payment, error) {
	for _, p := range f.stored {
		if p.Provider == provider && p.ID == id {
			return p, nil
		}
	}
	return domain.Payment{}, contract.ErrNotFound
}

func (f *fakePayments) FirstCharge(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "c0", nil
}

func (f *fakePayments) MarkRefunded(context.Context, string, string, time.Time) error { return nil }

func (f *fakePayments) LockUser(context.Context, uuid.UUID) error { return f.storeErr }

func (f *fakePayments) LastPaidUntil(context.Context, uuid.UUID) (*time.Time, error) { return nil, nil }

func (f *fakePayments) Insert(_ context.Context, p domain.Payment) (bool, error) {
	f.inserted = append(f.inserted, p)
	return true, nil
}

func (f *fakePayments) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (f *fakePayments) Access(context.Context, uuid.UUID) (ports.Access, error) { return f.access, nil }

type fakeUsers struct{ err error }

func (f *fakeUsers) UserID(context.Context, int64) (uuid.UUID, error) { return uuid.New(), f.err }

type fakeStars struct {
	ports.StarsGateway
	link    string
	err     error
	invoice contract.StarsInvoice
	calls   int
}

func (f *fakeStars) CreateInvoiceLink(_ context.Context, in contract.StarsInvoice) (string, error) {
	f.calls++
	f.invoice = in
	return f.link, f.err
}

func (f *fakeStars) CancelStarsRenewal(context.Context, int64, string) error {
	f.calls++
	return f.err
}

func (f *fakeStars) RefundStars(context.Context, int64, string) error {
	f.calls++
	return f.err
}

type fakeCards struct {
	ports.CardGateway
	link    string
	status  string
	payment ports.CardPayment
	err     error
	asked   []string
}

func (f *fakeCards) Create(context.Context, uuid.UUID) (string, error) { return f.link, f.err }

func (f *fakeCards) Payment(_ context.Context, id string) (ports.CardPayment, error) {
	f.asked = append(f.asked, id)
	return f.payment, f.err
}

func (f *fakeCards) Refund(context.Context, ports.CardPayment) (string, error) {
	return f.status, f.err
}

// sameUser keeps one user id per server, so that the limit has something to count.
type sameUser uuid.UUID

func (u sameUser) UserID(context.Context, int64) (uuid.UUID, error) { return uuid.UUID(u), nil }

type server struct {
	echo     *echo.Echo
	payments *fakePayments
	stars    *fakeStars
	cards    *fakeCards
	redis    *miniredis.Miniredis
	user     uuid.UUID
}

func newServer(t *testing.T, users ports.Users) *server {
	t.Helper()
	return newServerWithCards(t, users, &fakeCards{link: "https://yoomoney.ru/checkout"})
}

// newServerWithCards leaves card payments off when cards is nil.
func newServerWithCards(t *testing.T, users ports.Users, cards *fakeCards) *server {
	t.Helper()
	s := &server{
		cards: cards,
		echo:  echo.New(), payments: &fakePayments{}, redis: miniredis.RunT(t), user: uuid.New(),
		stars: &fakeStars{link: "https://t.me/$invoice"},
	}
	if users == nil {
		users = sameUser(s.user)
	}
	rdb := redis.NewClient(&redis.Options{Addr: s.redis.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	s.echo.HTTPErrorHandler = httpserver.ErrorHandler
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if c.Request().Header.Get(echo.HeaderAuthorization) != "" {
				ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 42})
				c.SetRequest(c.Request().WithContext(ctx))
			}
			return next(c)
		}
	}
	deps := HandlerDeps{
		Access:          query.NewAccessHandler(s.payments),
		Invoice:         command.NewCreateStarsInvoiceHandler(s.payments, quota.NewRedis(rdb), s.stars),
		Users:           users,
		SupportUsername: "review_support",
	}
	deps.Refund = command.NewRefundHandler(s.payments, s.stars, nil)
	if cards != nil {
		deps.Refund = command.NewRefundHandler(s.payments, s.stars, cards)
		deps.Checkout = command.NewCheckoutHandler(s.payments, quota.NewRedis(rdb), cards)
		deps.SyncCard = command.NewSyncCardPaymentHandler(cards, s.payments, s.payments)
	}
	Register(s.echo.Group("/v1"), NewHandler(deps), httpserver.AdminToken(adminToken), auth)
	return s
}

func (s *server) do(method, path string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if signedIn {
		req.Header.Set(echo.HeaderAuthorization, "Bearer x")
	}
	rec := httptest.NewRecorder()
	s.echo.ServeHTTP(rec, req)
	return rec
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("status %d body %s, want %d %s", rec.Code, rec.Body.String(), status, code)
	}
}

const (
	adminToken  = "0123456789abcdef0123456789abcdef"
	statusPath  = "/v1/billing/ultimate"
	invoicePath = "/v1/billing/ultimate/invoice"
)

func TestBillingNeedsUser(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	wantError(t, s.do(http.MethodPost, invoicePath, false), http.StatusUnauthorized, "UNAUTHORIZED")

	gone := newServer(t, &fakeUsers{err: contract.ErrNotFound})
	wantError(t, gone.do(http.MethodGet, statusPath, true), http.StatusUnauthorized, "UNAUTHORIZED")
	broken := newServer(t, &fakeUsers{err: errors.New("db down")})
	wantError(t, broken.do(http.MethodGet, statusPath, true), http.StatusInternalServerError, "INTERNAL")
}

func TestGuestSeesOnlyTheOffer(t *testing.T) {
	t.Parallel()
	s := newServer(t, &fakeUsers{err: errors.New("a guest is looked up")})
	until := time.Now().Add(time.Hour)
	s.payments.access = ports.Access{Active: true, Provider: contract.ProviderStars, PaidUntil: &until}
	rec := s.do(http.MethodGet, statusPath, false)
	want := `{"active":false,"paidUntil":null,"priceStars":50,"cardPrice":{"amount":9900,"currency":"RUB"},` +
		`"provider":null,"supportUrl":"https://t.me/review_support"}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestUltimateStatus(t *testing.T) {
	t.Parallel()
	s := newServerWithCards(t, nil, nil)
	check := func(want map[string]any) {
		t.Helper()
		rec := s.do(http.MethodGet, statusPath, true)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d headers %v", rec.Code, rec.Header())
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("body = %v", got)
		}
		for key, value := range want {
			if field, ok := got[key]; !ok || field != value {
				t.Errorf("%s = %v, want %v", key, field, value)
			}
		}
	}
	check(map[string]any{
		"active": false, "paidUntil": nil, "priceStars": 50.0, "cardPrice": nil, "provider": nil,
		"supportUrl": "https://t.me/review_support",
	})
	until := time.Date(2027, 1, 28, 15, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	s.payments.access = ports.Access{Active: true, Provider: contract.ProviderStars, PaidUntil: &until, StarsUntil: &until}
	check(map[string]any{
		"active": true, "paidUntil": "2027-01-28T12:00:00Z", "priceStars": 50.0, "cardPrice": nil, "provider": "stars",
		"supportUrl": "https://t.me/review_support",
	})
}

func TestCreateInvoice(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	rec := s.do(http.MethodPost, invoicePath, true)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"url":"https://t.me/$invoice"}` ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	in := s.stars.invoice
	if in.Title != "review-hub ultimate" || in.Price != 50 || in.Period != 30*24*time.Hour ||
		in.Description == "" || !strings.HasPrefix(in.Payload, "ultimate:") {
		t.Fatalf("invoice = %+v", in)
	}
	if ttl := s.redis.TTL("rl:billing:" + s.user.String()); ttl != time.Hour {
		t.Fatalf("limit window = %v", ttl)
	}
	for i := 2; i <= 10; i++ {
		if rec := s.do(http.MethodPost, invoicePath, true); rec.Code != http.StatusOK {
			t.Fatalf("link %d: status %d", i, rec.Code)
		}
	}
	if s.stars.invoice.Payload == in.Payload {
		t.Fatal("every link needs its own subscription id")
	}
	wantError(t, s.do(http.MethodPost, invoicePath, true), http.StatusTooManyRequests, "RATE_LIMITED")
	if s.stars.calls != 10 {
		t.Fatalf("gateway calls = %d", s.stars.calls)
	}
}

func TestCreateInvoiceWhilePaid(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	s.payments.access = ports.Access{Active: true, PaidUntil: new(time.Now().Add(time.Minute))}
	wantError(t, s.do(http.MethodPost, invoicePath, true), http.StatusConflict, "ALREADY_ACTIVE")
	if s.stars.calls != 0 {
		t.Fatal("gateway must not be called")
	}
	s.payments.access.PaidUntil = new(time.Now().Add(-time.Minute))
	if rec := s.do(http.MethodPost, invoicePath, true); rec.Code != http.StatusOK {
		t.Fatalf("extra day: status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestCreateInvoiceUnavailable(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	s.stars.err = errors.New("telegram secret detail")
	rec := s.do(http.MethodPost, invoicePath, true)
	wantError(t, rec, http.StatusServiceUnavailable, "UNAVAILABLE")
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Fatalf("body = %s", rec.Body.String())
	}

	s.stars.err = nil
	for _, link := range []string{"", "http://t.me/$x", "https://t.me.evil.example/$x", "tg://invoice?slug=x"} {
		s.stars.link = link
		wantError(t, s.do(http.MethodPost, invoicePath, true), http.StatusServiceUnavailable, "UNAVAILABLE")
	}

	s.stars.link = "https://t.me/$invoice"
	calls := s.stars.calls
	s.redis.Close()
	wantError(t, s.do(http.MethodPost, invoicePath, true), http.StatusServiceUnavailable, "UNAVAILABLE")
	if s.stars.calls != calls {
		t.Fatal("no link without the limit")
	}
}
