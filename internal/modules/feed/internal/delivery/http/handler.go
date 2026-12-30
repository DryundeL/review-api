package feedhttp

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/feed/contract"
	"review-api/internal/modules/feed/internal/application/ports"
	"review-api/internal/modules/feed/internal/application/query"
	gamificationcontract "review-api/internal/modules/gamification/contract"
	"review-api/internal/platform/i18n"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

type Handler struct {
	list  *query.ListFeedHandler
	users UserResolver
}

func NewHandler(list *query.ListFeedHandler, users UserResolver) *Handler {
	return &Handler{list: list, users: users}
}

// feedItemJSON: kind "review" carries mediaObject, rating and hasSpoilers; kind "list" carries list;
// kind "battle" carries battle, with the question as title.
type feedItemJSON struct {
	Kind          string           `json:"kind"`
	ID            string           `json:"id"`
	AuthorID      string           `json:"authorId"`
	Author        authorJSON       `json:"author"`
	MediaObject   *mediaObjectJSON `json:"mediaObject,omitempty"`
	Title         string           `json:"title"`
	Rating        *int16           `json:"rating,omitempty"`
	HasSpoilers   bool             `json:"hasSpoilers"`
	List          *listJSON        `json:"list,omitempty"`
	Battle        *battleJSON      `json:"battle,omitempty"`
	LikesCount    int64            `json:"likesCount"`
	DislikesCount int64            `json:"dislikesCount"`
	ViewsCount    int64            `json:"viewsCount"`
	CommentsCount int64            `json:"commentsCount"`
	ViewerIsLike  *bool            `json:"viewerIsLike,omitempty"`
}

type authorJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	PhotoURL    string `json:"photoUrl,omitempty"`
	IsFollowing bool   `json:"isFollowing"`
	AvatarFrame string `json:"avatarFrame,omitempty"`
	Backdrop    string `json:"backdrop,omitempty"`
	Nameplate   string `json:"nameplate,omitempty"`
	Badge       string `json:"badge,omitempty"`
}

type mediaObjectJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Type      string `json:"type,omitempty"`
	PosterURL string `json:"posterUrl,omitempty"`
}

type listJSON struct {
	TypeCode      string `json:"typeCode"`
	Format        string `json:"format"`
	CoverURL      string `json:"coverUrl,omitempty"`
	TemplateTitle string `json:"templateTitle"`
}

// battleJSON: votesCount of an option is sent to the author, to users who voted and, after the end, to everyone.
type battleJSON struct {
	VotesCount     int64              `json:"votesCount"`
	ViewerOptionID string             `json:"viewerOptionId,omitempty"`
	Options        []battleOptionJSON `json:"options"`
	EndsAt         string             `json:"endsAt,omitempty"`
	Ended          bool               `json:"ended"`
}

type battleOptionJSON struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	ImageURL        string `json:"imageUrl"`
	MediaObjectType string `json:"mediaObjectType,omitempty"`
	MediaObjectID   string `json:"mediaObjectId,omitempty"`
	VotesCount      *int64 `json:"votesCount,omitempty"`
}

type feedResponse struct {
	Items      []feedItemJSON `json:"items"`
	NextCursor *string        `json:"nextCursor"`
}

func (h *Handler) ListFeed(c echo.Context) error {
	mode := c.QueryParam("mode")
	viewerID, err := h.resolveViewer(c, mode == ports.ModeFollowing)
	if err != nil {
		return err
	}

	page, err := h.list.Handle(c.Request().Context(), query.ListInput{
		Sort:     c.QueryParam("sort"),
		Mode:     mode,
		Kind:     c.QueryParam("kind"),
		Type:     c.QueryParam("type"),
		Cursor:   c.QueryParam("cursor"),
		Limit:    parseLimit(c),
		ViewerID: viewerID,
	})
	if err != nil {
		return mapError(err)
	}

	locale := i18n.FromContext(c.Request().Context())
	items := make([]feedItemJSON, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, itemJSON(locale, item))
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	return c.JSON(http.StatusOK, feedResponse{Items: items, NextCursor: next})
}

