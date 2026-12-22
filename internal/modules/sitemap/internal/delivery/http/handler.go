package sitemaphttp

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	"review-api/internal/modules/sitemap/internal/application/query"
)

func Register(g *echo.Group, h *query.ListHandler) {
	// Static route: echo matches it before /sitemap/:entity.
	g.GET("/sitemap/media", func(c echo.Context) error {
		req, err := query.ParseMediaRequest(c.QueryParam("limit"), c.QueryParam("cursor"))
		if err != nil {
			return invalid()
		}
		page, err := h.HandleMedia(c.Request().Context(), req)
		if errors.Is(err, query.ErrInvalid) {
			return invalid()
		}
		if err != nil {
			return err
		}
		// Unpublishing the last review can remove a work; do not cache stale pages.
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(http.StatusOK, page)
	})
	g.GET("/sitemap/:entity", func(c echo.Context) error {
		req, err := query.ParseRequest(c.Param("entity"), c.QueryParam("limit"), c.QueryParam("cursor"))
		if err != nil {
			return invalid()
		}
		page, err := h.Handle(c.Request().Context(), req)
		if errors.Is(err, query.ErrInvalid) {
			return invalid()
		}
		if err != nil {
			return err
		}
		// Visibility can change between requests; do not cache private profile IDs.
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(http.StatusOK, page)
	})
}

func invalid() error {
	return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid sitemap request")
}
