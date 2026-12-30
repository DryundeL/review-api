package users

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	authcontract "review-api/internal/modules/auth/contract"
	gamificationcontract "review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/users/contract"
	"review-api/internal/modules/users/internal/application/command"
	"review-api/internal/modules/users/internal/application/ports"
	"review-api/internal/modules/users/internal/application/query"
	usershttp "review-api/internal/modules/users/internal/delivery/http"
	"review-api/internal/modules/users/internal/domain"
	"review-api/internal/modules/users/internal/infrastructure/read"
	"review-api/internal/modules/users/internal/infrastructure/write"
	"review-api/internal/platform/authcode"
	"review-api/internal/platform/i18n"
	"review-api/internal/platform/transaction"
)

type CosmeticsLookup interface {
	Cosmetics(ctx context.Context, userID uuid.UUID) (gamificationcontract.Cosmetics, error)
}

type Dependencies struct {
	Pool        *pgxpool.Pool
	Auth        echo.MiddlewareFunc
	Redis       *redis.Client
	AuthSecret  string
	EmailSender command.EmailSender
}

type Module struct {
	content        *command.ContentPreferencesHandler
	ensure         *command.EnsureUserHandler
	profile        *query.GetProfileHandler
	profiles       ports.ProfileReader
	getSettings    *query.GetSettingsHandler
	updateSettings *command.UpdateSettingsHandler
	email          *command.EmailHandler
	avatar         *command.AvatarHandler
	emailRepo      ports.EmailRepository
	prefs          ports.UserRepository
	languages      ports.LanguageReader
	cosmetics      CosmeticsLookup
	auth           echo.MiddlewareFunc
}

func New(deps Dependencies) *Module {
	writeRepo := write.NewRepository(deps.Pool)
	readRepo := read.NewRepository(deps.Pool)
	codes := &challengeAdapter{store: authcode.New(deps.Redis, []byte(deps.AuthSecret), "users:email")}
	return &Module{
		content:        command.NewContentPreferencesHandler(writeRepo),
		ensure:         command.NewEnsureUserHandler(writeRepo, nil),
		profile:        query.NewGetProfileHandler(readRepo),
		getSettings:    query.NewGetSettingsHandler(writeRepo),
		updateSettings: command.NewUpdateSettingsHandler(writeRepo),
		email:          command.NewEmailHandler(writeRepo, codes, deps.EmailSender),
		avatar:         command.NewAvatarHandler(writeRepo, transaction.NewPgxManager(deps.Pool)),
		emailRepo:      writeRepo,
		prefs:          writeRepo,
		languages:      writeRepo,
		profiles:       readRepo,
		auth:           deps.Auth,
	}
}

func (m *Module) Name() string { return "users" }

func (m *Module) EnsureUser(ctx context.Context, profile contract.TelegramProfile) error {
	return m.ensure.Handle(ctx, profile)
}

func (m *Module) EnsureIdentity(ctx context.Context, id authcontract.TelegramIdentity) error {
	return m.EnsureUser(ctx, contract.TelegramProfile{
		TelegramID:   id.TelegramID,
		IsBot:        id.IsBot,
		FirstName:    id.FirstName,
		LastName:     id.LastName,
		Username:     id.Username,
		LanguageCode: id.LanguageCode,
		IsPremium:    id.IsPremium,
		PhotoURL:     id.PhotoURL,
	})
}

func (m *Module) UserID(ctx context.Context, telegramID int64) (uuid.UUID, error) {
	user, err := m.profile.Handle(ctx, telegramID)
	if err != nil {
		return uuid.Nil, err
	}
	return user.ID, nil
}

func (m *Module) UserRef(ctx context.Context, userID uuid.UUID) (contract.UserRef, error) {
	if m == nil || m.profiles == nil || userID == uuid.Nil {
		return contract.UserRef{}, contract.ErrNotFound
	}
	user, err := m.profiles.FindByID(ctx, userID)
	if err != nil {
		return contract.UserRef{}, err
	}
	return contract.UserRef{
		ID:         user.ID,
		TelegramID: user.TelegramID,
		Username:   user.Username,
		FirstName:  user.FirstName,
	}, nil
}