// resolveViewer returns viewer id. required=true → 401 without auth.
func (h *Handler) resolveViewer(c echo.Context, required bool) (uuid.UUID, error) {
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil {
		if required {
			return uuid.Nil, httperr.Unauthorized("unauthorized")
		}
		return uuid.Nil, nil
	}
	userID, err := h.users.UserID(c.Request().Context(), id.TelegramID)
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	return userID, nil
}

func parseLimit(c echo.Context) int {
	raw := c.QueryParam("limit")
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func itemJSON(locale i18n.Locale, item ports.Item) feedItemJSON {
	out := feedItemJSON{
		Kind:     item.Kind,
		ID:       item.ID.String(),
		AuthorID: item.AuthorID.String(),
		Author: authorJSON{
			ID:          item.Author.ID.String(),
			Username:    item.Author.Username,
			PhotoURL:    item.Author.PhotoURL,
			IsFollowing: item.Author.IsFollowing,
			AvatarFrame: gamificationcontract.CosmeticURL(item.Author.AvatarFrame),
			Backdrop:    gamificationcontract.CosmeticURL(item.Author.Backdrop),
			Nameplate:   gamificationcontract.CosmeticURL(item.Author.Nameplate),
			Badge:       gamificationcontract.CosmeticURL(item.Author.Badge),
		},
		MediaObject:   mediaJSON(locale, item.MediaObject),
		Title:         item.Title,
		HasSpoilers:   item.HasSpoilers,
		LikesCount:    item.LikesCount,
		DislikesCount: item.DislikesCount,
		ViewsCount:    item.ViewsCount,
		CommentsCount: item.CommentsCount,
		ViewerIsLike:  item.ViewerIsLike,
	}
	switch item.Kind {
	case ports.ItemList:
		out.List = &listJSON{
			TypeCode: item.List.TypeCode, Format: item.List.Format,
			CoverURL: item.List.CoverURL, TemplateTitle: item.List.TemplateTitle,
		}
	case ports.ItemBattle:
		out.Battle = battleCard(item.Battle)
	default:
		rating := item.Rating
		out.Rating = &rating
	}
	return out
}

func battleCard(b ports.BattleRef) *battleJSON {
	out := &battleJSON{VotesCount: b.VotesCount, Ended: b.Ended, Options: make([]battleOptionJSON, 0, len(b.Options))}
	if b.ViewerOptionID != nil {
		out.ViewerOptionID = b.ViewerOptionID.String()
	}
	if b.EndsAt != nil {
		out.EndsAt = b.EndsAt.UTC().Format(time.RFC3339Nano)
	}
	for _, o := range b.Options {
		option := battleOptionJSON{ID: o.ID.String(), Title: o.Title, ImageURL: o.ImageURL, VotesCount: o.VotesCount}
		if o.MediaObjectID != uuid.Nil {
			option.MediaObjectType, option.MediaObjectID = o.MediaObjectType, o.MediaObjectID.String()
		}
		out.Options = append(out.Options, option)
	}
	return out
}

func mediaJSON(locale i18n.Locale, mo ports.MediaObjectRef) *mediaObjectJSON {
	if mo.ID == uuid.Nil {
		return nil
	}
	return &mediaObjectJSON{
		ID:        mo.ID.String(),
		Title:     i18n.Pick(locale, mo.Title, mo.OriginalTitle),
		Type:      mo.Type,
		PosterURL: mo.PosterURL,
	}
}

func mapError(err error) error {
	var field contract.FieldError
	switch {
	case errors.As(err, &field):
		return &httperr.Error{
			Status:  http.StatusUnprocessableEntity,
			Code:    "VALIDATION_ERROR",
			Message: "invalid feed query",
			Details: map[string]string{"field": field.Field},
		}
	case errors.Is(err, contract.ErrUnauthorized):
		return httperr.Unauthorized("unauthorized")
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid feed query")
	default:
		return err
	}
}
