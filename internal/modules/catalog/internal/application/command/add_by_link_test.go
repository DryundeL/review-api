package command

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/domain"
)

const steamLink = "https://store.steampowered.com/app/620/"

type fakeUltimate struct {
	yes bool
	err error
}

func (f fakeUltimate) IsUltimate(context.Context, uuid.UUID) (bool, error) { return f.yes, f.err }

type fakeSource struct {
	calls int
	err   error
	typ   string
}

func (f *fakeSource) Fetch(_ context.Context, link domain.SourceLink) (domain.Draft, error) {
	f.calls++
	return domain.Draft{Title: "Portal 2", Type: f.typ, ReleaseStatus: "completed", ExternalSource: string(link.Site), ExternalID: link.ID}, f.err
}

type fakeDrafts map[domain.SourceLink]domain.Draft

func (f fakeDrafts) Get(_ context.Context, link domain.SourceLink) (domain.Draft, bool) {
	draft, ok := f[link]
	return draft, ok
}

func (f fakeDrafts) Put(_ context.Context, link domain.SourceLink, draft domain.Draft) {
	f[link] = draft
}

type fakeLimiter struct {
	left int
	err  error
	used int
}

func (f *fakeLimiter) Allow(context.Context, uuid.UUID) (bool, error) {
	f.used++
	return f.used <= f.left, f.err
}

type fakeCatalog struct {
	items    []ports.MediaObject
	similar  []ports.MediaObject
	added    int
	conflict bool
	saved    []domain.MediaObject
	locked   uuid.UUID
}

func (f *fakeCatalog) ByExternal(_ context.Context, source, id string) (ports.MediaObject, error) {
	for _, item := range f.items {
		if item.ExternalSource == source && item.ExternalID == id {
			return item, nil
		}
	}
	return ports.MediaObject{}, contract.ErrNotFound
}

func (f *fakeCatalog) SameName(context.Context, string, string, string, int) ([]ports.MediaObject, error) {
	return f.similar, nil
}

func (f *fakeCatalog) LockAdder(_ context.Context, userID uuid.UUID) error {
	f.locked = userID
	return nil
}

func (f *fakeCatalog) AddedToday(context.Context, uuid.UUID) (int, error) { return f.added, nil }

func (f *fakeCatalog) Save(_ context.Context, item domain.MediaObject) error {
	if f.conflict {
		// Somebody added the title a moment earlier.
		f.items = append(f.items, ports.MediaObject{ID: uuid.New(), ExternalSource: item.ExternalSource, ExternalID: item.ExternalID})
		return contract.FieldError{Field: "external", Index: -1}
	}
	f.saved = append(f.saved, item)
	return nil
}

type adding struct {
	catalog *fakeCatalog
	source  *fakeSource
	limiter *fakeLimiter
	pub     *fakePublisher
	deps    AddByLinkDependencies
}

func newAdding() *adding {
	a := &adding{catalog: &fakeCatalog{}, source: &fakeSource{typ: "game"}, limiter: &fakeLimiter{left: 30}, pub: &fakePublisher{}}
	a.deps = AddByLinkDependencies{
		Reader: a.catalog, Writer: a.catalog, Tx: &fakeTx{}, Types: fakeTypes{}, Publisher: a.pub,
		Ultimate: fakeUltimate{yes: true}, Source: a.source, Drafts: fakeDrafts{}, Limiter: a.limiter,
	}
	return a
}

func (a *adding) handler() *AddByLinkHandler { return NewAddByLinkHandler(a.deps) }

func reason(err error) string {
	var field contract.FieldError
	errors.As(err, &field)
	return field.Reason
}

func TestLookupChecksTheSubscriptionFirst(t *testing.T) {
	a := newAdding()
	a.deps.Ultimate = fakeUltimate{}
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink); reason(err) != contract.ReasonUltimateRequired {
		t.Error(err)
	}
	if _, _, err := a.handler().Add(context.Background(), uuid.New(), steamLink); reason(err) != contract.ReasonUltimateRequired {
		t.Error(err)
	}
	broken := errors.New("no database")
	a.deps.Ultimate = fakeUltimate{err: broken}
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink); !errors.Is(err, broken) {
		t.Error(err)
	}
	if a.source.calls != 0 || a.limiter.used != 0 {
		t.Error("the source was asked")
	}
}

