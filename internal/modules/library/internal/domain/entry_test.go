package domain

import (
	"errors"
	"reflect"
	"testing"
	"time"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
)

var (
	t0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Hour)
	t2 = t1.Add(time.Hour)
)

func ptr[T any](v T) *T { return &v }

func set(v int) OptionalInt { return OptionalInt{Set: true, Value: &v} }

var cleared = OptionalInt{Set: true}

func TestApply(t *testing.T) {
	watching := &State{Status: StatusInProgress, Progress: ptr(3), StartedAt: &t0, UpdatedAt: t0}
	done := &State{Status: StatusCompleted, Progress: ptr(3), StartedAt: &t0, CompletedAt: &t1, UpdatedAt: t1}
	cases := []struct {
		name    string
		current *State
		change  Change
		want    State
		changed bool
	}{
		{"new planned", nil, Change{Status: ptr(StatusPlanned)}, State{Status: StatusPlanned, UpdatedAt: t2}, true},
		{"new completed", nil, Change{Status: ptr(StatusCompleted)}, State{Status: StatusCompleted, CompletedAt: &t2, UpdatedAt: t2}, true},
		{"new by progress", nil, Change{Progress: set(3)},
			State{Status: StatusInProgress, Progress: ptr(3), StartedAt: &t2, UpdatedAt: t2}, true},
		{"planned keeps explicit status", nil, Change{Status: ptr(StatusPlanned), Progress: set(3)},
			State{Status: StatusPlanned, Progress: ptr(3), UpdatedAt: t2}, true},
		{"planned starts by progress", &State{Status: StatusPlanned, UpdatedAt: t0}, Change{Progress: set(1)},
			State{Status: StatusInProgress, Progress: ptr(1), StartedAt: &t2, UpdatedAt: t2}, true},
		{"zero progress does not start", &State{Status: StatusPlanned, UpdatedAt: t0}, Change{Progress: set(0)},
			State{Status: StatusPlanned, Progress: ptr(0), UpdatedAt: t2}, true},
		{"completed keeps status on progress", done, Change{Progress: set(5)},
			State{Status: StatusCompleted, Progress: ptr(5), StartedAt: &t0, CompletedAt: &t1, UpdatedAt: t2}, true},
		{"dropped keeps status on progress", &State{Status: StatusDropped, UpdatedAt: t0}, Change{Progress: set(5)},
			State{Status: StatusDropped, Progress: ptr(5), UpdatedAt: t2}, true},
		{"complete", watching, Change{Status: ptr(StatusCompleted)},
			State{Status: StatusCompleted, Progress: ptr(3), StartedAt: &t0, CompletedAt: &t2, UpdatedAt: t2}, true},
		{"complete again", done, Change{Status: ptr(StatusCompleted)}, *done, false},
		{"resume", done, Change{Status: ptr(StatusInProgress)},
			State{Status: StatusInProgress, Progress: ptr(3), StartedAt: &t0, UpdatedAt: t2}, true},
		{"rate", watching, Change{Rating: set(8)},
			State{Status: StatusInProgress, Progress: ptr(3), Rating: ptr(8), StartedAt: &t0, UpdatedAt: t2}, true},
		{"clear rating", &State{Status: StatusDropped, Rating: ptr(8), UpdatedAt: t0}, Change{Rating: cleared},
			State{Status: StatusDropped, UpdatedAt: t2}, true},
		{"clear progress", watching, Change{Progress: cleared},
			State{Status: StatusInProgress, StartedAt: &t0, UpdatedAt: t2}, true},
		{"same values", watching, Change{Status: ptr(StatusInProgress), Progress: set(3)}, *watching, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var before State
			if tc.current != nil {
				before = *tc.current
			}
			got, changed, err := Apply(tc.current, "anime_series", tc.change, t2)
			if err != nil || changed != tc.changed || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v changed %v err %v, want %+v", got, changed, err, tc.want)
			}
			if tc.current != nil && !reflect.DeepEqual(*tc.current, before) {
				t.Fatal("current was modified")
			}
		})
	}
}

func TestApplyRejects(t *testing.T) {
	entry := &State{Status: StatusInProgress, UpdatedAt: t0}
	cases := []struct {
		name    string
		current *State
		typ     string
		change  Change
		field   string
	}{
		{"empty", entry, "series", Change{}, "body"},
		{"new by zero progress", nil, "series", Change{Progress: set(0)}, "status"},
		{"new by cleared progress", nil, "series", Change{Progress: cleared}, "status"},
		{"new by rating", nil, "series", Change{Rating: set(8)}, "status"},
		{"unknown status", entry, "series", Change{Status: ptr(Status("paused"))}, "status"},
		{"movie progress", entry, "movie", Change{Progress: set(1)}, "progress"},
		{"game progress null", entry, "game", Change{Progress: cleared}, "progress"},
		{"negative progress", entry, "series", Change{Progress: set(-1)}, "progress"},
		{"huge progress", entry, "series", Change{Progress: set(100001)}, "progress"},
		{"low rating", entry, "series", Change{Rating: set(0)}, "rating"},
		{"high rating", entry, "series", Change{Rating: set(11)}, "rating"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Apply(tc.current, tc.typ, tc.change, t2)
			var field contract.FieldError
			if !errors.As(err, &field) || field.Field != tc.field {
				t.Fatalf("want field %q, got %v", tc.field, err)
			}
		})
	}
}

func TestUnitForEveryType(t *testing.T) {
	want := map[string]Unit{
		"series": UnitEpisodes, "dorama": UnitEpisodes, "anime_series": UnitEpisodes, "cartoon_series": UnitEpisodes,
		"manga": UnitChapters, "manhwa": UnitChapters, "manhua": UnitChapters, "comic": UnitChapters, "light_novel": UnitChapters,
		"book":  UnitPages,
		"movie": UnitNone, "anime_movie": UnitNone, "cartoon_movie": UnitNone, "game": UnitNone,
	}
	for _, typ := range catalogcontract.Types() {
		unit, known := want[typ]
		if !known {
			t.Errorf("type %s has no expected unit: decide it here", typ)
		}
		if got := UnitFor(typ); got != unit {
			t.Errorf("%s: %q want %q", typ, got, unit)
		}
	}
}

func TestParseStatus(t *testing.T) {
	for _, s := range []Status{StatusPlanned, StatusInProgress, StatusCompleted, StatusDropped} {
		if got, err := ParseStatus(string(s)); err != nil || got != s {
			t.Errorf("%s: %v %v", s, got, err)
		}
	}
	for _, raw := range []string{"", "paused", "Completed"} {
		var field contract.FieldError
		if _, err := ParseStatus(raw); !errors.As(err, &field) || field.Field != "status" {
			t.Errorf("%q: %v", raw, err)
		}
	}
}
