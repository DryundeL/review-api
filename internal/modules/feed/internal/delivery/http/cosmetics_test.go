package feedhttp

import (
	"review-api/internal/modules/feed/internal/application/ports"
	"review-api/internal/platform/i18n"
	"testing"
)

func TestFeedAuthorCosmeticsAreURLs(t *testing.T) {
	item := ports.Item{}
	item.Author.AvatarFrame = "frame_gold"
	item.Author.Backdrop = "backdrop_stars"
	got := itemJSON(i18n.RU, item).Author
	if got.AvatarFrame != "/storage/gamification/frame_gold.webp" || got.Backdrop != "/storage/gamification/backdrop_stars.webp" {
		t.Fatalf("author cosmetics = %+v", got)
	}
	empty := itemJSON(i18n.RU, ports.Item{}).Author
	if empty.AvatarFrame != "" || empty.Backdrop != "" {
		t.Fatalf("unset cosmetics = %+v", empty)
	}
}