func TestLookupLimits(t *testing.T) {
	a := newAdding()
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), "https://example.org/x"); reason(err) != contract.ReasonUnsupportedSite || a.limiter.used != 0 {
		t.Errorf("%v, used %d", err, a.limiter.used)
	}
	a.limiter.left = 0
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink); !errors.Is(err, contract.ErrRateLimited) {
		t.Error(err)
	}
	a.limiter.err = errors.New("no redis")
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink); !errors.Is(err, contract.ErrSourceUnavailable) {
		t.Error(err)
	}
	if a.source.calls != 0 {
		t.Error("the source was asked")
	}
}

func TestLookupOfAnExistingTitle(t *testing.T) {
	a := newAdding()
	known := ports.MediaObject{ID: uuid.New(), ExternalSource: "steam", ExternalID: "620"}
	a.catalog.items = []ports.MediaObject{known}
	found, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink)
	if err != nil || found.Existing == nil || found.Existing.ID != known.ID || found.Candidate != nil || a.source.calls != 0 {
		t.Errorf("%+v %v, calls %d", found, err, a.source.calls)
	}
	a.catalog.added = 10
	item, created, err := a.handler().Add(context.Background(), uuid.New(), steamLink)
	if err != nil || created || item.ID != known.ID {
		t.Errorf("%+v %v %v", item, created, err)
	}
}

func TestLookupThenAdd(t *testing.T) {
	a := newAdding()
	a.catalog.similar = []ports.MediaObject{{Title: "Portal 2"}}
	h, userID := a.handler(), uuid.New()
	found, err := h.Lookup(context.Background(), userID, steamLink)
	if err != nil || found.Existing != nil || found.Candidate == nil || found.Candidate.Title != "Portal 2" || len(found.Similar) != 1 {
		t.Fatalf("%+v %v", found, err)
	}
	if len(a.catalog.saved) != 0 {
		t.Error("a look-up saves nothing")
	}
	item, created, err := h.Add(context.Background(), userID, steamLink)
	if err != nil || !created || item.Title != "Portal 2" || a.source.calls != 1 || a.pub.count != 1 {
		t.Errorf("%+v %v %v, calls %d, events %d", item, created, err, a.source.calls, a.pub.count)
	}
	if saved := a.catalog.saved[0]; saved.CreatedBy == nil || *saved.CreatedBy != userID || a.catalog.locked != userID {
		t.Errorf("saved %+v", saved)
	}
}

func TestAddWithoutALookupAsksTheSource(t *testing.T) {
	a := newAdding()
	a.source.err = contract.ErrSourceUnavailable
	if _, _, err := a.handler().Add(context.Background(), uuid.New(), steamLink); !errors.Is(err, contract.ErrSourceUnavailable) {
		t.Error(err)
	}
	a.source.err = nil
	if _, created, err := a.handler().Add(context.Background(), uuid.New(), steamLink); err != nil || !created || a.source.calls != 2 {
		t.Errorf("%v %v: a failed read must not be kept, calls %d", created, err, a.source.calls)
	}
}

func TestAddLimitAndRace(t *testing.T) {
	a := newAdding()
	a.catalog.added = 10
	if _, _, err := a.handler().Add(context.Background(), uuid.New(), steamLink); !errors.Is(err, contract.ErrTitlesLimit) || a.pub.count != 0 {
		t.Error(err)
	}
	a.catalog.added, a.catalog.conflict = 9, true
	item, created, err := a.handler().Add(context.Background(), uuid.New(), steamLink)
	if err != nil || created || item.ID == uuid.Nil || a.pub.count != 0 {
		t.Errorf("%+v %v %v", item, created, err)
	}
}

func TestLookupOfAnInactiveType(t *testing.T) {
	a := newAdding()
	a.deps.Types = fakeTypes{err: contract.FieldError{Field: "type"}}
	if _, err := a.handler().Lookup(context.Background(), uuid.New(), steamLink); reason(err) != contract.ReasonUnsupportedKind {
		t.Error(err)
	}
}
