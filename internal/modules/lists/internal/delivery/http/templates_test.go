package listshttp

import (
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/lists/contract"
	"review-api/internal/modules/lists/internal/domain"
)

func TestSaveTemplateBodyItems(t *testing.T) {
	t.Parallel()
	work := uuid.New()
	str := func(s string) *string { return &s }

	in, err := saveTemplateBody{Items: []itemBody{
		{Title: "manual"},
		{MediaObjectType: str("game"), MediaObjectID: str(work.String())},
	}}.input()
	if err != nil {
		t.Fatal(err)
	}
	if in.Items[0].MediaObject != nil {
		t.Fatalf("manual item got a catalog key: %+v", in.Items[0])
	}
	if got := in.Items[1].MediaObject; got == nil || *got != (catalogcontract.Key{Type: "game", ID: work}) {
		t.Fatalf("catalog key = %+v", got)
	}

	cases := map[string]struct {
		item   itemBody
		field  string
		reason string
	}{
		"id without type": {itemBody{MediaObjectID: str(work.String())}, "items.mediaObjectType", contract.ReasonRequired},
		"type without id": {itemBody{MediaObjectType: str("game")}, "items.mediaObjectId", contract.ReasonRequired},
		"unknown type":    {itemBody{MediaObjectType: str("anime"), MediaObjectID: str(work.String())}, "items.mediaObjectType", contract.ReasonInvalid},
		"malformed id":    {itemBody{MediaObjectType: str("game"), MediaObjectID: str("nope")}, "items.mediaObjectId", contract.ReasonInvalid},
		"nil id":          {itemBody{MediaObjectType: str("game"), MediaObjectID: str(uuid.Nil.String())}, "items.mediaObjectId", contract.ReasonInvalid},
	}
	for name, tc := range cases {
		_, err := saveTemplateBody{Items: []itemBody{{Title: "ok"}, tc.item}}.input()
		fe, ok := err.(contract.FieldError)
		if !ok || fe.Field != tc.field || fe.Index != 1 || fe.Reason != tc.reason {
			t.Fatalf("%s: err = %#v", name, err)
		}
	}
}

func TestItemsJSONCatalogKey(t *testing.T) {
	t.Parallel()
	work := uuid.New()
	items := itemsJSON([]domain.Item{
		{ID: uuid.New(), Title: "Dune", MediaObject: &catalogcontract.Key{Type: "movie", ID: work}},
		{ID: uuid.New(), Title: "manual"},
	}, false)
	if items[0].MediaObjectType == nil || *items[0].MediaObjectType != "movie" || items[0].MediaObjectID == nil || *items[0].MediaObjectID != work.String() {
		t.Fatalf("catalog item json = %+v", items[0])
	}
	if items[1].MediaObjectType != nil || items[1].MediaObjectID != nil {
		t.Fatalf("manual item json = %+v", items[1])
	}
}
