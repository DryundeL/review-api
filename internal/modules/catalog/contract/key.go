package contract

import (
	"strings"

	"github.com/google/uuid"
)

// Key addresses a media object: each type lives in its own table, so the id alone is not enough.
type Key struct {
	Type string
	ID   uuid.UUID
}

func (k Key) IsZero() bool {
	return k.Type == "" && k.ID == uuid.Nil
}

var typeCodes = [...]string{
	"manga", "manhwa", "manhua", "light_novel", "comic", "book", "series",
	"movie", "dorama", "anime_series", "anime_movie", "cartoon_series",
	"cartoon_movie", "game",
}

// Types returns the supported type codes; the caller owns the returned slice.
func Types() []string {
	out := make([]string, len(typeCodes))
	copy(out, typeCodes[:])
	return out
}

func IsType(code string) bool {
	for _, c := range typeCodes {
		if c == code {
			return true
		}
	}
	return false
}

// ParseKey validates untrusted input; errors carry fixed field tokens only.
func ParseKey(typeCode, id string) (Key, error) {
	typeCode = strings.TrimSpace(typeCode)
	if !IsType(typeCode) {
		return Key{}, FieldError{Field: "mediaObjectType", Index: -1}
	}
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil || parsed == uuid.Nil {
		return Key{}, FieldError{Field: "mediaObjectId", Index: -1}
	}
	return Key{Type: typeCode, ID: parsed}, nil
}
