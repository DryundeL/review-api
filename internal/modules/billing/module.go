package billing

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/application/query"
	billinghttp "review-api/internal/modules/billing/internal/delivery/http"
	"review-api/internal/modules/billing/internal/infrastructure/postgres"
	"review-api/internal/modules/billing/internal/infrastructure/quota"
	"review-api/internal/modules/billing/internal/infrastructure/yookassa"
	"review-api/internal/platform/transaction"
)

type Dependencies struct {
	Pool  *pgxpool.Pool
	Stars ports.StarsGateway
	// Redis, Admin, Auth and SupportUsername are needed only where RegisterHTTP is called.
	Redis           *redis.Client
	Admin           echo.MiddlewareFunc
	Auth            echo.MiddlewareFunc
	SupportUsername string
	// Without the keys card payments are off. MiniAppURL is where buyers return.
	YooKassaShopID, YooKassaSecretKey string
	MiniAppURL                        string
}

type Module struct {
	access       *query.AccessHandler
	invoice      *command.CreateStarsInvoiceHandler
	checkout     *command.CheckoutHandler        // nil when card payments are off
	syncCard     *command.SyncCardPaymentHandler // as checkout
	checkStars   *command.CheckStarsPaymentHandler
	recordStars  *command.RecordStarsPaymentHandler
	recordRefund *command.RecordStarsRefundHandler
	refund       *command.RefundHandler
	syncPayments *command.SyncPaymentsHandler
	users        ports.Users
	admin        echo.MiddlewareFunc
	auth         echo.MiddlewareFunc
	support      string
}

func New(deps Dependencies) *Module {
	repo := postgres.NewRepository(deps.Pool)
	limiter := quota.NewRedis(deps.Redis)
	tx := transaction.NewPgxManager(deps.Pool)
	m := &Module{
		access:       query.NewAccessHandler(repo),
		invoice:      command.NewCreateStarsInvoiceHandler(repo, limiter, deps.Stars),
		checkStars:   command.NewCheckStarsPaymentHandler(repo, repo),
		recordStars:  command.NewRecordStarsPaymentHandler(repo, repo, tx),
		recordRefund: command.NewRecordStarsRefundHandler(repo),
		users:        repo,
		admin:        deps.Admin,
		auth:         deps.Auth,
		support:      deps.SupportUsername,
	}
	var cards ports.CardGateway
	if deps.YooKassaShopID != "" {
		cards = yookassa.NewClient(deps.YooKassaShopID, deps.YooKassaSecretKey, deps.MiniAppURL)
		m.checkout = command.NewCheckoutHandler(repo, limiter, cards)
		m.syncCard = command.NewSyncCardPaymentHandler(cards, repo, tx)
	}
	m.refund = command.NewRefundHandler(repo, deps.Stars, cards)
	m.syncPayments = command.NewSyncPaymentsHandler(deps.Stars, cards, repo, repo, tx)
	return m
}

func (m *Module) Name() string { return "billing" }

// IsUltimate reports whether the user has an active subscription.
func (m *Module) IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error) {
	access, err := m.access.Handle(ctx, userID)
	return access.Active, err
}

// CheckStarsPayment answers a pre-checkout query; nil approves the payment. The payer needs a profile.
func (m *Module) CheckStarsPayment(ctx context.Context, q contract.StarsPreCheckout) error {
	return m.checkStars.Handle(ctx, q)
}

// RecordStarsPayment stores a successful payment once, however many times it is delivered.
func (m *Module) RecordStarsPayment(ctx context.Context, p contract.StarsPayment) (contract.StarsReceipt, error) {
	return m.recordStars.Handle(ctx, p)
}

// RecordStarsRefund ends the access given by a payment; contract.ErrNotFound for an unknown one.
func (m *Module) RecordStarsRefund(ctx context.Context, chargeID string) error {
	return m.recordRefund.Handle(ctx, chargeID)
}

// SyncPayments stores payments and refunds the providers know and we missed.
func (m *Module) SyncPayments(ctx context.Context) error {
	return m.syncPayments.Handle(ctx)
}

func (m *Module) RegisterHTTP(g *echo.Group) {
	billinghttp.Register(g, billinghttp.NewHandler(billinghttp.HandlerDeps{
		Access: m.access, Invoice: m.invoice, Checkout: m.checkout, SyncCard: m.syncCard,
		Refund: m.refund, Users: m.users, SupportUsername: m.support,
	}), m.admin, m.auth)
}
