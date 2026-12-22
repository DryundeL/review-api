package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestMergeEvent(t *testing.T) {
	now := t0.Add(10 * time.Minute)
	at := func(age time.Duration) time.Time { return now.Add(-age) }
	three, four, five := Snapshot{StatusInProgress, ptr(3), nil}, Snapshot{StatusInProgress, ptr(4), nil}, Snapshot{StatusInProgress, ptr(5), nil}
	event := func(from *Snapshot, source Source, age time.Duration) *Event {
		return &Event{ID: 7, From: from, To: four, Source: source, OccurredAt: at(age)}
	}
	fresh := func(source Source, to Snapshot) Event {
		return Event{From: &four, To: to, Source: source, OccurredAt: now}
	}
	cases := []struct {
		name   string
		last   *Event
		to     Snapshot
		source Source
		action EventAction
		want   Event
	}{
		{"no event", nil, five, SourceUser, EventInsert, fresh(SourceUser, five)},
		{"inside window", event(&three, SourceUser, 9*time.Minute+59*time.Second), five, SourceUser, EventUpdate,
			Event{ID: 7, From: &three, To: five, Source: SourceUser, OccurredAt: at(9*time.Minute + 59*time.Second)}},
		{"window closed", event(&three, SourceUser, 10*time.Minute), five, SourceUser, EventInsert, fresh(SourceUser, five)},
		{"after review", event(&three, SourceReview, time.Minute), five, SourceUser, EventInsert, fresh(SourceUser, five)},
		{"after backfill", event(&three, "backfill", time.Minute), five, SourceUser, EventInsert, fresh(SourceUser, five)},
		{"review after user", event(&three, SourceUser, time.Minute), five, SourceReview, EventInsert, fresh(SourceReview, five)},
		{"undone", event(&three, SourceUser, time.Minute), Snapshot{StatusInProgress, ptr(3), nil}, SourceUser, EventDelete,
			Event{ID: 7, From: &three, To: three, Source: SourceUser, OccurredAt: at(time.Minute)}},
		{"creation is kept", event(nil, SourceUser, time.Minute), five, SourceUser, EventUpdate,
			Event{ID: 7, To: five, Source: SourceUser, OccurredAt: at(time.Minute)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, got := MergeEvent(tc.last, &four, tc.to, tc.source, now)
			if action != tc.action || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("action %v event %+v, want %v %+v", action, got, tc.action, tc.want)
			}
		})
	}
}
