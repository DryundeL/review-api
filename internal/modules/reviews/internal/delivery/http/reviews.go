package reviewshttp

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	"review-api/internal/http/visitor"
	authcontract "review-api/internal/modules/auth/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
	gamificationcontract "review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/i18n"
)

// maxWriteBodyBytes caps editor requests: 50 000 text characters say nothing about markup size.
// KiB, because plain K means 1000 bytes and the app checks 640 * 1024.
const maxWriteBodyBytes = "640KiB"

// Only editable fields are bound; author, status and counters never come from the client.
type createReviewBody struct {
	MediaObjectType string `json:"mediaObjectType"`
	MediaObjectID   string `json:"mediaObjectId"`
	Title           string `json:"title"`
	Rating          *int16 `json:"rating"`
	Body            string `json:"body"`
}

type saveDraftBody struct {
	Title    string `json:"title"`
	Rating   *int16 `json:"rating"`
	Body     string `json:"body"`
	Revision int64  `json:"revision"`
	// PhotosShown is sent by apps that can show photos in the editor.
	PhotosShown bool `json:"photosShown"`
}

type publishBody struct {
	Revision int64 `json:"revision"`
}

type editorJSON struct {
	ID                    string           `json:"id"`
	MediaObject           *mediaObjectJSON `json:"mediaObject,omitempty"`
	Status                string           `json:"status"`
	Title                 string           `json:"title"`
	Rating                *int16           `json:"rating"`
	Body                  string           `json:"body"`
	Revision              int64            `json:"revision"`
	HasUnpublishedChanges bool             `json:"hasUnpublishedChanges"`
	PublishedAt           *string          `json:"publishedAt,omitempty"`
}

type voteBody struct {
	IsLike bool `json:"isLike"`
}

type reportBody struct {
	ReasonCode string `json:"reasonCode"`
}

type reportJSON struct {
	ID         string `json:"id"`
	ReviewID   string `json:"reviewId"`
	ReasonCode string `json:"reasonCode"`
	CreatedAt  string `json:"createdAt"`
}

type reasonJSON struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type reasonsListResponse struct {
	Items []reasonJSON `json:"items"`
}

