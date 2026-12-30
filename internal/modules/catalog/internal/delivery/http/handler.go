package cataloghttp

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/application/query"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/platform/i18n"
)

type Handler struct {
	importBatch *command.ImportMediaObjectsHandler
	get         *query.GetMediaObjectDetailHandler
	search      *query.SearchMediaObjectsHandler
}

func NewHandler(importBatch *command.ImportMediaObjectsHandler, get *query.GetMediaObjectDetailHandler, search *query.SearchMediaObjectsHandler) *Handler {
	return &Handler{importBatch: importBatch, get: get, search: search}
}

func (h *Handler) Search(c echo.Context) error {
	limit := 20
	if raw := c.QueryParam("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return invalid("limit", -1)
		}
		limit = parsed
	}
	items, err := h.search.Handle(c.Request().Context(), c.QueryParam("q"), c.QueryParam("type"), limit)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, listResponse{Items: itemsResponse(items, i18n.FromContext(c.Request().Context()))})
}

func (h *Handler) Get(c echo.Context) error {
	key, err := contract.ParseKey(c.Param("type"), c.Param("id"))
	if err != nil {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "media object not found")
	}
	ctx := c.Request().Context()
	item, err := h.get.Handle(ctx, key)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, detailResponse(item, i18n.FromContext(ctx)))
}

func (h *Handler) Import(c echo.Context) error {
	drafts, err := parseImportBody(c)
	if err != nil {
		return err
	}
	items, err := h.importBatch.Handle(c.Request().Context(), drafts)
	if err != nil {
		return mapError(err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusCreated, importResponse{Items: itemsResponse(items, i18n.FromContext(c.Request().Context())), Count: len(items)})
}

func parseImportBody(c echo.Context) ([]domain.Draft, error) {
	ct := c.Request().Header.Get(echo.HeaderContentType)
	switch {
	case strings.HasPrefix(ct, echo.MIMEApplicationJSON):
		var body importJSONBody
		if err := c.Bind(&body); err != nil {
			return nil, httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
		}
		return body.Items, nil
	case strings.HasPrefix(ct, "text/csv"):
		return parseCSV(c.Request().Body)
	default:
		return nil, httperr.New(http.StatusUnsupportedMediaType, "VALIDATION_ERROR", "unsupported content type")
	}
}

func parseCSV(r io.Reader) ([]domain.Draft, error) {
	reader := csv.NewReader(r)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, invalid("items", -1)
	}
	col, err := csvColumns(header)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Draft, 0)
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, invalid("items", -1)
		}
		draft, err := draftFromCSV(rec, col)
		if err != nil {
			return nil, err
		}
		out = append(out, draft)
	}
	return out, nil
}

type csvCol struct {
	title, original, typ, genre, genres, countries, year, poster, status, source, externalID, info int
}

func csvColumns(header []string) (csvCol, error) {
	idx := map[string]int{}
	for i, name := range header {
		idx[strings.TrimSpace(strings.ToLower(name))] = i
	}
	required := []string{"title", "type"}
	if _, ok := idx["info"]; !ok {
		required = append(required, "release_status")
	}
	for _, name := range required {
		if _, ok := idx[name]; !ok {
			return csvCol{}, invalid("items", -1)
		}
	}
	col := csvCol{
		title: idx["title"], typ: idx["type"], status: -1, info: -1,
		original: -1, genre: -1, genres: -1, countries: -1, year: -1, poster: -1, source: -1, externalID: -1,
	}
	if i, ok := idx["release_status"]; ok {
		col.status = i
	}
	if i, ok := idx["info"]; ok {
		col.info = i
	}
	if i, ok := idx["original_title"]; ok {
		col.original = i
	}
	if i, ok := idx["genre"]; ok {
		col.genre = i
	}
	if i, ok := idx["genres"]; ok {
		col.genres = i
	}
	if i, ok := idx["countries"]; ok {
		col.countries = i
	}
	if i, ok := idx["release_year"]; ok {
		col.year = i
	}
	if i, ok := idx["poster_url"]; ok {
		col.poster = i
	}
	if i, ok := idx["external_source"]; ok {
		col.source = i
	}
	if i, ok := idx["external_id"]; ok {
		col.externalID = i
	}
	return col, nil
}

