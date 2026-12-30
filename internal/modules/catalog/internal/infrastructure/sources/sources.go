package sources

import (
	"context"
	"errors"
	"time"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

// lookupTimeout leaves time to answer within the 15 seconds the HTTP server gives a request.
const lookupTimeout = 12 * time.Second

const (
	statusAnnounced = "announced"
	statusOngoing   = "ongoing"
	statusCompleted = "completed"
	statusHiatus    = "hiatus"
)

type Sources struct {
	client *client

	// Addresses are fields only for tests.
	shikimori   string
	steam       string
	openLibrary string
}

// New makes a reader that introduces itself with the address of the site, as the sources ask.
func New(siteURL string) *Sources {
	return &Sources{
		client:      newClient(siteURL),
		shikimori:   "https://shikimori.io",
		steam:       "https://api.steampowered.com",
		openLibrary: "https://openlibrary.org",
	}
}

// Fetch reads a title. The draft fits the rules of the catalog but still has to pass them.
func (s *Sources) Fetch(ctx context.Context, link domain.SourceLink) (domain.Draft, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	draft, err := s.fetch(ctx, link)
	if errors.Is(err, errNotFound) {
		return domain.Draft{}, contract.RefuseLink(contract.ReasonNotFound)
	}
	if err != nil {
		return domain.Draft{}, err
	}
	return draft.Fit(), nil
}

func (s *Sources) fetch(ctx context.Context, link domain.SourceLink) (domain.Draft, error) {
	switch link.Site {
	case domain.SiteMALAnime:
		return s.anime(ctx, link.ID)
	case domain.SiteMALManga:
		return s.manga(ctx, link.ID)
	case domain.SiteSteam:
		return s.game(ctx, link.ID)
	case domain.SiteOpenLibraryWork:
		return s.work(ctx, link.ID)
	case domain.SiteOpenLibraryBook:
		return s.edition(ctx, link.ID)
	default:
		return domain.Draft{}, contract.RefuseLink(contract.ReasonUnsupportedSite)
	}
}
