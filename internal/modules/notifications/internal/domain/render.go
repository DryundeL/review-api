package domain

import (
	"regexp"
	"strconv"
	"strings"

	"review-api/internal/platform/i18n"
)

// Notification types; names match notification_types.name.
const (
	TypeLike           = "like"
	TypeListLike       = "list_like"
	TypeBattleVote     = "battle_vote"
	TypeComment        = "comment"
	TypeCommentReply   = "comment_reply"
	TypeFollow         = "follow"
	TypeFollowRequest  = "follow_request"
	TypeFollowApproved = "follow_approved"
	TypeAchievement    = "achievement"
)

// Types lists every type a user can turn on and off.
var Types = []string{
	TypeLike, TypeListLike, TypeBattleVote, TypeComment, TypeCommentReply,
	TypeFollow, TypeFollowRequest, TypeFollowApproved, TypeAchievement,
}

// Facts are what a text is built from.
type Facts struct {
	Type string
	// Actor is the display name of the latest person; empty when the account is gone.
	Actor string
	// Subject is the title of the review, top or achievement, or the question of the battle.
	Subject string
	// Count is the number of people in the card, for TypeBattleVote the votes in the battle,
	// for TypeAchievement the achievements.
	Count int
}

// Title is the short heading of a notification.
func Title(l i18n.Locale, f Facts) string {
	switch f.Type {
	case TypeLike:
		return i18n.Pick(l, "Лайк обзору", "Review like")
	case TypeListLike:
		return i18n.Pick(l, "Лайк топу", "Top like")
	case TypeBattleVote:
		return i18n.Pick(l, "Голоса в битве", "Battle votes")
	case TypeComment:
		return i18n.Pick(l, "Комментарий", "Comment")
	case TypeCommentReply:
		return i18n.Pick(l, "Ответ", "Reply")
	case TypeFollow:
		if f.Count > 1 {
			return i18n.Pick(l, "Новые подписчики", "New followers")
		}
		return i18n.Pick(l, "Новый подписчик", "New follower")
	case TypeFollowRequest:
		return i18n.Pick(l, "Заявка на подписку", "Follow request")
	case TypeFollowApproved:
		return i18n.Pick(l, "Заявка принята", "Request accepted")
	case TypeAchievement:
		if f.Count > 1 {
			return i18n.Pick(l, "Новые достижения", "New achievements")
		}
		return i18n.Pick(l, "Новое достижение", "New achievement")
	default:
		return i18n.Pick(l, "Уведомление", "Notification")
	}
}

// Body is the full sentence of a notification. It starts with the actor except for battle votes,
// which are anonymous, and achievements, which have none.
func Body(l i18n.Locale, f Facts) string {
	if l == i18n.EN {
		return bodyEN(f)
	}
	return bodyRU(f)
}

func bodyRU(f Facts) string {
	who := f.Actor
	if who == "" {
		who = "Кто-то"
	}
	// verb agrees with the number of people; the present tense needs no gender.
	verb := func(one, many string) string {
		if f.Count > 1 {
			return who + " и ещё " + strconv.Itoa(f.Count-1) + " " + many
		}
		return who + " " + one
	}
	object := func(named, unnamed string) string {
		if f.Subject == "" {
			return " " + unnamed
		}
		return " " + named + " «" + f.Subject + "»"
	}
	switch f.Type {
	case TypeLike:
		return verb("ставит лайк", "ставят лайк") + object("обзору", "вашему обзору")
	case TypeListLike:
		return verb("ставит лайк", "ставят лайк") + object("топу", "вашему топу")
	case TypeBattleVote:
		if f.Count <= 1 {
			return "В" + object("битве", "вашей битве") + " первый голос"
		}
		return "В" + object("битве", "вашей битве") + " уже " + strconv.Itoa(f.Count) + " " + pluralRU(f.Count, "голос", "голоса", "голосов")
	case TypeComment:
		return who + " комментирует" + object("обзор", "ваш обзор")
	case TypeCommentReply:
		return who + " отвечает на ваш комментарий"
	case TypeFollow:
		return verb("подписывается на вас", "подписываются на вас")
	case TypeFollowRequest:
		return who + " хочет подписаться на вас"
	case TypeFollowApproved:
		return who + " принимает вашу заявку"
	case TypeAchievement:
		text := "Получено" + object("достижение", "новое достижение")
		if f.Count > 1 {
			text += " и ещё " + strconv.Itoa(f.Count-1)
		}
		return text
	default:
		return "Новое уведомление"
	}
}

func bodyEN(f Facts) string {
	who := f.Actor
	if who == "" {
		who = "Someone"
	}
	people := who
	switch {
	case f.Count == 2:
		people += " and 1 other"
	case f.Count > 2:
		people += " and " + strconv.Itoa(f.Count-1) + " others"
	}
	subject := ""
	if f.Subject != "" {
		subject = " “" + f.Subject + "”"
	}
	switch f.Type {
	case TypeLike:
		return people + " liked your review" + subject
	case TypeListLike:
		return people + " liked your top" + subject
	case TypeBattleVote:
		if f.Count <= 1 {
			return "First vote in your battle" + subject
		}
		return strconv.Itoa(f.Count) + " votes in your battle" + subject
	case TypeComment:
		return who + " commented on your review" + subject
	case TypeCommentReply:
		return who + " replied to your comment"
	case TypeFollow:
		return people + " followed you"
	case TypeFollowRequest:
		return who + " wants to follow you"
	case TypeFollowApproved:
		return who + " accepted your follow request"
	case TypeAchievement:
		text := "New achievement unlocked"
		if subject != "" {
			text = "Achievement unlocked:" + subject
		}
		if f.Count > 1 {
			text += " and " + strconv.Itoa(f.Count-1) + " more"
		}
		return text
	default:
		return "New notification"
	}
}

func pluralRU(n int, one, few, many string) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return few
	default:
		return many
	}
}

const (
	maxExcerptRunes = 140
	hiddenSpoiler   = "▒▒▒"
)

// spoilerMarkup also matches a spoiler that is never closed: hiding too much is the safe side.
var spoilerMarkup = regexp.MustCompile(`(?s)\|\|.+?(\|\||$)`)

// Excerpt is the beginning of a comment on one line, with ||spoilers|| hidden.
func Excerpt(text string) string {
	text = spoilerMarkup.ReplaceAllString(text, hiddenSpoiler)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= maxExcerptRunes {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:maxExcerptRunes-1])) + "…"
}
