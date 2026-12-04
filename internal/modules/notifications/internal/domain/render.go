package domain

import (
	"strings"
	"unicode/utf8"
)

// RenderBody appends dynamic actor/review details to the type template text.
func RenderBody(baseText, actorLabel, reviewTitle string) string {
	baseText = strings.TrimSpace(baseText)
	actorLabel = strings.TrimSpace(actorLabel)
	reviewTitle = strings.TrimSpace(reviewTitle)

	var b strings.Builder
	b.WriteString(baseText)
	if actorLabel == "" && reviewTitle == "" {
		return b.String()
	}
	b.WriteString(": ")
	if actorLabel != "" {
		b.WriteString(actorLabel)
	}
	if reviewTitle != "" {
		if actorLabel != "" {
			b.WriteString(" · ")
		}
		b.WriteString("«")
		b.WriteString(reviewTitle)
		b.WriteString("»")
	}
	return truncateBody(b.String())
}

// LocalizeBody swaps the type template prefix of a stored body for its translation.
// Stored bodies are rendered from the Russian template; a body that no longer starts with it
// (the template was edited later) is returned unchanged.
func LocalizeBody(body, baseText, localizedBase string) string {
	baseText = strings.TrimSpace(baseText)
	localizedBase = strings.TrimSpace(localizedBase)
	if baseText == "" || localizedBase == "" {
		return body
	}
	rest, ok := strings.CutPrefix(body, baseText)
	if !ok {
		return body
	}
	return truncateBody(localizedBase + englishQuotes(rest))
}

// englishQuotes turns the trailing «review title» added by RenderBody into “review title”.
func englishQuotes(rest string) string {
	if !strings.HasSuffix(rest, "»") {
		return rest
	}
	start := -1
	if i := strings.LastIndex(rest, " · «"); i >= 0 {
		start = i + len(" · ")
	} else if strings.HasPrefix(rest, ": «") {
		start = len(": ")
	}
	if start < 0 {
		return rest
	}
	title := rest[start+len("«") : len(rest)-len("»")]
	return rest[:start] + "“" + title + "”"
}

func truncateBody(out string) string {
	if len(out) > 512 {
		end := 512
		for !utf8.RuneStart(out[end]) {
			end--
		}
		return out[:end]
	}
	return out
}
