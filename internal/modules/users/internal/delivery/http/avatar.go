package usershttp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	"review-api/internal/modules/users/contract"
	"review-api/internal/modules/users/internal/application/command"
)

func (h *Handler) SetAvatarHandler(avatar *command.AvatarHandler) {
	h.avatar = avatar
}

// PutAvatar and DeleteAvatar answer with the own profile, as GET /profile does.
func (h *Handler) PutAvatar(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	var body struct {
		ImageID string `json:"imageId"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response().Writer, c.Request().Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	}
	// A malformed id becomes uuid.Nil, which the command rejects.
	imageID, _ := uuid.Parse(body.ImageID)
	if err := h.avatar.Set(c.Request().Context(), userID, imageID); err != nil {
		return mapAvatarError(err)
	}
	return h.Profile(c)
}

func (h *Handler) DeleteAvatar(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	if err := h.avatar.Remove(c.Request().Context(), userID); err != nil {
		return mapAvatarError(err)
	}
	return h.Profile(c)
}

func mapAvatarError(err error) error {
	var field contract.FieldError
	switch {
	case errors.Is(err, contract.ErrUltimateRequired):
		return httperr.New(http.StatusForbidden, "ULTIMATE_REQUIRED", "review-hub ultimate is required")
	case errors.As(err, &field):
		return &httperr.Error{
			Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: "invalid avatar",
			Details: map[string]string{"field": field.Field, "reason": field.Reason},
		}
	default:
		return err
	}
}
