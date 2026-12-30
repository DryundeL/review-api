package cataloghttp

import (
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/query"
	"review-api/internal/platform/i18n"
)

// AddedHandler serves the owner: titles added by people and their removal.
type AddedHandler struct {
	list   *query.AddedTitlesHandler
	remove *command.DeleteAddedHandler
}

func NewAddedHandler(list *query.AddedTitlesHandler, remove *command.DeleteAddedHandler) *AddedHandler {
	return &AddedHandler{list: list, remove: remove}
}

type addedJSON struct {
	itemJSON
	AddedAt time.Time   `json:"addedAt"`
	AddedBy addedByJSON `json:"addedBy"`
}

type addedByJSON struct {
	ID       string `json:"id"`
	Username string `json:"username,omitempty"`
}

type addedListResponse struct {
	Items      []addedJSON `json:"items"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

func (h *AddedHandler) List(c echo.Context) error {
	limit := 0
	if raw := c.QueryParam("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return invalid("limit", -1)
		}
		limit = parsed
	}
	ctx := c.Request().Context()
	page, err := h.list.Handle(ctx, c.QueryParam("cursor"), limit)
	if err != nil {
		return mapError(err)
	}
	out := addedListResponse{Items: make([]addedJSON, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, addedJSON{
			itemJSON: itemResponse(item.MediaObject, i18n.FromContext(ctx)),
			AddedAt:  item.AddedAt.UTC(),
			AddedBy:  addedByJSON{ID: item.AddedBy.String(), Username: item.Username},
		})
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, out)
}

// Delete with ?force=true also removes the title from the libraries of people.
func (h *AddedHandler) Delete(c echo.Context) error {
	key, err := contract.ParseKey(c.Param("type"), c.Param("id"))
	if err != nil {
		return mapError(contract.ErrNotFound)
	}
	if err := h.remove.Handle(c.Request().Context(), key, c.QueryParam("force") == "true"); err != nil {
		return mapError(err)
	}
	return c.NoContent(http.StatusNoContent)
}
