package command

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/modules/battles/internal/domain"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/platform/transaction"
)

// MaxPerDay bounds battles of one author in 24 hours: each goes straight to the public feed.
const MaxPerDay = 20

// OptionInput is a catalog work (MediaObject), whose title and poster can be replaced by Title
// and ImageID, or a manual option with both.
type OptionInput struct {
	Title       string
	ImageID     *uuid.UUID
	MediaObject *catalogcontract.Key
}

type CreateHandler struct {
	repo      ports.Writer
	catalog   ports.Catalog
	images    ports.Images
	ultimate  ports.Ultimate // nil: everyone is an ordinary author
	publisher ports.Publisher
	tx        transaction.Manager
}

func NewCreateHandler(
	repo ports.Writer, catalog ports.Catalog, images ports.Images, ultimate ports.Ultimate, publisher ports.Publisher, tx transaction.Manager,
) *CreateHandler {
	return &CreateHandler{repo: repo, catalog: catalog, images: images, ultimate: ultimate, publisher: publisher, tx: tx}
}

// Handle publishes a battle and returns its id. Images are attached in the same transaction,
// so a rejected battle leaves the uploads unattached. A nil durationDays means no end.
func (h *CreateHandler) Handle(
	ctx context.Context, authorID uuid.UUID, question string, in []OptionInput, durationDays *int,
) (uuid.UUID, error) {
	if h == nil || h.repo == nil || h.catalog == nil || h.images == nil || h.publisher == nil || h.tx == nil || authorID == uuid.Nil {
		return uuid.Nil, contract.ErrInvalid
	}
	// Bound the input before any lookup; the domain repeats the check.
	if err := domain.CheckOptionCount(len(in)); err != nil {
		return uuid.Nil, err
	}
	days := 0
	if durationDays != nil {
		days = *durationDays
		if err := domain.CheckDuration(days); err != nil {
			return uuid.Nil, err
		}
	}
	if err := h.checkUltimate(ctx, authorID, len(in), days); err != nil {
		return uuid.Nil, err
	}
	options := make([]domain.Option, 0, len(in))
	for i, o := range in {
		option, err := h.option(ctx, i, o)
		if err != nil {
			return uuid.Nil, err
		}
		options = append(options, option)
	}
	id, now := uuid.New(), time.Now()
	err := h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		if err := h.repo.LockAuthor(txCtx, authorID); err != nil {
			return err
		}
		n, err := h.repo.CountSince(txCtx, authorID, now.Add(-24*time.Hour))
		if err != nil {
			return err
		}
		if n >= MaxPerDay {
			return contract.ErrQuotaExceeded
		}
		for i := range options {
			if err := h.attach(txCtx, authorID, i, &options[i]); err != nil {
				return err
			}
		}
		b, err := domain.New(id, authorID, question, options, days, now)
		if err != nil {
			return err
		}
		if err := h.repo.Insert(txCtx, b); err != nil {
			return err
		}
		return h.publisher.Publish(txCtx, contract.EventPublished, id.String(), map[string]string{
			"id": id.String(), "authorId": authorID.String(),
		})
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("create battle: %w", err)
	}
	return id, nil
}

// checkUltimate asks for the subscription only when the battle needs it.
func (h *CreateHandler) checkUltimate(ctx context.Context, authorID uuid.UUID, options, days int) error {
	if options <= domain.FreeOptions && days == 0 {
		return nil
	}
	if h.ultimate != nil {
		active, err := h.ultimate.IsUltimate(ctx, authorID)
		if err != nil {
			return fmt.Errorf("ultimate lookup: %w", err)
		}
		if active {
			return nil
		}
	}
	if options > domain.FreeOptions {
		return contract.Field("options", contract.ReasonUltimateRequired)
	}
	return contract.Field("durationDays", contract.ReasonUltimateRequired)
}

// option copies title and poster of a catalog work, unless the author gave their own title.
func (h *CreateHandler) option(ctx context.Context, i int, in OptionInput) (domain.Option, error) {
	out := domain.Option{ID: uuid.New(), Title: in.Title, ImageID: in.ImageID, MediaObject: in.MediaObject}
	if in.MediaObject == nil {
		return out, nil
	}
	work, err := h.catalog.Work(ctx, *in.MediaObject)
	if errors.Is(err, contract.ErrNotFound) {
		return out, contract.FieldAt("options.mediaObjectId", i, contract.ReasonInvalid)
	}
	if err != nil {
		return out, fmt.Errorf("battle option work: %w", err)
	}
	if strings.TrimSpace(out.Title) == "" {
		out.Title = work.Title
	}
	out.ImageURL = work.PosterURL
	return out, nil
}

func (h *CreateHandler) attach(ctx context.Context, authorID uuid.UUID, i int, o *domain.Option) error {
	if o.ImageID == nil {
		return nil
	}
	img, err := h.images.Attach(ctx, authorID, *o.ImageID)
	if errors.Is(err, contract.ErrNotFound) {
		return contract.FieldAt("options.imageId", i, contract.ReasonInvalid)
	}
	if err != nil {
		return err
	}
	if img.SizeBytes > domain.MaxImageBytes {
		return contract.FieldAt("options.imageId", i, contract.ReasonTooLarge)
	}
	o.ImageURL = img.URL
	return nil
}
