package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"review-api/internal/modules/billing/contract"
)

const (
	telegramAPIBase = "https://api.telegram.org"
	maxResponseSize = 1 << 20
	pollSeconds     = 25
)

// APIError is a Telegram Bot API rejection. Temporary is true for rate limits and 5xx.
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	if e.Description == "" {
		return fmt.Sprintf("telegram %s: code %d", e.Method, e.Code)
	}
	return fmt.Sprintf("telegram %s: code %d: %s", e.Method, e.Code, e.Description)
}

func (e *APIError) Temporary() bool {
	return e.Code == 429 || e.Code >= 500
}

type Client struct {
	token string
	base  string
	http  *http.Client
}

func NewClient(token string) *Client {
	return &Client{
		token: token,
		base:  telegramAPIBase,
		http: &http.Client{
			Timeout: 40 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type Update struct {
	UpdateID         int64             `json:"update_id"`
	Message          *Message          `json:"message"`
	CallbackQuery    *CallbackQuery    `json:"callback_query"`
	PreCheckoutQuery *PreCheckoutQuery `json:"pre_checkout_query"`
}

type PreCheckoutQuery struct {
	ID             string `json:"id"`
	From           *User  `json:"from"`
	Currency       string `json:"currency"`
	TotalAmount    int    `json:"total_amount"`
	InvoicePayload string `json:"invoice_payload"`
}

type SuccessfulPayment struct {
	Currency                   string `json:"currency"`
	TotalAmount                int    `json:"total_amount"`
	InvoicePayload             string `json:"invoice_payload"`
	SubscriptionExpirationDate int64  `json:"subscription_expiration_date"`
	TelegramPaymentChargeID    string `json:"telegram_payment_charge_id"`
}

type RefundedPayment struct {
	Currency                string `json:"currency"`
	TotalAmount             int    `json:"total_amount"`
	InvoicePayload          string `json:"invoice_payload"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    *User    `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Message struct {
	MessageID         int64              `json:"message_id"`
	From              *User              `json:"from"`
	Chat              Chat               `json:"chat"`
	Date              int64              `json:"date"`
	Text              string             `json:"text"`
	SuccessfulPayment *SuccessfulPayment `json:"successful_payment"`
	RefundedPayment   *RefundedPayment   `json:"refunded_payment"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type User struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	LanguageCode string `json:"language_code"`
	IsPremium    bool   `json:"is_premium"`
}

func (c *Client) GetUpdates(ctx context.Context, offset int64) ([]Update, error) {
	payload := map[string]any{
		"timeout":         pollSeconds,
		"allowed_updates": []string{"message", "callback_query", "pre_checkout_query"},
	}
	if offset > 0 {
		payload["offset"] = offset
	}
	var updates []Update
	if err := c.post(ctx, "getUpdates", payload, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

type botCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

func (c *Client) SetMyCommands(ctx context.Context, commands []botCommand) error {
	if len(commands) == 0 || len(commands) > 100 {
		return fmt.Errorf("telegram setMyCommands: invalid request")
	}
	return c.post(ctx, "setMyCommands", map[string]any{"commands": commands}, nil)
}

func (c *Client) SetChatMenuButton(ctx context.Context, chatID int64, text, appURL string) error {
	if text == "" || appURL == "" || utf8.RuneCountInString(text) > 16 {
		return fmt.Errorf("telegram setChatMenuButton: invalid request")
	}
	payload := map[string]any{
		"menu_button": map[string]any{
			"type":    "web_app",
			"text":    text,
			"web_app": webAppInfo{URL: appURL},
		},
	}
	// chat_id omitted → default menu button for all private chats (like BotFather /setmenubutton).
	if chatID > 0 {
		payload["chat_id"] = chatID
	}
	return c.post(ctx, "setChatMenuButton", payload, nil)
}

func (c *Client) EditMessage(ctx context.Context, chatID, messageID int64, text string) error {
	if chatID <= 0 || messageID <= 0 || text == "" {
		return fmt.Errorf("telegram editMessageText: invalid request")
	}
	return c.post(ctx, "editMessageText", map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       text,
		"reply_markup": map[string]any{
			"inline_keyboard": []any{},
		},
	}, nil)
}

func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	if id == "" || len(id) > 256 {
		return fmt.Errorf("telegram answerCallbackQuery: invalid request")
	}
	payload := map[string]any{"callback_query_id": id}
	if text != "" {
		if utf8.RuneCountInString(text) > 200 {
			text = string([]rune(text)[:200])
		}
		payload["text"] = text
	}
	return c.post(ctx, "answerCallbackQuery", payload, nil)
}

func validQueryID(id string) bool {
	return id != "" && len(id) <= 256
}

// AnswerPreCheckout approves the payment when refusal is empty; otherwise Telegram shows it to the payer.
func (c *Client) AnswerPreCheckout(ctx context.Context, id, refusal string) error {
	if !validQueryID(id) {
		return fmt.Errorf("telegram answerPreCheckoutQuery: invalid request")
	}
	payload := map[string]any{"pre_checkout_query_id": id, "ok": refusal == ""}
	if refusal != "" {
		payload["error_message"] = refusal
	}
	return c.post(ctx, "answerPreCheckoutQuery", payload, nil)
}

func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, markup any) error {
	if chatID <= 0 || text == "" {
		return fmt.Errorf("telegram sendMessage: invalid request")
	}
	payload := map[string]any{
		"chat_id": chatID,
		"text":    text,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return c.post(ctx, "sendMessage", payload, nil)
}

type starsPrice struct {
	Label  string `json:"label"`
	Amount int    `json:"amount"`
}

func (c *Client) CreateInvoiceLink(ctx context.Context, invoice contract.StarsInvoice) (string, error) {
	var link string
	err := c.post(ctx, "createInvoiceLink", map[string]any{
		"title":       invoice.Title,
		"description": invoice.Description,
		"payload":     invoice.Payload,
		// Stars need an empty token and exactly one price.
		"provider_token":      "",
		"currency":            contract.CurrencyStars,
		"prices":              []starsPrice{{Label: invoice.Title, Amount: invoice.Price}},
		"subscription_period": int64(invoice.Period / time.Second),
	}, &link)
	return link, err
}

// RefundStars returns contract.ErrAlreadyRefunded when the charge was refunded before.
func (c *Client) RefundStars(ctx context.Context, telegramID int64, chargeID string) error {
	err := c.post(ctx, "refundStarPayment", map[string]any{
		"user_id":                    telegramID,
		"telegram_payment_charge_id": chargeID,
	}, nil)
	var api *APIError
	if errors.As(err, &api) && strings.Contains(api.Description, "CHARGE_ALREADY_REFUNDED") {
		return contract.ErrAlreadyRefunded
	}
	return err
}

func (c *Client) CancelStarsRenewal(ctx context.Context, telegramID int64, chargeID string) error {
	return c.post(ctx, "editUserStarSubscription", map[string]any{
		"user_id":                    telegramID,
		"telegram_payment_charge_id": chargeID,
		"is_canceled":                true,
	}, nil)
}

type starTransaction struct {
	ID       string           `json:"id"`
	Amount   int              `json:"amount"`
	Date     int64            `json:"date"`
	Source   *transactionPeer `json:"source"`
	Receiver *transactionPeer `json:"receiver"`
}

type transactionPeer struct {
	Type            string `json:"type"`
	TransactionType string `json:"transaction_type"`
	User            *User  `json:"user"`
	InvoicePayload  string `json:"invoice_payload"`
	// SubscriptionPeriod is in seconds; absent for a payment that is not a subscription.
	SubscriptionPeriod int64 `json:"subscription_period"`
}

// StarTransactions returns invoice payments and refunds from one page of the bot's history,
// oldest first. Other transactions are left out; read counts them too.
func (c *Client) StarTransactions(ctx context.Context, offset, limit int) (found []contract.StarTransaction, read int, err error) {
	var page struct {
		Transactions []starTransaction `json:"transactions"`
	}
	if err := c.post(ctx, "getStarTransactions", map[string]any{"offset": offset, "limit": limit}, &page); err != nil {
		return nil, 0, err
	}
	found = make([]contract.StarTransaction, 0, len(page.Transactions))
	for _, t := range page.Transactions {
		peer, refund := t.Source, false
		if t.Receiver != nil {
			peer, refund = t.Receiver, true
		}
		if peer == nil || peer.Type != "user" || peer.User == nil ||
			(!refund && peer.TransactionType != "invoice_payment") {
			continue
		}
		payment := contract.StarsPayment{
			ChargeID: t.ID, Currency: contract.CurrencyStars, Payload: peer.InvoicePayload,
			TelegramID: peer.User.ID, Amount: t.Amount, PaidAt: unixTime(t.Date),
		}
		if t.Date > 0 && peer.SubscriptionPeriod > 0 {
			payment.ExpiresAt = unixTime(t.Date + peer.SubscriptionPeriod)
		}
		found = append(found, contract.StarTransaction{StarsPayment: payment, Refund: refund})
	}
	return found, len(page.Transactions), nil
}

func (c *Client) post(ctx context.Context, method string, payload any, result any) error {
	if !validToken(c.token) {
		return fmt.Errorf("telegram %s: invalid bot token", method)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("telegram %s: encode request", method)
	}
	endpoint := c.base + "/bot" + c.token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, redact(err, c.token))
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, redact(err, c.token))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("telegram %s: read response", method)
	}
	if len(raw) > maxResponseSize {
		return fmt.Errorf("telegram %s: response too large", method)
	}

	var envelope struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		if resp.StatusCode >= 400 {
			return &APIError{Method: method, Code: resp.StatusCode}
		}
		return fmt.Errorf("telegram %s: decode response", method)
	}
	if !envelope.OK {
		code := envelope.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return &APIError{
			Method:      method,
			Code:        code,
			Description: clip(redactString(envelope.Description, c.token), 180),
			RetryAfter:  time.Duration(envelope.Parameters.RetryAfter) * time.Second,
		}
	}
	if result == nil || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(envelope.Result, result); err != nil {
		return fmt.Errorf("telegram %s: decode result", method)
	}
	return nil
}

// unixTime is zero, not 1970, for a date Telegram did not send.
func unixTime(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

func validToken(token string) bool {
	parts := strings.Split(token, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			return false
		}
	}
	for _, r := range parts[1] {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func redact(err error, token string) error {
	if err == nil {
		return nil
	}
	return errors.New(redactString(err.Error(), token))
}

func redactString(value, token string) string {
	if token == "" {
		return value
	}
	return strings.ReplaceAll(value, token, "[redacted]")
}

func clip(value string, maxRunes int) string {
	if utf8.RuneCountInString(value) <= maxRunes {
		return value
	}
	return string([]rune(value)[:maxRunes])
}
