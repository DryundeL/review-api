package reviewshttp

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

type reportedReviewResponse struct {
	ReviewID       string    `json:"reviewId"`
	AuthorID       string    `json:"authorId"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	ReportsCount   int       `json:"reportsCount"`
	Reasons        []string  `json:"reasons"`
	LastReportedAt time.Time `json:"lastReportedAt"`
}

// ReportedReviews lists reviews with complaints for the owner of the site (admin).
func (h *Handler) ReportedReviews(c echo.Context) error {
	items, err := h.reported.Handle(c.Request().Context(), parseLimit(c))
	if err != nil {
		return mapReviewError(err)
	}
	out := make([]reportedReviewResponse, 0, len(items))
	for _, item := range items {
		out = append(out, reportedReviewResponse{
			ReviewID: item.ReviewID.String(), AuthorID: item.AuthorID.String(), Title: item.Title, Status: item.Status,
			ReportsCount: item.ReportsCount, Reasons: item.Reasons, LastReportedAt: item.LastReportedAt.UTC(),
		})
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, map[string]any{"items": out})
}
