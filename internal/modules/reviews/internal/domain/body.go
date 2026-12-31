package domain

import (
	"html"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	htmlparser "golang.org/x/net/html"

	"review-api/internal/modules/reviews/contract"
)

// MaxPhotos is how many photos one text may show.
const MaxPhotos = 10

// Photo is an uploaded image as the server knows it.
type Photo struct {
	URL    string
	Width  int
	Height int
}

// shortcut: /storage is MEDIA_PUBLIC_PREFIX written out, pass the prefix in if it ever changes.
var photoSrcRE = regexp.MustCompile(`^/storage/images/([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\.(?:jpg|png|webp)$`)

// parseBody normalizes whitelisted HTML. The limit counts code points of decoded text, tags excluded.
// A photo stands between paragraphs and must be one of photos, which also give its address and size.
// A photo and spoiler marks alone are not a text.
func parseBody(value string, maxLen int, photos map[uuid.UUID]Photo) (string, bool, error) {
	value = strings.TrimSpace(strings.Map(dropControl, value))
	reject := func(reason string) (string, bool, error) {
		return "", false, contract.FieldError{Field: "body", Reason: reason}
	}
	var out strings.Builder
	length, hasText, photoCount := 0, false, 0
	open, depth := map[string]int{}, 0
	tokens := htmlparser.NewTokenizer(strings.NewReader(value))
	for {
		switch tokens.Next() {
		case htmlparser.ErrorToken:
			if tokens.Err() != io.EOF {
				return reject(ReasonInvalid)
			}
			return out.String(), hasText, nil
		case htmlparser.TextToken:
			text := string(tokens.Text())
			length += utf8.RuneCountInString(text)
			if length > maxLen {
				return reject(ReasonTooLong)
			}
			if !hasText && strings.TrimFunc(strings.ReplaceAll(text, "||", ""), unicode.IsSpace) != "" {
				hasText = true
			}
			out.WriteString(html.EscapeString(text))
		case htmlparser.StartTagToken, htmlparser.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data == "img" {
				id, _, ok := readPhoto(token)
				if !ok || depth > 0 {
					return reject(ReasonInvalid)
				}
				if photoCount++; photoCount > MaxPhotos {
					return reject(ReasonTooManyPhotos)
				}
				photo, known := photos[id]
				if !known {
					return reject(ReasonPhotoNotFound)
				}
				out.WriteString(photo.tag())
				continue
			}
			if len(token.Attr) != 0 || !isBodyTag(token.Data) {
				return reject(ReasonInvalid)
			}
			if token.Data != "br" {
				open[token.Data]++
				depth++
			}
			out.WriteString(token.String())
		case htmlparser.EndTagToken:
			token := tokens.Token()
			if len(token.Attr) != 0 || !isBodyTag(token.Data) {
				return reject(ReasonInvalid)
			}
			if open[token.Data] > 0 {
				open[token.Data]--
				depth--
			}
			out.WriteString(token.String())
		default:
			return reject(ReasonInvalid)
		}
	}
}

func isBodyTag(name string) bool {
	switch name {
	case "p", "br", "b", "strong", "i", "em", "u", "s", "ul", "ol", "li", "blockquote", "pre", "code", "span", "h3":
		return true
	default:
		return false
	}
}

// plainText is the text as it is read: inline tags and spoiler marks join their neighbours, blocks do not.
func plainText(body string) string {
	var out strings.Builder
	tokens := htmlparser.NewTokenizer(strings.NewReader(body))
	for {
		switch tokens.Next() {
		case htmlparser.ErrorToken:
			return strings.ReplaceAll(out.String(), "||", "")
		case htmlparser.TextToken:
			out.Write(tokens.Text())
		case htmlparser.StartTagToken, htmlparser.SelfClosingTagToken, htmlparser.EndTagToken:
			name, _ := tokens.TagName()
			switch string(name) {
			case "p", "br", "ul", "ol", "li", "blockquote", "pre", "h3", "img":
				out.WriteByte('\n')
			}
		}
	}
}

func (p Photo) tag() string {
	return `<img src="` + html.EscapeString(p.URL) + `" width="` + strconv.Itoa(p.Width) + `" height="` + strconv.Itoa(p.Height) + `">`
}

// readPhoto reads an img tag; ok is false unless it is an uploaded image and nothing else.
func readPhoto(token htmlparser.Token) (id uuid.UUID, photo Photo, ok bool) {
	for _, attr := range token.Attr {
		switch attr.Key {
		case "src":
			match := photoSrcRE.FindStringSubmatch(attr.Val)
			if match == nil {
				return uuid.Nil, Photo{}, false
			}
			id, photo.URL = uuid.MustParse(match[1]), attr.Val
		case "width":
			photo.Width, _ = strconv.Atoi(attr.Val)
		case "height":
			photo.Height, _ = strconv.Atoi(attr.Val)
		default:
			return uuid.Nil, Photo{}, false
		}
	}
	return id, photo, id != uuid.Nil
}

// bodyPhotos lists the photos of a text: distinct ids in order, and what the text says about them.
func bodyPhotos(body string) ([]uuid.UUID, map[uuid.UUID]Photo) {
	ids, photos := []uuid.UUID{}, map[uuid.UUID]Photo{}
	tokens := htmlparser.NewTokenizer(strings.NewReader(body))
	for {
		switch tokens.Next() {
		case htmlparser.ErrorToken:
			return ids, photos
		case htmlparser.StartTagToken, htmlparser.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data != "img" {
				continue
			}
			if id, photo, ok := readPhoto(token); ok && !slices.Contains(ids, id) {
				ids, photos[id] = append(ids, id), photo
			}
		}
	}
}

// BodyPhotoIDs returns the distinct photos of a text in order.
func BodyPhotoIDs(body string) []uuid.UUID {
	ids, _ := bodyPhotos(body)
	return ids
}
