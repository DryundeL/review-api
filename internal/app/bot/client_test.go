package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"review-api/internal/modules/billing/contract"
)

func TestClientGetUpdates(t *testing.T) {
	t.Parallel()
	const token = "123456:abcDEF_token-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+token+"/getUpdates" {
			t.Errorf("path = %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"allowed_updates":["message","callback_query","pre_checkout_query"]`) {
			t.Errorf("allowed_updates: %s", body)
		}
		if strings.Contains(string(body), `"offset"`) {
			t.Errorf("offset sent on first poll: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"ok": true,
			"result": [{
				"update_id": 7,
				"message": {
					"from": {"id": 42, "is_bot": false, "first_name": "Ann", "username": "ann", "language_code": "en", "is_premium": true},
					"chat": {"id": 42, "type": "private"},
					"text": "/start"
				}
			}]
		}`)
	}))
	t.Cleanup(srv.Close)

	client := NewClient(token)
	client.base = srv.URL
	updates, err := client.GetUpdates(context.Background(), 0)
	if err != nil {
		t.Fatalf("getUpdates: %v", err)
	}
	if len(updates) != 1 || updates[0].UpdateID != 7 || updates[0].Message.From.ID != 42 || !updates[0].Message.From.IsPremium {
		t.Fatalf("updates = %+v", updates)
	}
}

// Fields as in https://core.telegram.org/bots/api: Telegram does not document the message of a renewal,
// it is taken to differ from the first payment only in is_first_recurring.
func TestClientGetUpdatesPayments(t *testing.T) {
	t.Parallel()
	client, _, _ := starsClient(t, `{"ok":true,"result":[
		{"update_id":870000001,"pre_checkout_query":{
			"id":"4312345678901234567",
			"from":{"id":7000000042,"is_bot":false,"first_name":"Ann","username":"ann","language_code":"en"},
			"currency":"XTR","total_amount":50,
			"invoice_payload":"ultimate:6f9619ff-8b86-4011-b42d-00c04fc964ff"}},
		{"update_id":870000002,"message":{
			"message_id":101,
			"from":{"id":7000000042,"is_bot":false,"first_name":"Ann","username":"ann","language_code":"en"},
			"chat":{"id":7000000042,"first_name":"Ann","username":"ann","type":"private"},
			"date":1798545600,
			"successful_payment":{
				"currency":"XTR","total_amount":50,
				"invoice_payload":"ultimate:6f9619ff-8b86-4011-b42d-00c04fc964ff",
				"subscription_expiration_date":1801137600,"is_recurring":true,"is_first_recurring":true,
				"telegram_payment_charge_id":"stxFirst_1","provider_payment_charge_id":"7000000042_1"}}},
		{"update_id":870000003,"message":{
			"message_id":102,
			"from":{"id":7000000042,"is_bot":false,"first_name":"Ann","username":"ann","language_code":"en"},
			"chat":{"id":7000000042,"first_name":"Ann","username":"ann","type":"private"},
			"date":1801137600,
			"successful_payment":{
				"currency":"XTR","total_amount":50,
				"invoice_payload":"ultimate:6f9619ff-8b86-4011-b42d-00c04fc964ff",
				"subscription_expiration_date":1803729600,"is_recurring":true,
				"telegram_payment_charge_id":"stxRenewal_2","provider_payment_charge_id":"7000000042_2"}}}
	]}`)
	got, err := client.GetUpdates(context.Background(), 870000001)
	if err != nil {
		t.Fatal(err)
	}
	const payload = "ultimate:6f9619ff-8b86-4011-b42d-00c04fc964ff"
	from := &User{ID: 7000000042, FirstName: "Ann", Username: "ann", LanguageCode: "en"}
	chat := Chat{ID: 7000000042, Type: "private"}
	want := []Update{
		{UpdateID: 870000001, PreCheckoutQuery: &PreCheckoutQuery{
			ID: "4312345678901234567", From: from, Currency: "XTR", TotalAmount: 50, InvoicePayload: payload,
		}},
		{UpdateID: 870000002, Message: &Message{
			MessageID: 101, From: from, Chat: chat, Date: 1798545600,
			SuccessfulPayment: &SuccessfulPayment{
				Currency: "XTR", TotalAmount: 50, InvoicePayload: payload,
				SubscriptionExpirationDate: 1801137600, TelegramPaymentChargeID: "stxFirst_1",
			},
		}},
		{UpdateID: 870000003, Message: &Message{
			MessageID: 102, From: from, Chat: chat, Date: 1801137600,
			SuccessfulPayment: &SuccessfulPayment{
				Currency: "XTR", TotalAmount: 50, InvoicePayload: payload,
				SubscriptionExpirationDate: 1803729600, TelegramPaymentChargeID: "stxRenewal_2",
			},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.Marshal(got)
		t.Fatalf("updates = %s", gotJSON)
	}
}

func TestClientRedactsToken(t *testing.T) {
	t.Parallel()
	const token = "123456:abcDEF_token-1"
	client := NewClient(token)
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial %s", r.URL.String())
	})
	_, err := client.GetUpdates(context.Background(), 0)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("err = %v", err)
	}
}

func TestClientAPIError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
	}))
	t.Cleanup(srv.Close)

	client := NewClient("123456:abcDEF_token-1")
	client.base = srv.URL
	err := client.SendMessage(context.Background(), 42, "Профиль сохранён.", nil)
	var api *APIError
	if !errorAs(err, &api) || api.Code != 403 || api.Temporary() {
		t.Fatalf("err = %v", err)
	}
}

// starsClient answers every request with response and keeps the method and body of the last one.
func starsClient(t *testing.T, response string) (client *Client, method *string, body *map[string]any) {
	t.Helper()
	method, body = new(string), new(map[string]any)
	client = NewClient("123456:abcDEF_token-1")
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		*method = r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		*body = nil
		if err := json.NewDecoder(r.Body).Decode(body); err != nil {
			t.Errorf("request body: %v", err)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	return client, method, body
}

func TestCreateInvoiceLink(t *testing.T) {
	t.Parallel()
	client, method, body := starsClient(t, `{"ok":true,"result":"https://t.me/$abc"}`)
	link, err := client.CreateInvoiceLink(context.Background(), contract.StarsInvoice{
		Title: "review-hub ultimate", Description: "Text", Payload: "ultimate:1",
		Price: contract.PriceStars, Period: contract.Period,
	})
	if err != nil || link != "https://t.me/$abc" {
		t.Fatalf("link = %q, %v", link, err)
	}
	want := map[string]any{
		"title": "review-hub ultimate", "description": "Text", "payload": "ultimate:1",
		"provider_token": "", "currency": "XTR", "subscription_period": 2592000.0,
		"prices": []any{map[string]any{"label": "review-hub ultimate", "amount": 50.0}},
	}
	if *method != "createInvoiceLink" || !reflect.DeepEqual(*body, want) {
		t.Fatalf("%s %v", *method, *body)
	}
}

func TestRefundStars(t *testing.T) {
	t.Parallel()
	client, method, body := starsClient(t, `{"ok":true,"result":true}`)
	if err := client.RefundStars(context.Background(), 42, "c1"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"user_id": 42.0, "telegram_payment_charge_id": "c1"}
	if *method != "refundStarPayment" || !reflect.DeepEqual(*body, want) {
		t.Fatalf("%s %v", *method, *body)
	}
	client, _, _ = starsClient(t, `{"ok":false,"error_code":400,"description":"Bad Request: CHARGE_ALREADY_REFUNDED"}`)
	if err := client.RefundStars(context.Background(), 42, "c1"); !errors.Is(err, contract.ErrAlreadyRefunded) {
		t.Fatalf("already refunded: %v", err)
	}
	client, _, _ = starsClient(t, `{"ok":false,"error_code":400,"description":"Bad Request: CHARGE_NOT_FOUND"}`)
	var api *APIError
	if err := client.RefundStars(context.Background(), 42, "c1"); !errorAs(err, &api) {
		t.Fatalf("other rejection: %v", err)
	}
}

func TestCancelStarsRenewal(t *testing.T) {
	t.Parallel()
	client, method, body := starsClient(t, `{"ok":true,"result":true}`)
	if err := client.CancelStarsRenewal(context.Background(), 42, "c1"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"user_id": 42.0, "telegram_payment_charge_id": "c1", "is_canceled": true}
	if *method != "editUserStarSubscription" || !reflect.DeepEqual(*body, want) {
		t.Fatalf("%s %v", *method, *body)
	}
}

func TestStarTransactions(t *testing.T) {
	t.Parallel()
	client, method, body := starsClient(t, `{"ok":true,"result":{"transactions":[
		{"id":"c1","amount":50,"date":1798545600,"source":{"type":"user","transaction_type":"invoice_payment",
			"user":{"id":42,"first_name":"Ann"},"invoice_payload":"ultimate:1","subscription_period":2592000}},
		{"id":"g1","amount":10,"date":1798545600,"source":{"type":"user","transaction_type":"paid_media_payment","user":{"id":42}}},
		{"id":"f1","amount":10,"date":1798545600,"source":{"type":"fragment"}},
		{"id":"c1","amount":50,"date":1798545700,"receiver":{"type":"user","transaction_type":"invoice_payment",
			"user":{"id":42},"invoice_payload":"ultimate:1"}},
		{"id":"c2","amount":50,"date":1798545700,"source":{"type":"user","transaction_type":"invoice_payment",
			"user":{"id":42},"invoice_payload":"ultimate:1"}},
		{"id":"w1","amount":100,"date":1798545800,"receiver":{"type":"fragment"}},
		{"id":"c3","amount":50,"source":{"type":"user","transaction_type":"invoice_payment",
			"user":{"id":42},"invoice_payload":"ultimate:1","subscription_period":2592000}}
	]}}`)
	got, read, err := client.StarTransactions(context.Background(), 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	payment := contract.StarsPayment{
		ChargeID: "c1", Currency: "XTR", Payload: "ultimate:1", TelegramID: 42, Amount: 50,
		PaidAt: time.Unix(1798545600, 0), ExpiresAt: time.Unix(1798545600+2592000, 0),
	}
	refund := payment
	refund.PaidAt, refund.ExpiresAt = time.Unix(1798545700, 0), time.Time{}
	noPeriod := refund
	noPeriod.ChargeID = "c2"
	noDate := payment
	noDate.ChargeID, noDate.PaidAt, noDate.ExpiresAt = "c3", time.Time{}, time.Time{}
	want := []contract.StarTransaction{
		{StarsPayment: payment}, {StarsPayment: refund, Refund: true}, {StarsPayment: noPeriod}, {StarsPayment: noDate},
	}
	if !reflect.DeepEqual(got, want) || read != 7 {
		t.Fatalf("transactions = %+v, read = %d", got, read)
	}
	if *method != "getStarTransactions" || !reflect.DeepEqual(*body, map[string]any{"offset": 100.0, "limit": 100.0}) {
		t.Fatalf("%s %v", *method, *body)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func errorAs(err error, target **APIError) bool {
	api, ok := err.(*APIError)
	if !ok {
		return false
	}
	*target = api
	return true
}
