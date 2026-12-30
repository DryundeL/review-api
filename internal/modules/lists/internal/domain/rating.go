package domain

import (
	"cmp"
	"math"
	"slices"

	"github.com/google/uuid"
)

const (
	// MinRatingTops is how many people must place an item before the common rating shows it.
	MinRatingTops = 3
	// MaxRatingTops bounds the work of one rating: only the newest tops count.
	MaxRatingTops = 1000
)

// ItemScore is the average place of an item in the counted tops: 0 is the best, 1 the worst.
type ItemScore struct {
	ItemID uuid.UUID
	People int // who placed the item
	Score  float64
}

// Rating places the scored items on the current board of the template, best first. Items of older
// versions that are no longer in the template and items placed by too few people are left out.
func Rating(t Template, scores []ItemScore) []Entry {
	order := make(map[uuid.UUID]int, len(t.Items))
	for i, it := range t.Items {
		order[it.ID] = i
	}
	ranked := make([]ItemScore, 0, len(scores))
	for _, s := range scores {
		if _, ok := order[s.ItemID]; !ok || s.People < MinRatingTops {
			continue
		}
		s.Score = math.Round(s.Score*1e9) / 1e9 // equal averages may differ in the last bits
		ranked = append(ranked, s)
	}
	slices.SortFunc(ranked, func(a, b ItemScore) int {
		return cmp.Or(cmp.Compare(a.Score, b.Score), cmp.Compare(b.People, a.People), cmp.Compare(order[a.ItemID], order[b.ItemID]))
	})
	entries := make([]Entry, 0, len(ranked))
	places := make([]int, max(len(t.Tiers), 1))
	for _, s := range ranked {
		e, tier := Entry{ItemID: s.ItemID}, 0
		if len(t.Tiers) > 0 {
			// The nearest tier; a score exactly between two goes to the lower one.
			tier = int(math.Floor(s.Score*float64(len(t.Tiers)-1) + 0.5 + 1e-6))
			e.TierID = &t.Tiers[tier].ID
		}
		places[tier]++
		e.Position = places[tier]
		entries = append(entries, e)
	}
	return entries
}