func (m *Module) AllowNotifications(ctx context.Context, telegramID int64) (bool, error) {
	if m == nil || m.prefs == nil {
		return false, contract.ErrNotFound
	}
	return m.prefs.AllowNotifications(ctx, telegramID)
}

func (m *Module) AllowNotificationsByUserID(ctx context.Context, userID uuid.UUID) (bool, error) {
	if m == nil || m.prefs == nil {
		return false, contract.ErrNotFound
	}
	return m.prefs.AllowNotificationsByUserID(ctx, userID)
}

func (m *Module) SetAllowNotifications(ctx context.Context, telegramID int64, allow bool) error {
	if m == nil || m.prefs == nil {
		return contract.ErrNotFound
	}
	return m.prefs.SetAllowNotifications(ctx, telegramID, allow)
}

func (m *Module) SetAuth(auth echo.MiddlewareFunc) {
	m.auth = auth
}

func (m *Module) FindTelegramIDByEmail(ctx context.Context, rawEmail string) (int64, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return 0, err
	}
	return m.emailRepo.FindTelegramIDByEmail(ctx, email)
}

func (m *Module) ResolveLoginEmail(ctx context.Context, rawEmail string) (string, int64, bool, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return "", 0, false, err
	}
	telegramID, err := m.emailRepo.FindTelegramIDByEmail(ctx, email)
	if errors.Is(err, contract.ErrNotFound) {
		return email, 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	return email, telegramID, true, nil
}

func (m *Module) SetCosmetics(c CosmeticsLookup) {
	m.cosmetics = c
}

// SetAvatarSources wires uploads and billing, which are created after users.
func (m *Module) SetAvatarSources(images command.ImageStore, ultimate command.UltimateLookup) {
	m.avatar.SetSources(images, ultimate)
}

func (m *Module) RegisterHTTP(g *echo.Group) {
	handler := usershttp.NewHandler(m.profile, m.getSettings, m.updateSettings, m, m.cosmetics)
	handler.SetEmailHandler(m.email)
	handler.SetAvatarHandler(m.avatar)
	handler.SetContentPreferences(m.content)
	usershttp.Register(g, handler, m.auth)
}

type challengeAdapter struct {
	store *authcode.Store
}

func (a *challengeAdapter) Issue(ctx context.Context, subject, email string) (string, error) {
	code, err := a.store.Issue(ctx, subject, email)
	if errors.Is(err, authcode.ErrCooldown) {
		return "", command.ErrCooldown
	}
	return code, err
}

func (a *challengeAdapter) Verify(ctx context.Context, subject, code string) (string, error) {
	return a.store.Verify(ctx, subject, code)
}

func (a *challengeAdapter) Cancel(ctx context.Context, subject string) {
	a.store.Cancel(ctx, subject)
}

// ProfileAccess protects profile subresources owned by other modules.
func (m *Module) ProfileAccess() echo.MiddlewareFunc {
	return usershttp.NewHandler(m.profile, nil, nil, m, nil).ProfileAccess
}

// LocaleMiddleware lets the language chosen in the app settings override Accept-Language when
// the request carries a valid bearer token. It never rejects a request: without a token, with an
// invalid one or on lookup errors the locale from i18n.Middleware stays.
func (m *Module) LocaleMiddleware(telegramID func(*http.Request) (int64, bool)) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if m == nil || m.languages == nil || telegramID == nil {
				return next(c)
			}
			id, ok := telegramID(c.Request())
			if !ok {
				return next(c)
			}
			ctx := c.Request().Context()
			language, err := m.languages.LanguageByTelegramID(ctx, id)
			if err != nil {
				return next(c)
			}
			c.SetRequest(c.Request().WithContext(i18n.WithLocale(ctx, i18n.FromLanguage(language))))
			return next(c)
		}
	}
}

// LocaleByUserID returns the user's app locale for out-of-request texts (Telegram pushes).
func (m *Module) LocaleByUserID(ctx context.Context, userID uuid.UUID) (i18n.Locale, error) {
	if m == nil || m.languages == nil {
		return i18n.Default, contract.ErrNotFound
	}
	language, err := m.languages.LanguageByUserID(ctx, userID)
	if err != nil {
		return i18n.Default, err
	}
	return i18n.FromLanguage(language), nil
}
