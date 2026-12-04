package reviewshttp

import (
	"encoding/json"
	"testing"

	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/platform/i18n"
)

func TestTypeResponsesIncludeImageURL(t *testing.T) {
	const url = "/storage/review-types/manga.webp"
	item := ports.Type{Code: "manga", Label: "Манга", ImageURL: url, IsActive: true}
	for name, response := range map[string]typeResponse{
		"public": publicTypes([]ports.Type{item}, i18n.RU)[0],
		"admin":  adminType(item),
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(data, &body); err != nil {
				t.Fatal(err)
			}
			if body["imageUrl"] != url {
				t.Fatalf("imageUrl = %v, want %s", body["imageUrl"], url)
			}
		})
	}
}

func TestPublicTypesLocalizeLabel(t *testing.T) {
	items := []ports.Type{{Code: "manga", Label: "Манга", LabelEn: "Manga"}, {Code: "custom", Label: "Своё"}}
	en := publicTypes(items, i18n.EN)
	if en[0].Label != "Manga" || en[1].Label != "Своё" || en[0].LabelEn != nil {
		t.Fatalf("en = %+v", en)
	}
	if ru := publicTypes(items, i18n.RU); ru[0].Label != "Манга" {
		t.Fatalf("ru = %+v", ru)
	}
}

func TestStatusItemsLocalizeLabel(t *testing.T) {
	items := []StatusItem{{Code: "draft", Label: "Черновик", LabelEn: "Draft"}}
	if got := statusItems(items, i18n.EN)[0].Label; got != "Draft" {
		t.Fatalf("got %q", got)
	}
	if got := statusItems(items, i18n.RU)[0].Label; got != "Черновик" {
		t.Fatalf("got %q", got)
	}
}
