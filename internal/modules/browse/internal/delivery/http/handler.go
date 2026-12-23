package browsehttp

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	"review-api/internal/modules/browse/internal/application/query"
	"review-api/internal/platform/i18n"
)

type indexResponse struct {
	Types []query.Section `json:"types"`
}

type genresResponse struct {
	Genres []query.Genre `json:"genres"`
}

type itemJSON struct {
	ID            uuid.UUID `json:"id"`
	Type          string    `json:"type"`
	Title         string    `json:"title"`
	PosterURL     string    `json:"posterUrl,omitempty"`
	ReleaseYear   *int      `json:"releaseYear,omitempty"`
	AverageRating *float64  `json:"averageRating"`
}

type pageResponse struct {
	Type   string        `json:"type"`
	Genre  *query.Genre  `json:"genre,omitempty"`
	Genres []query.Genre `json:"genres"`
	Count  int           `json:"count"`
	Page   int           `json:"page"`
	Pages  int           `json:"pages"`
	Items  []itemJSON    `json:"items"`
}

func Register(g *echo.Group, h *query.Handler) {
	g.GET("/catalog", func(c echo.Context) error {
		sections, err := h.Sections(c.Request().Context())
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, indexResponse{Types: sections})
	})
	g.GET("/catalog/:type/genres", func(c echo.Context) error {
		section, err := h.Section(c.Request().Context(), c.Param("type"))
		if err != nil {
			return mapError(err)
		}
		return c.JSON(http.StatusOK, genresResponse{Genres: section.Genres})
	})
	g.GET("/catalog/:type", func(c echo.Context) error {
		number := 1
		if raw := c.QueryParam("page"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return mapError(query.ErrNotFound)
			}
			number = parsed
		}
		ctx := c.Request().Context()
		page, err := h.Page(ctx, c.Param("type"), c.QueryParam("genre"), number)
		if err != nil {
			return mapError(err)
		}
		return c.JSON(http.StatusOK, response(page, i18n.FromContext(ctx)))
	})
}

func response(page query.Page, locale i18n.Locale) pageResponse {
	out := pageResponse{
		Type: page.Type, Genre: page.Genre, Genres: page.Genres,
		Count: page.Count, Page: page.Number, Pages: page.Pages,
		Items: make([]itemJSON, 0, len(page.Works)),
	}
	for _, w := range page.Works {
		out.Items = append(out.Items, itemJSON{
			ID: w.ID, Type: w.Type, Title: i18n.Pick(locale, w.Title, w.OriginalTitle),
			PosterURL: w.PosterURL, ReleaseYear: w.ReleaseYear, AverageRating: w.Average,
		})
	}
	return out
}

// A page address that names nothing is a missing page, not a form error.
func mapError(err error) error {
	if errors.Is(err, query.ErrNotFound) {
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "catalog page not found")
	}
	return err
}
