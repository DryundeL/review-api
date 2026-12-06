// Package visitor reads the guest visitor id: a random UUID the client generates once and
// keeps (localStorage), sent in the X-Visitor-Id header. It dedups guest views only and is
// not an identity: anyone can send any value, so callers pair it with a per-IP limit.
package visitor

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
)

const Header = "X-Visitor-Id"

// canonicalLen is the length of the 8-4-4-4-12 form; other forms uuid.Parse takes are refused.
const canonicalLen = 36

// ID returns the visitor id of the request or a 400 when it is missing or malformed.
func ID(c echo.Context) (uuid.UUID, error) {
	raw := strings.TrimSpace(c.Request().Header.Get(Header))
	if len(raw) != canonicalLen {
		return uuid.Nil, invalid()
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, invalid()
	}
	return id, nil
}

func invalid() error {
	return httperr.New(http.StatusBadRequest, "INVALID_VISITOR_ID", "X-Visitor-Id must be a UUID")
}
