package feedhttp

import (
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/feed/internal/application/ports"
	"review-api/internal/platform/i18n"
)

func TestMediaJSONLocalizesTitle(t *testing.T) {
	mo := ports.MediaObjectRef{ID: uuid.New(), Title: "Берсерк", OriginalTitle: "Berserk", Type: "manga"}
	if got := mediaJSON(i18n.EN, mo).Title; got != "Berserk" {
		t.Fatalf("en title = %q", got)
	}
	if got := mediaJSON(i18n.RU, mo).Title; got != "Берсерк" {
		t.Fatalf("ru title = %q", got)
	}
	mo.OriginalTitle = ""
	if got := mediaJSON(i18n.EN, mo).Title; got != "Берсерк" {
		t.Fatalf("en without original = %q", got)
	}
}
