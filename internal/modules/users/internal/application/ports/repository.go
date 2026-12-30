package ports

import (
	"context"

	"github.com/google/uuid"

	"review-api/internal/modules/users/internal/domain"
)

type UserRepository interface {
	Upsert(ctx context.Context, user domain.User) error
	EnsureSettings(ctx context.Context, telegramID int64, language string) error
	AllowNotifications(ctx context.Context, telegramID int64) (bool, error)
	AllowNotificationsByUserID(ctx context.Context, userID uuid.UUID) (bool, error)
	SetAllowNotifications(ctx context.Context, telegramID int64, allow bool) error
	GetSettings(ctx context.Context, userID uuid.UUID) (domain.Settings, error)
	UpdateSettings(ctx context.Context, userID uuid.UUID, patch domain.SettingsPatch) (domain.Settings, error)
}

type EmailRepository interface {
	SetEmail(ctx context.Context, telegramID int64, email string) error
	FindTelegramIDByEmail(ctx context.Context, email string) (int64, error)
}

// AvatarRepository keeps the custom avatar; uuid.Nil means none.
type AvatarRepository interface {
	// LockAvatar locks the user row and returns the current avatar. Call it inside a TX.
	LockAvatar(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	SetAvatar(ctx context.Context, userID, imageID uuid.UUID) error
}

// ProfileCard is a user row plus follow stats for profile screens.
type ProfileCard struct {
	NeedsOnboarding  bool
	HasCustomAvatar  bool
	FollowStatus     string
	IsProfilePrivate bool
	User             domain.User
	FollowersCount   int64
	FollowingCount   int64
	IsFollowing      bool
}

type ProfileReader interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (domain.User, error)
	FindByID(ctx context.Context, userID uuid.UUID) (domain.User, error)
	FindCardByID(ctx context.Context, userID, viewerID uuid.UUID) (ProfileCard, error)
	FindCardByTelegramID(ctx context.Context, telegramID int64, viewerID uuid.UUID) (ProfileCard, error)
}

// LanguageReader returns user_settings.language; ErrNotFound when the user has no settings row.
type LanguageReader interface {
	LanguageByTelegramID(ctx context.Context, telegramID int64) (string, error)
	LanguageByUserID(ctx context.Context, userID uuid.UUID) (string, error)
}
