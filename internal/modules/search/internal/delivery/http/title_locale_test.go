package searchhttp

import (
	"testing"

	"review-api/internal/modules/search/internal/application/ports"
	"review-api/internal/platform/i18n"
)

func TestMediaTitlesAreLocalized(t *testing.T) {
	ref := ports.MediaRef{Title: "Берсерк", OriginalTitle: "Berserk", Type: "manga"}
	if got := mediaRefToJSON(i18n.EN, ref).Title; got != "Berserk" {
		t.Fatalf("ref en = %q", got)
	}
	if got := mediaRefToJSON(i18n.RU, ref).Title; got != "Берсерк" {
		t.Fatalf("ref ru = %q", got)
	}
	hit := ports.MediaHit{Title: "Берсерк", OriginalTitle: "Berserk", Type: "manga"}
	if got := mediaHitToJSON(i18n.EN, hit).Title; got != "Berserk" {
		t.Fatalf("hit en = %q", got)
	}
	hit.OriginalTitle = ""
	if got := mediaHitToJSON(i18n.EN, hit).Title; got != "Берсерк" {
		t.Fatalf("hit en empty original = %q", got)
	}
	tr := ports.MediaTrend{Title: "Берсерк", OriginalTitle: "Berserk"}
	if got := mediaTrendToJSON(i18n.EN, tr).Title; got != "Berserk" {
		t.Fatalf("trend en = %q", got)
	}
}
