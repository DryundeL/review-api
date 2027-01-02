package domain

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"review-api/internal/platform/i18n"
)

func TestBody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		facts  Facts
		ru, en string
	}{
		{Facts{TypeLike, "@ann", "Дюна", 1}, "@ann ставит лайк обзору «Дюна»", "@ann liked your review “Дюна”"},
		{Facts{TypeLike, "@ann", "Дюна", 2}, "@ann и ещё 1 ставят лайк обзору «Дюна»", "@ann and 1 other liked your review “Дюна”"},
		{Facts{TypeLike, "@ann", "Дюна", 5}, "@ann и ещё 4 ставят лайк обзору «Дюна»", "@ann and 4 others liked your review “Дюна”"},
		{Facts{TypeLike, "", "", 1}, "Кто-то ставит лайк вашему обзору", "Someone liked your review"},
		{Facts{TypeListLike, "@ann", "Топ", 1}, "@ann ставит лайк топу «Топ»", "@ann liked your top “Топ”"},
		{Facts{TypeBattleVote, "", "Кто?", 1}, "В битве «Кто?» первый голос", "First vote in your battle “Кто?”"},
		{Facts{TypeBattleVote, "", "Кто?", 2}, "В битве «Кто?» уже 2 голоса", "2 votes in your battle “Кто?”"},
		{Facts{TypeBattleVote, "", "Кто?", 11}, "В битве «Кто?» уже 11 голосов", "11 votes in your battle “Кто?”"},
		{Facts{TypeBattleVote, "", "Кто?", 12}, "В битве «Кто?» уже 12 голосов", "12 votes in your battle “Кто?”"},
		{Facts{TypeBattleVote, "", "Кто?", 21}, "В битве «Кто?» уже 21 голос", "21 votes in your battle “Кто?”"},
		{Facts{TypeComment, "@ann", "Дюна", 1}, "@ann комментирует обзор «Дюна»", "@ann commented on your review “Дюна”"},
		{Facts{TypeCommentReply, "@ann", "Дюна", 1}, "@ann отвечает на ваш комментарий", "@ann replied to your comment"},
		{Facts{TypeFollow, "@ann", "", 1}, "@ann подписывается на вас", "@ann followed you"},
		{Facts{TypeFollow, "@ann", "", 5}, "@ann и ещё 4 подписываются на вас", "@ann and 4 others followed you"},
		{Facts{TypeFollowRequest, "@ann", "", 1}, "@ann хочет подписаться на вас", "@ann wants to follow you"},
		{Facts{TypeFollowApproved, "@ann", "", 1}, "@ann принимает вашу заявку", "@ann accepted your follow request"},
		{Facts{TypeAchievement, "", "First review", 1}, "Получено достижение «First review»", "Achievement unlocked: “First review”"},
		{Facts{TypeAchievement, "", "First review", 3}, "Получено достижение «First review» и ещё 2", "Achievement unlocked: “First review” and 2 more"},
		{Facts{TypeAchievement, "", "", 1}, "Получено новое достижение", "New achievement unlocked"},
	} {
		if got := Body(i18n.RU, tc.facts); got != tc.ru {
			t.Errorf("ru: got %q want %q", got, tc.ru)
		}
		if got := Body(i18n.EN, tc.facts); got != tc.en {
			t.Errorf("en: got %q want %q", got, tc.en)
		}
	}
}

// The current app rejects the whole list when a title is longer than 128 or a body is longer
// than 1024 characters.
func TestEveryTypeHasTextsWithinLimits(t *testing.T) {
	t.Parallel()
	for _, name := range Types {
		f := Facts{Type: name, Actor: strings.Repeat("a", 64), Subject: strings.Repeat("я", 256), Count: 1_000_000}
		for _, l := range []i18n.Locale{i18n.RU, i18n.EN} {
			title, body := Title(l, f), Body(l, f)
			if title == "" || utf8.RuneCountInString(title) > 128 || body == "" || utf8.RuneCountInString(body) > 1024 {
				t.Errorf("%s/%s: title=%q body=%q", name, l, title, body)
			}
			if title == Title(l, Facts{}) || body == Body(l, Facts{}) {
				t.Errorf("%s/%s has no text of its own", name, l)
			}
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(Types)))) != len(Types) {
		t.Fatal("duplicate type")
	}
}

func TestExcerpt(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"  Привет,\n\n мир ":            "Привет, мир",
		"Финал: ||все\nумрут|| и ||x||": "Финал: ▒▒▒ и ▒▒▒",
		"Финал: ||все умрут":            "Финал: ▒▒▒",
		strings.Repeat("🙂", 140):        strings.Repeat("🙂", 140),
		strings.Repeat("🙂", 141):        strings.Repeat("🙂", 139) + "…",
	} {
		if got := Excerpt(in); got != want {
			t.Errorf("Excerpt(%q) = %q, want %q", in, got, want)
		}
	}
}