type reviewJSON struct {
	ID          string           `json:"id"`
	AuthorID    string           `json:"authorId"`
	Author      *authorJSON      `json:"author,omitempty"`
	MediaObject *mediaObjectJSON `json:"mediaObject,omitempty"`
	Title       string           `json:"title"`
	Rating      *int16           `json:"rating"`
	Status      string           `json:"status,omitempty"`
	Body        string           `json:"body,omitempty"`
	HasSpoilers bool             `json:"hasSpoilers"`
	// Only in the author's own list.
	HasUnpublishedChanges bool  `json:"hasUnpublishedChanges,omitempty"`
	LikesCount            int64 `json:"likesCount"`
	DislikesCount         int64 `json:"dislikesCount"`
	ViewsCount            int64 `json:"viewsCount"`
	CommentsCount         int64 `json:"commentsCount"`
	ViewerIsLike          *bool `json:"viewerIsLike,omitempty"`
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

type reviewsListResponse struct {
	Items []reviewJSON `json:"items"`
}

func (h *Handler) GetOwnReview(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	media, err := queryMediaKey(c)
	if err != nil {
		return mapReviewError(err)
	}
	item, err := h.editorReview.ByMedia(c.Request().Context(), userID, media)
	if err != nil {
		return mapReviewError(err)
	}
	return c.JSON(http.StatusOK, editorResponse(item, requestLocale(c)))
}

func (h *Handler) CreateReview(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	var body createReviewBody
	if err := c.Bind(&body); err != nil {
		return bindError(err)
	}
	media, err := parseMediaKey(body.MediaObjectType, body.MediaObjectID)
	if err != nil {
		return mapReviewError(err)
	}
	draft := domain.Draft{Title: body.Title, Rating: body.Rating, Body: body.Body}
	item, created, err := h.createReview.Handle(c.Request().Context(), userID, media, draft)
	if err != nil {
		return mapReviewError(err)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return c.JSON(status, editorResponse(item, requestLocale(c)))
}

func (h *Handler) SaveReviewDraft(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	var body saveDraftBody
	if err := c.Bind(&body); err != nil {
		return bindError(err)
	}
	draft := domain.Draft{Title: body.Title, Rating: body.Rating, Body: body.Body, PhotosShown: body.PhotosShown}
	item, err := h.saveDraft.Handle(c.Request().Context(), id, userID, body.Revision, draft)
	if errors.Is(err, contract.ErrOutdatedClient) {
		return outdatedClientError(requestLocale(c))
	}
	if err != nil {
		return mapReviewError(err)
	}
	return c.JSON(http.StatusOK, editorResponse(item, requestLocale(c)))
}

func (h *Handler) PublishReview(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	var body publishBody
	if err := c.Bind(&body); err != nil {
		return bindError(err)
	}
	item, err := h.publishReview.Handle(c.Request().Context(), id, userID, body.Revision)
	if err != nil {
		return mapReviewError(err)
	}
	return c.JSON(http.StatusOK, editorResponse(item, requestLocale(c)))
}

// bindError keeps the 413 from the body limit instead of masking it as 400.
func bindError(err error) error {
	var he *echo.HTTPError
	if errors.As(err, &he) && he.Code == http.StatusRequestEntityTooLarge {
		return err
	}
	return httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
}

func (h *Handler) GetReview(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	viewerID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	item, err := h.getReview.Handle(c.Request().Context(), id, viewerID)
	if err != nil {
		return mapReviewError(err)
	}
	resp := reviewResponse(item, requestLocale(c))
	resp.Status = ""
	return c.JSON(http.StatusOK, resp)
}

func (h *Handler) ListReviews(c echo.Context) error {
	media, err := queryMediaKey(c)
	if err != nil {
		return mapReviewError(err)
	}
	viewerID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	items, err := h.listReviews.Handle(c.Request().Context(), media, viewerID, parseLimit(c))
	if err != nil {
		return mapReviewError(err)
	}
	return c.JSON(http.StatusOK, reviewsListResponse{Items: reviewsResponse(items, requestLocale(c))})
}

func (h *Handler) ListMyReviews(c echo.Context) error {
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	items, err := h.listReviews.ByAuthor(c.Request().Context(), userID, userID, false, parseLimit(c))
	if err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, reviewsListResponse{Items: reviewsResponse(items, requestLocale(c))})
}

func (h *Handler) ListUserReviews(c echo.Context) error {
	authorID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return mapReviewError(contract.FieldError{Field: "authorId"})
	}
	viewerID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	items, err := h.listReviews.ByAuthor(c.Request().Context(), authorID, viewerID, true, parseLimit(c))
	if err != nil {
		return mapReviewError(err)
	}
	return c.JSON(http.StatusOK, reviewsListResponse{Items: reviewsResponse(items, requestLocale(c))})
}

func (h *Handler) DeleteReview(c echo.Context) error {
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	if err := h.deleteReview.Handle(c.Request().Context(), id, userID); err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.NoContent(http.StatusNoContent)
}

func (h *Handler) VoteReview(c echo.Context) error {
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	var body voteBody
	if err := c.Bind(&body); err != nil {
		return httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	}
	if err := h.voteReview.Handle(c.Request().Context(), id, userID, body.IsLike); err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.NoContent(http.StatusNoContent)
}

// ViewReview counts a view: by user for signed-in requests, by X-Visitor-Id for guests.
func (h *Handler) ViewReview(c echo.Context) error {
	userID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	if userID != uuid.Nil {
		err = h.viewReview.Handle(c.Request().Context(), id, userID)
	} else {
		visitorID, verr := visitor.ID(c)
		if verr != nil {
			return verr
		}
		err = h.viewReview.HandleGuest(c.Request().Context(), id, visitorID)
	}
	if err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.NoContent(http.StatusNoContent)
}

