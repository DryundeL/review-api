package query

import (
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
)

const maxCursorLen = 256

type cursorJSON struct {
	K  string    `json:"k"`
	T  time.Time `json:"t"`
	ID uuid.UUID `json:"id"`
}

// pageParams applies the default page size and decodes the cursor. A zero limit means default.
func pageParams(rawCursor, kind string, limit int) (int, *ports.PageCursor, error) {
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		return 0, nil, contract.Field("limit", contract.ReasonInvalid)
	}
	after, err := decodeCursor(rawCursor, kind)
	return limit, after, err
}

func encodeCursor(kind string, c ports.PageCursor) (string, error) {
	raw, err := json.Marshal(cursorJSON{K: kind, T: c.T.UTC(), ID: c.ID})
	if err != nil {
		return "", contract.Field("cursor", contract.ReasonInvalid)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeCursor(raw, kind string) (*ports.PageCursor, error) {
	if raw == "" {
		return nil, nil
	}
	invalid := contract.Field("cursor", contract.ReasonInvalid)
	if len(raw) > maxCursorLen {
		return nil, invalid
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	var c cursorJSON
	if err := json.Unmarshal(data, &c); err != nil || c.K != kind || c.ID == uuid.Nil || c.T.IsZero() {
		return nil, invalid
	}
	return &ports.PageCursor{T: c.T.UTC(), ID: c.ID}, nil
}
