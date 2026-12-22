package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestMergeEvent(t *testing.T) {
	now := t0.Add(10 * time.Minute)
	at := func(age time.Duration) time.Time { return now.Add(-age) }
	state := func(progress int, updated time.Time) State {
		return State{Status: StatusInProgress, Progress: ptr(progress), StartedAt: &t0, UpdatedAt: updated}
	}
	three, four, five := state(3, t0), state(4, at(time.Minute)), state(5, now)
	undone := state(3, now)
	event := func(from *State, source Source, age time.Duration) *Event {
		return &Event{ID: 7, From: from, To: four.Snapshot(), Source: source, OccurredAt: at(age)}
	}
	fresh := func(source Source) Event {
		return Event{From: &four, To: five.Snapshot(), Source: source, OccurredAt: now}
	}
	cases := []struct {
		name   string
		last   *Event
		next   State
		source Source
		action EventAction
		want   Event
		saved  State
	}{
		{"no event", nil, five, SourceUser, EventInsert, fresh(SourceUser), five},
		{"inside window", event(&three, SourceUser, 9*time.Minute+59*time.Second), five, SourceUser, EventUpdate,
			Event{ID: 7, From: &three, To: five.Snapshot(), Source: SourceUser, OccurredAt: at(9*time.Minute + 59*time.Second)}, five},
		{"window closed", event(&three, SourceUser, 10*time.Minute), five, SourceUser, EventInsert, fresh(SourceUser), five},
		{"after review", event(&three, SourceReview, time.Minute), five, SourceUser, EventInsert, fresh(SourceUser), five},
		{"after backfill", event(&three, "backfill", time.Minute), five, SourceUser, EventInsert, fresh(SourceUser), five},
		{"review after user", event(&three, SourceUser, time.Minute), five, SourceReview, EventInsert, fresh(SourceReview), five},
		{"undone", event(&three, SourceUser, time.Minute), undone, SourceUser, EventDelete,
			Event{ID: 7, From: &three, To: undone.Snapshot(), Source: SourceUser, OccurredAt: at(time.Minute)}, three},
		{"creation is kept", event(nil, SourceUser, time.Minute), five, SourceUser, EventUpdate,
			Event{ID: 7, To: five.Snapshot(), Source: SourceUser, OccurredAt: at(time.Minute)}, five},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, got, saved := MergeEvent(tc.last, &four, tc.next, tc.source, now)
			if action != tc.action || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("action %v event %+v, want %v %+v", action, got, tc.action, tc.want)
			}
			if !reflect.DeepEqual(saved, tc.saved) {
				t.Fatalf("saved %+v, want %+v", saved, tc.saved)
			}
		})
	}
}

// A slip in the status menu must not replace the real dates of an entry.
func TestMergeEventRestoresDates(t *testing.T) {
	now := t2.Add(time.Minute)
	done := State{Status: StatusCompleted, CompletedAt: &t0, UpdatedAt: t0}
	slip := &Event{ID: 7, From: &done, To: Snapshot{Status: StatusInProgress}, Source: SourceUser, OccurredAt: t2}
	current := &State{Status: StatusInProgress, StartedAt: &t2, UpdatedAt: t2}

	back := State{Status: StatusCompleted, StartedAt: &t2, CompletedAt: &now, UpdatedAt: now}
	if action, _, saved := MergeEvent(slip, current, back, SourceUser, now); action != EventDelete || !reflect.DeepEqual(saved, done) {
		t.Fatalf("undone: action %v saved %+v", action, saved)
	}

	back.Rating = ptr(8)
	want := State{Status: StatusCompleted, Rating: ptr(8), CompletedAt: &t0, UpdatedAt: now}
	if action, _, saved := MergeEvent(slip, current, back, SourceUser, now); action != EventUpdate || !reflect.DeepEqual(saved, want) {
		t.Fatalf("undone and rated: action %v saved %+v", action, saved)
	}

	// The entry itself was created a minute ago and never really started.
	created := &Event{ID: 7, To: Snapshot{Status: StatusInProgress}, Source: SourceUser, OccurredAt: t2}
	planned := State{Status: StatusPlanned, StartedAt: &t2, UpdatedAt: now}
	if _, _, saved := MergeEvent(created, current, planned, SourceUser, now); saved.StartedAt != nil {
		t.Fatalf("new planned entry started at %v", saved.StartedAt)
	}
}
