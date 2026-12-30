package read_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/domain"
	catalogread "review-api/internal/modules/catalog/internal/infrastructure/read"
	catalogwrite "review-api/internal/modules/catalog/internal/infrastructure/write"
	"review-api/internal/platform/transaction"
)

// steam answers with a game for every number.
type steam struct{}

func (steam) Fetch(_ context.Context, link domain.SourceLink) (domain.Draft, error) {
	return domain.Draft{Title: "Game " + link.ID, Type: "game", ReleaseStatus: "completed", ExternalSource: "steam", ExternalID: link.ID}, nil
}
func (steam) IsUltimate(context.Context, uuid.UUID) (bool, error) { return true, nil }
func (steam) Allow(context.Context, uuid.UUID) (bool, error)      { return true, nil }
func (steam) Get(context.Context, domain.SourceLink) (domain.Draft, bool) {
	return domain.Draft{}, false
}
func (steam) Put(context.Context, domain.SourceLink, domain.Draft) {}
func (steam) RequireActive(context.Context, []string) error        { return nil }

type events struct {
	mu  sync.Mutex
	ids []string
}

func (e *events) Publish(_ context.Context, _, id string, _ any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ids = append(e.ids, id)
	return nil
}

func adder(pool *pgxpool.Pool, published *events) *command.AddByLinkHandler {
	return command.NewAddByLinkHandler(command.AddByLinkDependencies{
		Reader: catalogread.NewRepository(pool), Writer: catalogwrite.NewRepository(pool), Tx: transaction.NewPgxManager(pool),
		Types: steam{}, Publisher: published, Ultimate: steam{}, Source: steam{}, Drafts: steam{}, Limiter: steam{},
	})
}

func gameLink(n int) string { return fmt.Sprintf("https://store.steampowered.com/app/%d/", n) }

func TestAddingLimitIntegration(t *testing.T) {
	pool := newPool(t)
	ctx, userID, published := context.Background(), uuid.New(), &events{}
	h := adder(pool, published)
	for n := 1; n <= 9; n++ {
		if item, created, err := h.Add(ctx, userID, gameLink(n)); err != nil || !created || *item.CreatedBy != userID {
			t.Fatal(n, created, err)
		}
	}
	// Two at once with one place left.
	errs := make([]error, 2)
	var group sync.WaitGroup
	for i := range errs {
		group.Go(func() { _, _, errs[i] = h.Add(ctx, userID, gameLink(100+i)) })
	}
	group.Wait()
	if passed := errs[0] == nil; passed == (errs[1] == nil) || !errors.Is(errors.Join(errs...), contract.ErrTitlesLimit) {
		t.Errorf("errors %v", errs)
	}
	if _, _, err := h.Add(ctx, userID, gameLink(200)); !errors.Is(err, contract.ErrTitlesLimit) {
		t.Error(err)
	}
	if _, created, err := h.Add(ctx, userID, gameLink(1)); err != nil || created {
		t.Errorf("an existing title is not opened over the limit: %v %v", created, err)
	}
	if _, created, err := h.Add(ctx, uuid.New(), gameLink(200)); err != nil || !created {
		t.Errorf("another person: %v %v", created, err)
	}
	if len(published.ids) != 11 {
		t.Errorf("%d events", len(published.ids))
	}
	if _, err := pool.Exec(ctx, `UPDATE games SET created_at = now() - interval '25 hours' WHERE external_id = '1'`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := h.Add(ctx, userID, gameLink(201)); err != nil || !created {
		t.Errorf("a day later: %v %v", created, err)
	}
}

func TestAddingOneTitleTogetherIntegration(t *testing.T) {
	pool := newPool(t)
	published := &events{}
	h := adder(pool, published)
	ids, news, errs := make([]uuid.UUID, 6), make([]bool, 6), make([]error, 6)
	var group sync.WaitGroup
	for i := range ids {
		group.Go(func() {
			item, created, err := h.Add(context.Background(), uuid.New(), gameLink(620))
			ids[i], news[i], errs[i] = item.ID, created, err
		})
	}
	group.Wait()
	created := 0
	for i := range ids {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Errorf("%d: %v %v", i, ids[i], errs[i])
		}
		if news[i] {
			created++
		}
	}
	if created != 1 || len(published.ids) == 0 {
		t.Errorf("created %d, events %d", created, len(published.ids))
	}
}

func TestSameNameIntegration(t *testing.T) {
	pool := newPool(t)
	ctx, writer, reader := context.Background(), catalogwrite.NewRepository(pool), catalogread.NewRepository(pool)
	film := newItem(t, "movie", "Брат")
	film.OriginalTitle = "Brother"
	for _, item := range []domain.MediaObject{film, newItem(t, "series", "Брат"), newItem(t, "movie", "Брат 2"), newItem(t, "movie", "100%")} {
		if err := writer.Save(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	for _, names := range [][2]string{{"БРАТ", ""}, {"Другое", "brother"}, {"Brother", "Брат"}} {
		found, err := reader.SameName(ctx, "movie", names[0], names[1], 3)
		if err != nil || len(found) != 1 || found[0].ID != film.ID {
			t.Errorf("%v: %+v %v", names, found, err)
		}
	}
	if found, err := reader.SameName(ctx, "movie", "%", "", 3); err != nil || len(found) != 0 {
		t.Errorf("a mask is taken for a name: %+v %v", found, err)
	}
	if _, err := reader.ByExternal(ctx, "steam", "1"); !errors.Is(err, contract.ErrNotFound) {
		t.Error(err)
	}
}