func draftFromCSV(rec []string, col csvCol) (domain.Draft, error) {
	get := func(i int) string {
		if i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	draft := domain.Draft{
		Title:          get(col.title),
		OriginalTitle:  get(col.original),
		Type:           get(col.typ),
		Genre:          get(col.genre),
		PosterURL:      get(col.poster),
		ReleaseStatus:  get(col.status),
		ExternalSource: get(col.source),
		ExternalID:     get(col.externalID),
		Genres:         splitList(get(col.genres)),
		Countries:      splitList(get(col.countries)),
	}
	if col.info >= 0 {
		if err := json.Unmarshal([]byte(get(col.info)), &draft.Info); err != nil || draft.Info == nil {
			return domain.Draft{}, invalid("info", -1)
		}
	}
	if raw := get(col.year); raw != "" {
		year, err := strconv.Atoi(raw)
		if err != nil {
			return domain.Draft{}, invalid("releaseYear", -1)
		}
		draft.ReleaseYear = &year
	}
	return draft, nil
}

// splitList reads a CSV cell holding several values separated by "|".
func splitList(cell string) []string {
	if cell == "" {
		return nil
	}
	return strings.Split(cell, "|")
}

type importJSONBody struct {
	Items []domain.Draft `json:"items"`
}

type itemJSON struct {
	ID             string      `json:"id"`
	Title          string      `json:"title"`
	OriginalTitle  string      `json:"originalTitle,omitempty"`
	Type           string      `json:"type"`
	Genres         []string    `json:"genres"`
	Countries      []string    `json:"countries"`
	Info           domain.Info `json:"info"`
	PosterURL      string      `json:"posterUrl,omitempty"`
	ExternalSource string      `json:"externalSource,omitempty"`
	ExternalID     string      `json:"externalId,omitempty"`
}

// detailJSON is a work on its detail page: averageRating is null when ratingsCount is 0.
type detailJSON struct {
	itemJSON
	AverageRating *float64 `json:"averageRating"`
	RatingsCount  int64    `json:"ratingsCount"`
}

type listResponse struct {
	Items []itemJSON `json:"items"`
}

type importResponse struct {
	Items []itemJSON `json:"items"`
	Count int        `json:"count"`
}

func itemsResponse(items []ports.MediaObject, locale i18n.Locale) []itemJSON {
	out := make([]itemJSON, 0, len(items))
	for _, item := range items {
		out = append(out, itemResponse(item, locale))
	}
	return out
}

func itemResponse(item ports.MediaObject, locale i18n.Locale) itemJSON {
	out := itemJSON{
		ID:             item.ID.String(),
		Title:          i18n.Pick(locale, item.Title, item.OriginalTitle),
		OriginalTitle:  item.OriginalTitle,
		Type:           item.Type,
		Genres:         nonNil(item.Genres),
		Countries:      nonNil(item.Countries),
		Info:           localizedInfo(item.Info, locale),
		PosterURL:      item.PosterURL,
		ExternalSource: item.ExternalSource,
		ExternalID:     item.ExternalID,
	}
	// info.genre is kept for clients written before genres existed.
	if len(item.Genres) > 0 {
		out.Info.Genre = item.Genres[0]
	}
	return out
}

// localizedInfo returns the info in the response language. The English versions are
// applied for English and never sent as a separate object.
func localizedInfo(info domain.Info, locale i18n.Locale) domain.Info {
	if locale == i18n.EN {
		return info.English()
	}
	return info.WithoutText()
}

func detailResponse(item ports.MediaObjectDetail, locale i18n.Locale) detailJSON {
	return detailJSON{
		itemJSON:      itemResponse(item.MediaObject, locale),
		AverageRating: item.Rating.Average,
		RatingsCount:  item.Rating.Count,
	}
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func invalid(field string, index int) error {
	details := map[string]any{"field": field}
	if index >= 0 {
		details["index"] = index
	}
	return &httperr.Error{
		Status:  http.StatusUnprocessableEntity,
		Code:    "VALIDATION_ERROR",
		Message: "invalid media object",
		Details: details,
	}
}

func mapError(err error) error {
	var field contract.FieldError
	var used contract.InUseError
	switch {
	case errors.Is(err, contract.ErrSourceUnavailable):
		return httperr.New(http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE", "the source does not answer")
	case errors.Is(err, contract.ErrRateLimited):
		return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests")
	case errors.Is(err, contract.ErrTitlesLimit):
		return httperr.New(http.StatusTooManyRequests, "TITLES_LIMIT", "too many added titles")
	case errors.As(err, &used):
		code := "HAS_REVIEWS"
		if used.By == contract.UsedByLibraries {
			code = "IN_LIBRARIES"
		}
		return &httperr.Error{
			Status: http.StatusConflict, Code: code, Message: used.Error(), Details: map[string]any{"count": used.Count},
		}
	case errors.As(err, &field) && field.Reason != "":
		return &httperr.Error{
			Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: "invalid input",
			Details: map[string]any{"field": field.Field, "reason": field.Reason},
		}
	case errors.As(err, &field):
		return invalid(field.Field, field.Index)
	case errors.Is(err, contract.ErrNotFound):
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "media object not found")
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid media object")
	default:
		return err
	}
}
