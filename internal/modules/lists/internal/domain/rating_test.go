package domain

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

// ratingTemplate has one manual item per name and the given number of tiers (0: a numbered list).
func ratingTemplate(items, tiers int) Template {
	t := Template{Format: FormatRanked}
	for range items {
		t.Items = append(t.Items, Item{ID: uuid.New()})
	}
	for range tiers {
		t.Format = FormatTiers
		t.Tiers = append(t.Tiers, Tier{ID: uuid.New()})
	}
	return t
}

func TestRatingTiers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tiers int
		score float64
		tier  int
	}{
		{5, 0, 0}, {5, 0.25, 1}, {5, 1, 4},
		{5, 0.125, 1}, // exactly between two tiers: the lower one
		{5, 0.124, 0},
		{1, 0, 0}, {1, 1, 0},
		{20, 1, 19},
	} {
		tpl := ratingTemplate(1, tc.tiers)
		got := Rating(tpl, []ItemScore{{ItemID: tpl.Items[0].ID, People: 3, Score: tc.score}})
		if len(got) != 1 || got[0].TierID == nil || *got[0].TierID != tpl.Tiers[tc.tier].ID || got[0].Position != 1 {
			t.Errorf("%d tiers, score %v: %+v, want tier %d", tc.tiers, tc.score, got, tc.tier)
		}
	}
}

func TestRatingOrder(t *testing.T) {
	t.Parallel()
	tpl := ratingTemplate(6, 0)
	id := func(i int) uuid.UUID { return tpl.Items[i].ID }
	a, b := 0.1, 0.2 // the sum in variables: a constant would be exact
	got := Rating(tpl, []ItemScore{
		{ItemID: uuid.New(), People: 9, Score: 0},  // removed from the template
		{ItemID: id(5), People: 2, Score: 0},       // too few people
		{ItemID: id(4), People: 3, Score: 0.9},     // last
		{ItemID: id(3), People: 4, Score: 0.3},     // more people wins a tie
		{ItemID: id(2), People: 3, Score: 0.3},     // then the order of the template
		{ItemID: id(1), People: 3, Score: a + b},   // 0.30000000000000004 is the same score
		{ItemID: id(0), People: 3, Score: 0.29999}, // first
	})
	want := []uuid.UUID{id(0), id(3), id(1), id(2), id(4)}
	order := make([]uuid.UUID, len(got))
	for i, e := range got {
		order[i] = e.ItemID
		if e.TierID != nil || e.Position != i+1 {
			t.Errorf("entry %d = %+v", i, e)
		}
	}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}

	// Places start from 1 in every tier.
	tpl = ratingTemplate(3, 2)
	got = Rating(tpl, []ItemScore{
		{ItemID: id(0), People: 3, Score: 1}, {ItemID: id(1), People: 3, Score: 0.1}, {ItemID: id(2), People: 3, Score: 0},
	})
	if len(got) != 3 || got[0].ItemID != id(2) || got[0].Position != 1 || got[1].Position != 2 ||
		got[2].Position != 1 || *got[2].TierID != tpl.Tiers[1].ID {
		t.Fatalf("places inside tiers = %+v", got)
	}
}