func (h *Handler) ListReportReasons(c echo.Context) error {
	items, err := h.listReasons.Handle(c.Request().Context())
	if err != nil {
		return mapReviewError(err)
	}
	locale := i18n.FromContext(c.Request().Context())
	out := make([]reasonJSON, 0, len(items))
	for _, item := range items {
		out = append(out, reasonJSON{Code: item.Code, Label: i18n.Pick(locale, item.Label, item.LabelEn)})
	}
	return c.JSON(http.StatusOK, reasonsListResponse{Items: out})
}

func (h *Handler) CreateReport(c echo.Context) error {
	userID, err := h.resolveUser(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	}
	var body reportBody
	if err := c.Bind(&body); err != nil {
		return httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	}
	item, err := h.createReport.Handle(c.Request().Context(), id, userID, body.ReasonCode)
	if err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusCreated, reportJSON{
		ID:         item.ID.String(),
		ReviewID:   item.ReviewID.String(),
		ReasonCode: item.ReasonCode,
		CreatedAt:  item.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
}

func (h *Handler) resolveUser(c echo.Context) (uuid.UUID, error) {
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

// optionalUser returns viewer id when Bearer is present; uuid.Nil without auth.
func (h *Handler) optionalUser(c echo.Context) (uuid.UUID, error) {
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil {
		return uuid.Nil, nil
	}
	userID, err := h.users.UserID(c.Request().Context(), id.TelegramID)
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	return userID, nil
}

// parseMediaKey turns client input into a catalog key; the catalog error keeps its fixed field token.
func parseMediaKey(typeCode, id string) (catalogcontract.Key, error) {
	key, err := catalogcontract.ParseKey(typeCode, id)
	var field catalogcontract.FieldError
	if errors.As(err, &field) {
		return catalogcontract.Key{}, contract.FieldError{Field: field.Field}
	}
	if err != nil {
		return catalogcontract.Key{}, contract.ErrInvalid
	}
	return key, nil
}

func queryMediaKey(c echo.Context) (catalogcontract.Key, error) {
	return parseMediaKey(c.QueryParam("mediaObjectType"), c.QueryParam("mediaObjectId"))
}

func requestLocale(c echo.Context) i18n.Locale {
	return i18n.FromContext(c.Request().Context())
}

func parseLimit(c echo.Context) int {
	raw := c.QueryParam("limit")
	if raw == "" {
		return 20
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 20
	}
	return n
}

func reviewsResponse(items []ports.Review, locale i18n.Locale) []reviewJSON {
	out := make([]reviewJSON, 0, len(items))
	for _, item := range items {
		out = append(out, reviewListItem(item, locale))
	}
	return out
}

func reviewListItem(item ports.Review, locale i18n.Locale) reviewJSON {
	return reviewJSON{
		ID:            item.ID.String(),
		AuthorID:      item.AuthorID.String(),
		Author:        authorResponse(item.Author),
		MediaObject:   mediaObjectResponse(item.MediaObject, locale),
		Title:         item.Title,
		Rating:        item.Rating,
		Status:        item.Status,
		HasSpoilers:   item.HasSpoilers,
		LikesCount:    item.LikesCount,
		DislikesCount: item.DislikesCount,
		ViewsCount:    item.ViewsCount,
		CommentsCount: item.CommentsCount,
		ViewerIsLike:  item.ViewerIsLike,

		HasUnpublishedChanges: item.HasUnpublishedChanges,
	}
}

func reviewResponse(item ports.Review, locale i18n.Locale) reviewJSON {
	return reviewJSON{
		ID:            item.ID.String(),
		AuthorID:      item.AuthorID.String(),
		Author:        authorResponse(item.Author),
		MediaObject:   mediaObjectResponse(item.MediaObject, locale),
		Title:         item.Title,
		Rating:        item.Rating,
		Status:        item.Status,
		Body:          item.Body,
		HasSpoilers:   item.HasSpoilers,
		LikesCount:    item.LikesCount,
		DislikesCount: item.DislikesCount,
		ViewsCount:    item.ViewsCount,
		CommentsCount: item.CommentsCount,
		ViewerIsLike:  item.ViewerIsLike,
	}
}

func editorResponse(item ports.EditorReview, locale i18n.Locale) editorJSON {
	out := editorJSON{
		ID:                    item.ID.String(),
		MediaObject:           mediaObjectResponse(item.MediaObject, locale),
		Status:                item.Status,
		Title:                 item.Title,
		Rating:                item.Rating,
		Body:                  item.Body,
		Revision:              item.Revision,
		HasUnpublishedChanges: item.HasUnpublishedChanges,
	}
	if item.PublishedAt != nil {
		at := item.PublishedAt.UTC().Format(time.RFC3339Nano)
		out.PublishedAt = &at
	}
	return out
}

func authorResponse(a ports.AuthorRef) *authorJSON {
	if a.ID == uuid.Nil {
		return nil
	}
	return &authorJSON{
		ID:          a.ID.String(),
		Username:    a.Username,
		PhotoURL:    a.PhotoURL,
		IsFollowing: a.IsFollowing,
		AvatarFrame: gamificationcontract.CosmeticURL(a.AvatarFrame),
		Backdrop:    gamificationcontract.CosmeticURL(a.Backdrop),
		Nameplate:   gamificationcontract.CosmeticURL(a.Nameplate),
		Badge:       gamificationcontract.CosmeticURL(a.Badge),
	}
}

func mediaObjectResponse(mo ports.MediaObjectRef, locale i18n.Locale) *mediaObjectJSON {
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

// outdatedClientError names no field: only then old apps show the message as it is.
func outdatedClientError(locale i18n.Locale) error {
	return httperr.New(http.StatusUnprocessableEntity, "CLIENT_OUTDATED", i18n.Pick(locale,
		"Обновите страницу: в обзоре есть фото, а сайт открыт в старой версии.",
		"Reload the page: this review has photos, but the site is open in an old version."))
}

func mapReviewError(err error) error {
	var field contract.FieldError
	switch {
	case errors.As(err, &field):
		details := map[string]string{"field": field.Field}
		if field.Reason != "" {
			details["reason"] = field.Reason
		}
		if field.Word != "" {
			details["word"] = field.Word
		}
		return &httperr.Error{
			Status:  http.StatusUnprocessableEntity,
			Code:    "VALIDATION_ERROR",
			Message: "invalid review",
			Details: details,
		}
	case errors.Is(err, contract.ErrNotFound):
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "review not found")
	case errors.Is(err, contract.ErrRevisionConflict):
		return httperr.New(http.StatusConflict, "REVISION_CONFLICT", "review was changed elsewhere")
	case errors.Is(err, contract.ErrAlreadyReported):
		return httperr.New(http.StatusConflict, "ALREADY_REPORTED", "review already reported")
	case errors.Is(err, contract.ErrConflict):
		return httperr.New(http.StatusConflict, "CONFLICT", "review already published for this title")
	case errors.Is(err, contract.ErrForbidden):
		return httperr.New(http.StatusForbidden, "FORBIDDEN", "forbidden")
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid review")
	default:
		return err
	}
}

func (h *Handler) TopReviews(c echo.Context) error {
	// A path that cannot address a work is a missing resource, not a validation error.
	media, err := catalogcontract.ParseKey(c.Param("type"), c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "media object not found")
	}
	viewerID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	items, err := h.listReviews.TopByMedia(c.Request().Context(), media, viewerID)
	if errors.Is(err, contract.ErrNotFound) {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "media object not found")
	}
	if err != nil {
		return mapReviewError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, reviewsListResponse{Items: reviewsResponse(items, requestLocale(c))})
}
