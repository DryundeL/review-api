package contract

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestParseKey(t *testing.T) {
	id := uuid.New()

	t.Run("valid", func(t *testing.T) {
		k, err := ParseKey("movie", " "+id.String()+" ")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if k.Type != "movie" || k.ID != id || k.IsZero() {
			t.Fatalf("unexpected key: %+v", k)
		}
	})

	cases := []struct {
		name, typ, id, field string
	}{
		{"capitalized type", "Movie", id.String(), "mediaObjectType"},
		{"unknown type", "unknown", id.String(), "mediaObjectType"},
		{"empty type", "", id.String(), "mediaObjectType"},
		{"path traversal type", "../x", id.String(), "mediaObjectType"},
		{"bad id", "movie", "bad", "mediaObjectId"},
		{"nil id", "movie", uuid.Nil.String(), "mediaObjectId"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseKey(c.typ, c.id)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
			var fe FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("want FieldError, got %T", err)
			}
			if fe.Field != c.field || fe.Index != -1 {
				t.Fatalf("got %+v, want field %q index -1", fe, c.field)
			}
		})
	}
}

func TestTypesIsCopy(t *testing.T) {
	a := Types()
	if len(a) != 14 {
		t.Fatalf("len = %d, want 14", len(a))
	}
	a[0] = "mutated"
	if Types()[0] != "manga" {
		t.Fatal("Types() shares its backing slice")
	}
	if !IsType("game") || IsType("mutated") {
		t.Fatal("IsType mismatch")
	}
}
