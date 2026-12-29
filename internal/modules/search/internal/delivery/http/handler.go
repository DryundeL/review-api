package searchhttp

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	gamificationcontract "review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/search/contract"
	"review-api/internal/modules/search/internal/application/ports"
	"review-api/internal/modules/search/internal/application/query"
	"review-api/internal/platform/i18n"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

type Handler struct {
	trends *query.TrendsHandler
	search *query.SearchHandler
	users  UserResolver
}

func NewHandler(trends *query.TrendsHandler, search *query.SearchHandler, users UserResolver) *Handler {
	return &Handler{trends: trends, search: search, users: users}
}

type mediaTrendJSON struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Type         string `json:"type"`
	PosterURL    string `json:"posterUrl,omitempty"`
	ReviewsCount int64  `json:"reviewsCount"`
}

type authorTrendJSON struct {
	ID             string `json:"id"`
	Username       string `json:"username"`
	FirstName      string `json:"firstName"`
	PhotoURL       string `json:"photoUrl,omitempty"`
	FollowersCount int64  `json:"followersCount"`
	IsFollowing    bool   `json:"isFollowing"`
	AvatarFrame    string `json:"avatarFrame,omitempty"`
	Nameplate      string `json:"nameplate,omitempty"`
	Badge          string `json:"badge,omitempty"`
}

type typeTrendJSON struct {
	Code         string `json:"code"`
	Label        string `json:"label"`
	ReviewsCount int64  `json:"reviewsCount"`
}

type userHitJSON struct {
	ID             string `json:"id"`
	Username       string `json:"username"`
	FirstName      string `json:"firstName"`
	PhotoURL       string `json:"photoUrl,omitempty"`
	FollowersCount int64  `json:"followersCount"`
	IsFollowing    bool   `json:"isFollowing"`
	AvatarFrame    string `json:"avatarFrame,omitempty"`
	Nameplate      string `json:"nameplate,omitempty"`
	Badge          string `json:"badge,omitempty"`
}

type mediaRefJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	PosterURL string `json:"posterUrl,omitempty"`
}

type reviewHitJSON struct {
	ID            string       `json:"id"`
	Title         string       `json:"title"`
	AuthorID      string       `json:"authorId"`
	Username      string       `json:"username"`
	PhotoURL      string       `json:"photoUrl,omitempty"`
	AvatarFrame   string       `json:"avatarFrame,omitempty"`
	Backdrop      string       `json:"backdrop,omitempty"`
	Nameplate     string       `json:"nameplate,omitempty"`
	Badge         string       `json:"badge,omitempty"`
	MediaObject   mediaRefJSON `json:"mediaObject"`
	Rating        int16        `json:"rating"`
	LikesCount    int64        `json:"likesCount"`
	ViewsCount    int64        `json:"viewsCount"`
	CommentsCount int64        `json:"commentsCount"`
}

type mediaHitJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	PosterURL string `json:"posterUrl,omitempty"`
}

func (h *Handler) Trends(c echo.Context) error {
	viewerID, err := h.resolveViewer(c)
	if err != nil {
		return err
	}
	result, err := h.trends.Handle(c.Request().Context(), query.TrendsInput{
		Tab:      c.QueryParam("tab"),
		Limit:    parseLimit(c),
		ViewerID: viewerID,
	})
	if err != nil {
		return mapError(err)
	}

	switch result.Tab {
	case ports.TabAuthors:
		items := make([]authorTrendJSON, 0, len(result.Authors))
		for _, a := range result.Authors {
			items = append(items, authorTrendJSON{
				ID: a.ID.String(), Username: a.Username, FirstName: a.FirstName,
				PhotoURL: a.PhotoURL, FollowersCount: a.FollowersCount, IsFollowing: a.IsFollowing,
				AvatarFrame: gamificationcontract.CosmeticURL(a.AvatarFrame),
				Nameplate:   gamificationcontract.CosmeticURL(a.Nameplate),
				Badge:       gamificationcontract.CosmeticURL(a.Badge),
			})
		}
		return c.JSON(http.StatusOK, map[string]any{"tab": result.Tab, "items": items})
	case ports.TabTypes:
		locale := i18n.FromContext(c.Request().Context())
		items := make([]typeTrendJSON, 0, len(result.Types))
		for _, t := range result.Types {
			label := i18n.Pick(locale, t.Label, t.LabelEn)
			items = append(items, typeTrendJSON{Code: t.Code, Label: label, ReviewsCount: t.ReviewsCount})
		}
		return c.JSON(http.StatusOK, map[string]any{"tab": result.Tab, "items": items})
	default:
		locale := i18n.FromContext(c.Request().Context())
		items := make([]mediaTrendJSON, 0, len(result.Media))
		for _, m := range result.Media {
			items = append(items, mediaTrendToJSON(locale, m))
		}
		return c.JSON(http.StatusOK, map[string]any{"tab": result.Tab, "items": items})
	}
}

