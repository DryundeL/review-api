package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRenderBodyPreservesUnicodeWhenTruncated(t *testing.T) {
	got := RenderBody("Ответ", "@user", strings.Repeat("🙂", 256))
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) > 512 {
		t.Fatalf("invalid notification text: bytes=%d runes=%d", len(got), utf8.RuneCountInString(got))
	}
}

func TestRenderBody(t *testing.T) {
	t.Parallel()
	got := RenderBody("Новый лайк на ваш обзор", "@ann", "Neon")
	want := "Новый лайк на ваш обзор: @ann · «Neon»"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	got = RenderBody("Новый подписчик", "@bob", "")
	want = "Новый подписчик: @bob"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLocalizeBody(t *testing.T) {
	t.Parallel()
	const ru, en = "Новый лайк на ваш обзор", "New like on your review"
	cases := []struct{ body, want string }{
		{RenderBody(ru, "@ann", "Neon"), "New like on your review: @ann · “Neon”"},
		{RenderBody(ru, "", "Neon"), "New like on your review: “Neon”"},
		{RenderBody(ru, "@ann", ""), "New like on your review: @ann"},
		{RenderBody(ru, "", ""), en},
		// The Russian template was edited after the row was stored: keep the stored text.
		{"Старый текст: @ann", "Старый текст: @ann"},
	}
	for _, tc := range cases {
		if got := LocalizeBody(tc.body, ru, en); got != tc.want {
			t.Errorf("LocalizeBody(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
	if got := LocalizeBody("Новый подписчик: @bob", "Новый подписчик", ""); got != "Новый подписчик: @bob" {
		t.Fatalf("missing translation must keep body, got %q", got)
	}
}

func TestLocalizeBodyStaysWithinLimit(t *testing.T) {
	t.Parallel()
	body := RenderBody("Ответ", "@user", strings.Repeat("🙂", 256))
	got := LocalizeBody(body, "Ответ", strings.Repeat("Reply ", 20))
	if !utf8.ValidString(got) || len(got) > 512 {
		t.Fatalf("invalid text: bytes=%d", len(got))
	}
}
