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

func manual(n int) []Option {
	out := make([]Option, n)
	for i := range out {
		out[i] = option("item")
	}
	return out
}

func TestNewSetsTheEnd(t *testing.T) {
	now := time.Now()
	for days, want := range map[int]time.Duration{1: 24 * time.Hour, 3: 72 * time.Hour, 7: 168 * time.Hour} {
		b, err := New(uuid.New(), uuid.New(), "q", manual(2), days, now)
		if err != nil {
			t.Fatal(err)
		}
		if b.EndsAt == nil || b.EndsAt.Sub(b.CreatedAt) != want {
			t.Fatalf("%d days: created %v, ends %v", days, b.CreatedAt, b.EndsAt)
		}
	}
	if b, err := New(uuid.New(), uuid.New(), "q", manual(2), 0, now); err != nil || b.EndsAt != nil {
		t.Fatalf("no end: %v, %v", b.EndsAt, err)
	}
}

func TestNewTrimsText(t *testing.T) {
	b, err := New(uuid.New(), uuid.New(), "  Что лучше?  ", []Option{option(" A "), option("B")}, 0, time.Now())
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
	if _, err := New(uuid.New(), uuid.New(), long, append([]Option{a, b}, manual(MaxOptions-2)...), 7, time.Now()); err != nil {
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
		days     int
		want     contract.FieldError
	}{
		"empty question":     {" ", two, 0, contract.Field("question", contract.ReasonRequired)},
		"long question":      {long, two, 0, contract.Field("question", contract.ReasonTooLong)},
		"control characters": {"a\nb", two, 0, contract.Field("question", contract.ReasonInvalid)},
		"one option":         {"q", two[:1], 0, contract.Field("options", contract.ReasonTooFew)},
		"nine options":       {"q", manual(MaxOptions + 1), 0, contract.Field("options", contract.ReasonTooMany)},
		"no title":           {"q", []Option{option("a"), option(" ")}, 0, contract.FieldAt("options.title", 1, contract.ReasonRequired)},
		"long title":         {"q", []Option{option(long), option("b")}, 0, contract.FieldAt("options.title", 0, contract.ReasonTooLong)},
		"no image":           {"q", []Option{option("a"), noImage}, 0, contract.FieldAt("options.image", 1, contract.ReasonRequired)},
		"same work twice":    {"q", []Option{withWork, withWork}, 0, contract.FieldAt("options.mediaObjectId", 1, contract.ReasonDuplicate)},
		"two days":           {"q", two, 2, contract.Field("durationDays", contract.ReasonInvalid)},
		"negative days":      {"q", two, -1, contract.Field("durationDays", contract.ReasonInvalid)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(uuid.New(), uuid.New(), tc.question, tc.options, tc.days, time.Now())
			var got contract.FieldError
			if !errors.As(err, &got) || got != tc.want {
				t.Fatalf("error = %#v, want %#v", err, tc.want)
			}
		})
	}
}
