package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
)

func option(title string) Option {
	return Option{ID: uuid.New(), Title: title, ImageURL: "/storage/images/a.webp"}
}

func TestNewTrimsText(t *testing.T) {
	b, err := New(uuid.New(), uuid.New(), "  Что лучше?  ", []Option{option(" A "), option("B")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if b.Question != "Что лучше?" || b.Options[0].Title != "A" {
		t.Fatalf("battle = %+v", b)
	}
}

func TestNewAcceptsLimits(t *testing.T) {
	long := strings.Repeat("ж", MaxTextLen)
	// Two works may share a title: only the same work is a duplicate.
	a, b := option(long), option(long)
	a.MediaObject = &catalogcontract.Key{Type: "movie", ID: uuid.New()}
	b.MediaObject = &catalogcontract.Key{Type: "movie", ID: uuid.New()}
	if _, err := New(uuid.New(), uuid.New(), long, []Option{a, b, option("c"), option("d")}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestNewRejects(t *testing.T) {
	work := &catalogcontract.Key{Type: "movie", ID: uuid.New()}
	withWork := option("work")
	withWork.MediaObject = work
	noImage := option("x")
	noImage.ImageURL = ""
	two := []Option{option("a"), option("b")}
	long := strings.Repeat("ж", MaxTextLen+1)

	cases := map[string]struct {
		question string
		options  []Option
		want     contract.FieldError
	}{
		"empty question":     {" ", two, contract.Field("question", contract.ReasonRequired)},
		"long question":      {long, two, contract.Field("question", contract.ReasonTooLong)},
		"control characters": {"a\nb", two, contract.Field("question", contract.ReasonInvalid)},
		"one option":         {"q", two[:1], contract.Field("options", contract.ReasonTooFew)},
		"five options":       {"q", append(append([]Option{}, two...), option("c"), option("d"), option("e")), contract.Field("options", contract.ReasonTooMany)},
		"no title":           {"q", []Option{option("a"), option(" ")}, contract.FieldAt("options.title", 1, contract.ReasonRequired)},
		"long title":         {"q", []Option{option(long), option("b")}, contract.FieldAt("options.title", 0, contract.ReasonTooLong)},
		"no image":           {"q", []Option{option("a"), noImage}, contract.FieldAt("options.image", 1, contract.ReasonRequired)},
		"same work twice":    {"q", []Option{withWork, withWork}, contract.FieldAt("options.mediaObjectId", 1, contract.ReasonDuplicate)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(uuid.New(), uuid.New(), tc.question, tc.options, time.Now())
			var got contract.FieldError
			if !errors.As(err, &got) || got != tc.want {
				t.Fatalf("error = %#v, want %#v", err, tc.want)
			}
		})
	}
}
