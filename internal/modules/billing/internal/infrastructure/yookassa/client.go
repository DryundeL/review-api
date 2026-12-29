// Package yookassa is a client of the YooKassa API v3.
package yookassa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

const (
	apiBase         = "https://api.yookassa.ru/v3"
	requestTimeout  = 10 * time.Second
	maxResponseSize = 1 << 20

	// Buyers see it on the payment page.
	description = "review-hub ultimate, 30 days"

	pageSize = 100
	maxPages = 100
)

type Client struct {
	shopID, secretKey string
	returnURL         string
	base              string
	http              *http.Client
}

// NewClient sends buyers back to /ultimate of the app. The configuration makes sure that miniAppURL is valid.
func NewClient(shopID, secretKey, miniAppURL string) *Client {
	return &Client{
		shopID:    shopID,
		secretKey: secretKey,
		returnURL: returnURL(miniAppURL),
		base:      apiBase,
		http: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func returnURL(miniAppURL string) string {
	u, err := url.Parse(strings.TrimSpace(miniAppURL))
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/ultimate"
}

type money struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type metadata struct {
	UserID string `json:"user_id"`
}

type createRequest struct {
	Amount       money               `json:"amount"`
	Description  string              `json:"description"`
	Capture      bool                `json:"capture"`
	Confirmation confirmationRequest `json:"confirmation"`
	Metadata     metadata            `json:"metadata"`
}

type confirmationRequest struct {
	Type      string `json:"type"`
	ReturnURL string `json:"return_url"`
}

type refundRequest struct {
	PaymentID string `json:"payment_id"`
	Amount    money  `json:"amount"`
}

type payment struct {
	ID             string    `json:"id"`
	Status         string    `json:"status"`
	Amount         money     `json:"amount"`
	RefundedAmount *money    `json:"refunded_amount"`
	CapturedAt     time.Time `json:"captured_at"`
	Metadata       metadata  `json:"metadata"`
}

func (c *Client) Create(ctx context.Context, userID uuid.UUID) (string, error) {
	var created struct {
		Confirmation struct {
			URL string `json:"confirmation_url"`
		} `json:"confirmation"`
	}
	err := c.do(ctx, http.MethodPost, "/payments", uuid.NewString(), createRequest{
		Amount:       money{Value: formatKopecks(contract.PriceCard), Currency: contract.CurrencyRUB},
		Description:  description,
		Capture:      true,
		Confirmation: confirmationRequest{Type: "redirect", ReturnURL: c.returnURL},
		Metadata:     metadata{UserID: userID.String()},
	}, &created)
	if err != nil {
		return "", err
	}
	link, err := url.Parse(created.Confirmation.URL)
	if err != nil || link.Scheme != "https" || link.Host == "" {
		return "", errors.New("yookassa: unexpected confirmation url")
	}
	return created.Confirmation.URL, nil
}

func (c *Client) Payment(ctx context.Context, id string) (ports.CardPayment, error) {
	var p payment
	if err := c.do(ctx, http.MethodGet, "/payments/"+url.PathEscape(id), "", nil, &p); err != nil {
		return ports.CardPayment{}, err
	}
	if p.ID != id {
		return ports.CardPayment{}, errors.New("yookassa: answer about another payment")
	}
	return cardPayment(p)
}

func (c *Client) Refund(ctx context.Context, p ports.CardPayment) (string, error) {
	var refund struct {
		Status string `json:"status"`
	}
	err := c.do(ctx, http.MethodPost, "/refunds", "refund:"+p.ID, refundRequest{
		PaymentID: p.ID,
		Amount:    money{Value: formatKopecks(p.Amount - p.Refunded), Currency: p.Currency},
	}, &refund)
	return refund.Status, err
}

func (c *Client) Succeeded(ctx context.Context, since time.Time) ([]string, error) {
	query := url.Values{
		"status":          {"succeeded"},
		"captured_at.gte": {since.UTC().Format(time.RFC3339)},
		"limit":           {strconv.Itoa(pageSize)},
	}
	var ids []string
	for range maxPages {
		var page struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := c.do(ctx, http.MethodGet, "/payments?"+query.Encode(), "", nil, &page); err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if !domain.IsCardPaymentID(item.ID) {
				return nil, errors.New("yookassa: payment without a valid id in the list")
			}
			ids = append(ids, item.ID)
		}
		if page.NextCursor == "" {
			// YooKassa lists the newest first.
			slices.Reverse(ids)
			return ids, nil
		}
		query.Set("cursor", page.NextCursor)
	}
	return nil, errors.New("yookassa: too many pages of payments")
}

// do keeps the text of a refusal out of the error: YooKassa may repeat the credentials in it.
func (c *Client) do(ctx context.Context, method, path, idempotenceKey string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("yookassa: encode request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return fmt.Errorf("yookassa: build request: %w", err)
	}
	req.SetBasicAuth(c.shopID, c.secretKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotence-Key", idempotenceKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("yookassa: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return contract.ErrNotFound
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("yookassa: status %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("yookassa: read answer: %w", err)
	}
	if len(raw) > maxResponseSize {
		return errors.New("yookassa: answer is too large")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("yookassa: unexpected answer")
	}
	return nil
}

func cardPayment(p payment) (ports.CardPayment, error) {
	amount, err := parseKopecks(p.Amount.Value)
	if err != nil {
		return ports.CardPayment{}, err
	}
	refunded := 0
	if p.RefundedAmount != nil {
		if refunded, err = parseKopecks(p.RefundedAmount.Value); err != nil {
			return ports.CardPayment{}, err
		}
	}
	// A payment made outside checkout has no user id of ours.
	userID, err := uuid.Parse(p.Metadata.UserID)
	if err != nil {
		userID = uuid.Nil
	}
	return ports.CardPayment{
		ID: p.ID, Status: p.Status, Currency: p.Amount.Currency, Amount: amount, Refunded: refunded,
		UserID: userID, PaidAt: p.CapturedAt,
	}, nil
}

// Seven digits before the dot keep kopecks within the INT column.
var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})\.([0-9]{2})$`)

func parseKopecks(value string) (int, error) {
	m := amountPattern.FindStringSubmatch(value)
	if m == nil {
		return 0, errors.New("yookassa: unexpected amount")
	}
	return strconv.Atoi(m[1] + m[2])
}

func formatKopecks(amount int) string {
	return fmt.Sprintf("%d.%02d", amount/100, amount%100)
}
