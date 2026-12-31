package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func photoURL(id uuid.UUID) string { return "/storage/images/" + id.String() + ".webp" }

func photoTag(id uuid.UUID) string {
	return `<img src="` + photoURL(id) + `" width="640" height="480">`
}

func TestBodyPhotos(t *testing.T) {
	id := uuid.New()
	photos := map[uuid.UUID]Photo{id: {URL: photoURL(id), Width: 640, Height: 480}}
	src := `src="` + photoURL(id) + `"`
	canonical := "<p>a</p>" + photoTag(id) + "<p>b</p>"
	for name, tc := range map[string]struct{ body, want, reason string }{
		"sizes come from the server": {"<p>a</p><img " + src + ` width="9999" height="1"><p>b</p>`, canonical, ""},
		"self-closing":               {"<p>a</p><img " + src + `/><p>b</p>`, canonical, ""},
		"no sizes":                   {"<p>a</p><img " + src + `><p>b</p>`, canonical, ""},
		"other order":                {`<p>a</p><IMG height=1 width=2 ` + src + `><p>b</p>`, canonical, ""},
		"after a line break":         {"a<br>" + photoTag(id), "a<br>" + photoTag(id), ""},
		"after a stray closing tag":  {"</p>" + photoTag(id), "</p>" + photoTag(id), ""},
		"the first src counts":       {"<p>a</p><img " + src + ` src="x"><p>b</p>`, canonical, ""},
		"spoiler":                    {"<p>a</p>||" + photoTag(id) + "||", "<p>a</p>||" + photoTag(id) + "||", ""},

		"in a paragraph":        {"<p>a" + photoTag(id) + "</p>", "", ReasonInvalid},
		"in a list":             {"<ul><li>" + photoTag(id) + "</li></ul>", "", ReasonInvalid},
		"closed by another tag": {"<p>a</b>" + photoTag(id) + "</p>", "", ReasonInvalid},
		"self-closed paragraph": {"<p/>" + photoTag(id), "", ReasonInvalid},
		"foreign host":          {`<img src="https://evil.example/` + id.String() + `.webp">`, "", ReasonInvalid},
		"protocol-relative":     {`<img src="//evil.example` + photoURL(id) + `">`, "", ReasonInvalid},
		"another folder":        {`<img src="/storage/shop/a.webp">`, "", ReasonInvalid},
		"query":                 {`<img src="` + photoURL(id) + `?x=1">`, "", ReasonInvalid},
		"data":                  {`<img src="data:image/png;base64,AAAA">`, "", ReasonInvalid},
		"no src":                {`<img width="1">`, "", ReasonInvalid},
		"onerror":               {"<img " + src + ` onerror="alert(1)">`, "", ReasonInvalid},
		"alt":                   {"<img " + src + ` alt="x">`, "", ReasonInvalid},
		"style":                 {"<img " + src + ` style="x">`, "", ReasonInvalid},
		"closing tag":           {photoTag(id) + "</img>", "", ReasonInvalid},
		"unknown photo":         {photoTag(uuid.New()), "", ReasonPhotoNotFound},
		"11 times one photo":    {strings.Repeat(photoTag(id), 11), "", ReasonTooManyPhotos},
	} {
		t.Run(name, func(t *testing.T) {
			body, _, err := parseBody(tc.body, MaxBodyLen, photos)
			if tc.reason != "" {
				fieldErr(t, err, "body", tc.reason)
				return
			}
			if err != nil || body != tc.want {
				t.Fatalf("body=%q err=%v, want %q", body, err, tc.want)
			}
		})
	}
	_, _, err := parseBody(photoTag(id), MaxBodyLen, nil)
	fieldErr(t, err, "body", ReasonPhotoNotFound)
}

func TestLongestBodyWithPhotos(t *testing.T) {
	photos, body := map[uuid.UUID]Photo{}, strings.Repeat("я", MaxUltimateBodyLen)
	var ids []uuid.UUID
	for range MaxPhotos {
		id := uuid.New()
		ids = append(ids, id)
		photos[id] = Photo{URL: photoURL(id), Width: 640, Height: 480}
		body += photoTag(id)
	}
	item, err := NewReview(uuid.New(), testMedia(), Draft{Rating: rating(5), Body: body, Photos: photos}, MaxUltimateBodyLen)
	if err != nil || item.Body != body {
		t.Fatalf("longest body: %v", err)
	}
	if got := BodyPhotoIDs(body + photoTag(ids[0])); !slices.Equal(got, ids) {
		t.Fatalf("ids = %v, want %v", got, ids)
	}
	// Publishing knows the photos from the stored text.
	if changed, err := item.Publish(); err != nil || !changed || item.Body != body || item.PublicBody != body {
		t.Fatalf("publish: %v %v", changed, err)
	}
}

func TestPhotosAreNotText(t *testing.T) {
	id := uuid.New()
	photos := map[uuid.UUID]Photo{id: {URL: photoURL(id), Width: 640, Height: 480}}
	for _, body := range []string{photoTag(id), "||" + photoTag(id) + "||", "<p>||</p>" + photoTag(id) + "<p>|| </p>"} {
		item, err := NewReview(uuid.New(), testMedia(), Draft{Rating: rating(5), Body: body, Photos: photos}, MaxBodyLen)
		if err != nil {
			t.Fatal(err)
		}
		_, err = item.Publish()
		fieldErr(t, err, "body", ReasonRequired)
	}
	if got := fmt.Sprint(BodyPhotoIDs("<p>text</p>")); got != "[]" {
		t.Fatalf("ids of a text without photos: %s", got)
	}
}

func TestPlainText(t *testing.T) {
	for _, tc := range []struct {
		body, part string
		contains   bool
	}{
		{"<p>х<b>у</b>й</p>", "хуй", true},
		{"<p>||ху||й</p>", "хуй", true},
		{"<p>a &amp; b</p>", "a & b", true},
		{"<p>ху</p><p>й</p>", "хуй", false},
		{"ху<br>й", "хуй", false},
		{"<ul><li>ху</li><li>й</li></ul>", "хуй", false},
		{"<p>ху</p>" + photoTag(uuid.New()) + "<p>й</p>", "хуй", false},
	} {
		if got := plainText(tc.body); strings.Contains(got, tc.part) != tc.contains {
			t.Errorf("plainText(%q) = %q", tc.body, got)
		}
	}
}
