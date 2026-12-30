package cataloghttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/platform/i18n"
)

// Users resolves the signed-in person.
type Users interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

// LinkHandler adds titles by a link to their source.
type LinkHandler struct {
	add   *command.AddByLinkHandler
	users Users
}

func NewLinkHandler(add *command.AddByLinkHandler, users Users) *LinkHandler {
	return &LinkHandler{add: add, users: users}
}

type linkBody struct {
	URL string `json:"url"`
}

type lookupResponse struct {
	Existing  *itemJSON      `json:"existing"`
	Candidate *candidateJSON `json:"candidate"`
	Similar   []itemJSON     `json:"similar"`
}

// candidateJSON is a title that is not in the catalog yet, so it has no id.
type candidateJSON struct {
	Title         string      `json:"title"`
	OriginalTitle string      `json:"originalTitle,omitempty"`
	Type          string      `json:"type"`
	PosterURL     string      `json:"posterUrl,omitempty"`
	ReleaseYear   *int        `json:"releaseYear"`
	Countries     []string    `json:"countries"`
	Source        domain.Link `json:"source"`
}

func (h *LinkHandler) Lookup(c echo.Context) error {
	userID, url, err := h.request(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	found, err := h.add.Lookup(ctx, userID, url)
	if err != nil {
		return linkError(ctx, err)
	}
	locale := i18n.FromContext(ctx)
	out := lookupResponse{Similar: itemsResponse(found.Similar, locale)}
	if found.Existing != nil {
		existing := itemResponse(*found.Existing, locale)
		out.Existing = &existing
	}
	if found.Candidate != nil {
		out.Candidate = candidateResponse(*found.Candidate, locale)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *LinkHandler) Add(c echo.Context) error {
	userID, url, err := h.request(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	item, created, err := h.add.Add(ctx, userID, url)
	if err != nil {
		return linkError(ctx, err)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return c.JSON(status, itemResponse(item, i18n.FromContext(ctx)))
}

func (h *LinkHandler) request(c echo.Context) (uuid.UUID, string, error) {
	c.Response().Header().Set("Cache-Control", "no-store")
	ctx := c.Request().Context()
	identity, err := authcontract.IdentityFromContext(ctx)
	if err != nil || h.users == nil {
		return uuid.Nil, "", httperr.Unauthorized("unauthorized")
	}
	userID, err := h.users.UserID(ctx, identity.TelegramID)
	if err != nil {
		return uuid.Nil, "", httperr.Unauthorized("unauthorized")
	}
	var body linkBody
	if err := c.Bind(&body); err != nil {
		// Keep the 413 from the body limit instead of masking it as 400.
		if he, ok := errors.AsType[*echo.HTTPError](err); ok && he.Code == http.StatusRequestEntityTooLarge {
			return uuid.Nil, "", httperr.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body is too large")
		}
		return uuid.Nil, "", httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	}
	return userID, body.URL, nil
}

func linkError(ctx context.Context, err error) error {
	if errors.Is(err, contract.ErrSourceUnavailable) {
		slog.WarnContext(ctx, "a title is not read from its source", "error", err)
	}
	return mapError(err)
}

func candidateResponse(item domain.MediaObject, locale i18n.Locale) *candidateJSON {
	source := domain.Link{Kind: item.ExternalSource, URL: "https://www.wikidata.org/wiki/" + item.ExternalID}
	if len(item.Info.Links) > 0 {
		source = item.Info.Links[0]
	}
	return &candidateJSON{
		Title:         i18n.Pick(locale, item.Title, item.OriginalTitle),
		OriginalTitle: item.OriginalTitle,
		Type:          item.Type,
		PosterURL:     item.PosterURL,
		ReleaseYear:   item.Info.ReleaseYear,
		Countries:     nonNil(item.Countries),
		Source:        source,
	}
}
