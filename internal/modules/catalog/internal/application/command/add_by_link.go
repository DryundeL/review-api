package command

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/platform/transaction"
)

const (
	maxAddedPerDay = 10
	maxSimilar     = 3
)

type AddByLinkDependencies struct {
	Reader    ports.LinkReader
	Writer    ports.AddingWriter
	Tx        transaction.Manager
	Types     ports.TypeChecker
	Publisher ports.Publisher
	Ultimate  ports.Ultimate
	Source    ports.Source
	Drafts    ports.Drafts
	Limiter   ports.LookupLimiter
}

// AddByLinkHandler lets subscribers add titles. Only the link comes from the person, all the
// rest is read from the source.
type AddByLinkHandler struct{ d AddByLinkDependencies }

func NewAddByLinkHandler(deps AddByLinkDependencies) *AddByLinkHandler {
	return &AddByLinkHandler{d: deps}
}

// Lookup shows what a link leads to and changes nothing.
func (h *AddByLinkHandler) Lookup(ctx context.Context, userID uuid.UUID, url string) (ports.Lookup, error) {
	existing, item, err := h.resolve(ctx, userID, url)
	if err != nil || existing != nil {
		return ports.Lookup{Existing: existing}, err
	}
	similar, err := h.d.Reader.SameName(ctx, item.Type, item.Title, item.OriginalTitle, maxSimilar)
	if err != nil {
		return ports.Lookup{}, err
	}
	return ports.Lookup{Candidate: &item, Similar: similar}, nil
}

// Add puts the title into the catalog; created is false when it was already there.
func (h *AddByLinkHandler) Add(ctx context.Context, userID uuid.UUID, url string) (ports.MediaObject, bool, error) {
	existing, item, err := h.resolve(ctx, userID, url)
	if err != nil {
		return ports.MediaObject{}, false, err
	}
	if existing != nil {
		return *existing, false, nil
	}
	item.CreatedBy = &userID
	err = h.d.Tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		if err := h.d.Writer.LockAdder(txCtx, userID); err != nil {
			return err
		}
		added, err := h.d.Writer.AddedToday(txCtx, userID)
		if err != nil {
			return err
		}
		if added >= maxAddedPerDay {
			return contract.ErrTitlesLimit
		}
		if err := h.d.Writer.Save(txCtx, item); err != nil {
			return err
		}
		return publishCreated(txCtx, h.d.Publisher, item)
	})
	if err == nil {
		return toPort(item), true, nil
	}
	// The same title may have been added a moment earlier, by a second press as well.
	var field contract.FieldError
	if errors.Is(err, contract.ErrTitlesLimit) || (errors.As(err, &field) && field.Field == "external") {
		if existing, findErr := h.d.Reader.ByExternal(ctx, item.ExternalSource, item.ExternalID); findErr == nil {
			return existing, false, nil
		}
	}
	return ports.MediaObject{}, false, fmt.Errorf("add media object: %w", err)
}

// resolve returns either a title of the catalog or a checked new one.
func (h *AddByLinkHandler) resolve(ctx context.Context, userID uuid.UUID, url string) (*ports.MediaObject, domain.MediaObject, error) {
	ultimate, err := h.d.Ultimate.IsUltimate(ctx, userID)
	if err != nil {
		return nil, domain.MediaObject{}, fmt.Errorf("check the subscription: %w", err)
	}
	if !ultimate {
		return nil, domain.MediaObject{}, contract.RefuseLink(contract.ReasonUltimateRequired)
	}
	link, err := domain.ParseSourceLink(url)
	if err != nil {
		return nil, domain.MediaObject{}, err
	}
	// Some sites are the sources themselves, so a known title is found without asking them.
	if existing, err := h.existing(ctx, string(link.Site), link.ID); err != nil || existing != nil {
		return existing, domain.MediaObject{}, err
	}
	draft, err := h.read(ctx, userID, link)
	if err != nil {
		return nil, domain.MediaObject{}, err
	}
	item, err := domain.NewImported(draft)
	if err != nil {
		return nil, domain.MediaObject{}, fmt.Errorf("%w: %s %s: %w", contract.ErrSourceUnavailable, link.Site, link.ID, err)
	}
	if existing, err := h.existing(ctx, item.ExternalSource, item.ExternalID); err != nil || existing != nil {
		return existing, domain.MediaObject{}, err
	}
	if err := h.d.Types.RequireActive(ctx, []string{item.Type}); err != nil {
		var field contract.FieldError
		if errors.As(err, &field) {
			return nil, domain.MediaObject{}, contract.RefuseLink(contract.ReasonUnsupportedKind)
		}
		return nil, domain.MediaObject{}, err
	}
	return nil, item, nil
}

func (h *AddByLinkHandler) existing(ctx context.Context, source, id string) (*ports.MediaObject, error) {
	item, err := h.d.Reader.ByExternal(ctx, source, id)
	if errors.Is(err, contract.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (h *AddByLinkHandler) read(ctx context.Context, userID uuid.UUID, link domain.SourceLink) (domain.Draft, error) {
	if draft, ok := h.d.Drafts.Get(ctx, link); ok {
		return draft, nil
	}
	allowed, err := h.d.Limiter.Allow(ctx, userID)
	if err != nil {
		// Without the count one person could make us flood the sources.
		return domain.Draft{}, fmt.Errorf("%w: limiter: %w", contract.ErrSourceUnavailable, err)
	}
	if !allowed {
		return domain.Draft{}, contract.ErrRateLimited
	}
	draft, err := h.d.Source.Fetch(ctx, link)
	if err != nil {
		return domain.Draft{}, err
	}
	h.d.Drafts.Put(ctx, link, draft)
	return draft, nil
}
