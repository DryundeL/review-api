package command

import (
	"net/url"
	"strings"

	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
	"review-api/internal/platform/i18n"
)

// Links builds the button that opens the page of a notification in the Mini App.
// The zero value builds none.
type Links struct {
	base *url.URL
}

// NewLinks takes the public address of the Mini App. Telegram accepts only https there, so
// anything else gives pushes without a button instead of pushes Telegram rejects.
func NewLinks(miniAppURL string) Links {
	base, err := url.Parse(strings.TrimSpace(miniAppURL))
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil {
		return Links{}
	}
	return Links{base: base}
}

type inlineKeyboard struct {
	Rows [][]inlineButton `json:"inline_keyboard"`
}

type inlineButton struct {
	Text   string `json:"text"`
	WebApp webApp `json:"web_app"`
}

type webApp struct {
	URL string `json:"url"`
}

// markup returns an untyped nil without a button: the bot client checks markup for nil.
func (l Links) markup(locale i18n.Locale, item ports.Notification) any {
	if l.base == nil {
		return nil
	}
	path, query := appPage(item)
	page := l.base.JoinPath(path)
	page.RawQuery, page.Fragment = query.Encode(), ""
	return inlineKeyboard{Rows: [][]inlineButton{{{
		Text:   i18n.Pick(locale, "Открыть", "Open"),
		WebApp: webApp{URL: page.String()},
	}}}}
}

// appPage is the frontend route of a notification, see docs/frontend-notifications.md.
func appPage(item ports.Notification) (string, url.Values) {
	query := url.Values{}
	switch {
	case item.TypeName == domain.TypeFollowRequest:
		query.Set("tab", "requests")
		return "/profile", query
	case item.TypeName == domain.TypeAchievement:
		return "/achievements", query
	case item.ReviewID != nil:
		if item.CommentID != nil {
			query.Set("commentId", item.CommentID.String())
			if item.ParentCommentID != nil {
				query.Set("parentCommentId", item.ParentCommentID.String())
			}
		}
		return "/reviews/" + item.ReviewID.String(), query
	case item.ResultID != nil:
		return "/list-results/" + item.ResultID.String(), query
	case item.BattleID != nil:
		return "/battles/" + item.BattleID.String(), query
	case item.ActorID != nil:
		return "/profiles/" + item.ActorID.String(), query
	default:
		return "/notifications", query
	}
}