func (h *Handler) Search(c echo.Context) error {
	viewerID, err := h.resolveViewer(c)
	if err != nil {
		return err
	}
	result, err := h.search.Handle(c.Request().Context(), query.SearchInput{
		Q:        c.QueryParam("q"),
		Limit:    parseLimit(c),
		ViewerID: viewerID,
	})
	if err != nil {
		return mapError(err)
	}

	locale := i18n.FromContext(c.Request().Context())
	users := make([]userHitJSON, 0, len(result.Users))
	for _, u := range result.Users {
		users = append(users, userHitJSON{
			ID: u.ID.String(), Username: u.Username, FirstName: u.FirstName,
			PhotoURL: u.PhotoURL, FollowersCount: u.FollowersCount, IsFollowing: u.IsFollowing,
			AvatarFrame: gamificationcontract.CosmeticURL(u.AvatarFrame),
			Nameplate:   gamificationcontract.CosmeticURL(u.Nameplate),
			Badge:       gamificationcontract.CosmeticURL(u.Badge),
		})
	}
	reviews := make([]reviewHitJSON, 0, len(result.Reviews))
	for _, r := range result.Reviews {
		reviews = append(reviews, reviewHitJSON{
			ID: r.ID.String(), Title: r.Title, AuthorID: r.AuthorID.String(), Username: r.Username,
			PhotoURL:    r.PhotoURL,
			AvatarFrame: gamificationcontract.CosmeticURL(r.AvatarFrame),
			Backdrop:    gamificationcontract.CosmeticURL(r.Backdrop),
			Nameplate:   gamificationcontract.CosmeticURL(r.Nameplate),
			Badge:       gamificationcontract.CosmeticURL(r.Badge),
			MediaObject: mediaRefToJSON(locale, r.MediaObject),
			Rating:      r.Rating, LikesCount: r.LikesCount, ViewsCount: r.ViewsCount,
			CommentsCount: r.CommentsCount,
		})
	}
	media := make([]mediaHitJSON, 0, len(result.Media))
	for _, m := range result.Media {
		media = append(media, mediaHitToJSON(locale, m))
	}
	return c.JSON(http.StatusOK, map[string]any{
		"users": users, "reviews": reviews, "mediaObjects": media,
	})
}

func (h *Handler) resolveViewer(c echo.Context) (uuid.UUID, error) {
	if c.Request().Header.Get(echo.HeaderAuthorization) == "" {
		return uuid.Nil, nil
	}
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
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

func mapError(err error) error {
	var field contract.FieldError
	switch {
	case errors.As(err, &field):
		return &httperr.Error{
			Status:  http.StatusUnprocessableEntity,
			Code:    "VALIDATION_ERROR",
			Message: "invalid search query",
			Details: map[string]string{"field": field.Field},
		}
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid search query")
	default:
		return err
	}
}

func mediaTrendToJSON(locale i18n.Locale, m ports.MediaTrend) mediaTrendJSON {
	return mediaTrendJSON{
		ID: m.ID.String(), Title: i18n.Pick(locale, m.Title, m.OriginalTitle), Type: m.Type,
		PosterURL: m.PosterURL, ReviewsCount: m.ReviewsCount,
	}
}

func mediaRefToJSON(locale i18n.Locale, m ports.MediaRef) mediaRefJSON {
	return mediaRefJSON{
		ID: m.ID.String(), Title: i18n.Pick(locale, m.Title, m.OriginalTitle),
		Type: m.Type, PosterURL: m.PosterURL,
	}
}

func mediaHitToJSON(locale i18n.Locale, m ports.MediaHit) mediaHitJSON {
	return mediaHitJSON{
		ID: m.ID.String(), Title: i18n.Pick(locale, m.Title, m.OriginalTitle),
		Type: m.Type, PosterURL: m.PosterURL,
	}
}
