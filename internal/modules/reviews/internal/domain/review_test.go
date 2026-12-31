package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
)

func rating(v int16) *int16 { return &v }

func fieldErr(t *testing.T, err error, field, reason string) {
	t.Helper()
	var fe contract.FieldError
	if !errors.As(err, &fe) || fe.Field != field || fe.Reason != reason {
		t.Fatalf("want %s/%s, got %v", field, reason, err)
	}
}

func TestBodyHTML(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{"<p>Сюжет <strong>отличный</strong><br>🙂 &amp; темп</p>", true},
		{"<h3>Плюсы</h3><ul><li>Плюс</li></ul><blockquote>цитата</blockquote>", true},
		{"<p>||спойлер||</p>", true},
		{"<script>alert(1)</script>", false},
		{"<img src=x onerror=alert(1)>", false},
		{"<span onclick=alert(1)>текст</span>", false},
		{"<a href=javascript:alert(1)>ссылка</a>", false},
		{"<svg onload=alert(1)></svg>", false},
		{"<p style=background:url(x)>текст</p>", false},
		{"<!-- x --><p>a</p>", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			body, _, err := parseBody(tc.body, MaxBodyLen, nil)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.valid && body != tc.body {
				t.Fatalf("body=%q", body)
			}
		})
	}
}

func TestBodyTextLimit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  string
		valid bool
	}{
		{"cyrillic 20000", strings.Repeat("я", 20000), true},
		{"cyrillic 20001", strings.Repeat("я", 20001), false},
		{"emoji 20000", strings.Repeat("🙂", 20000), true},
		{"emoji 20001", strings.Repeat("🙂", 20001), false},
		{"entities 20000", strings.Repeat("&amp;", 20000), true},
		{"entities 20001", strings.Repeat("&#128578;", 20001), false},
		{"tags not counted", strings.Repeat("<p>я</p>", 20000), true},
		{"paragraph boundaries not counted", "<p>" + strings.Repeat("я", 10000) + "</p><p>" + strings.Repeat("я", 10000) + "</p>", true},
		{"escaped tag is text", strings.Repeat("&lt;b&gt;", 6667), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseBody(tc.body, MaxBodyLen, nil)
			if tc.valid {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			fieldErr(t, err, "body", ReasonTooLong)
		})
	}
}

func TestNewReviewAllowsEmptyDraft(t *testing.T) {
	item, err := NewReview(uuid.New(), testMedia(), Draft{}, MaxBodyLen)
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != StatusDraft || item.Rating != nil || item.Title != "" || item.Revision != 1 {
		t.Fatalf("unexpected: %+v", item)
	}
	for _, media := range []struct {
		key   catalogcontract.Key
		field string
	}{
		{catalogcontract.Key{Type: "movie"}, "mediaObjectId"},
		{catalogcontract.Key{ID: uuid.New()}, "mediaObjectType"},
		{catalogcontract.Key{Type: "Movie", ID: uuid.New()}, "mediaObjectType"},
	} {
		_, err := NewReview(uuid.New(), media.key, Draft{}, MaxBodyLen)
		var field contract.FieldError
		if !errors.As(err, &field) || field.Field != media.field {
			t.Fatalf("media %+v: %v", media.key, err)
		}
	}
}

func testMedia() catalogcontract.Key {
	return catalogcontract.Key{Type: "movie", ID: uuid.New()}
}

func TestDraftValidation(t *testing.T) {
	item, _ := NewReview(uuid.New(), testMedia(), Draft{}, MaxBodyLen)
	fieldErr(t, item.SaveDraft(Draft{Title: "ok <b>no</b>"}, MaxBodyLen), "title", ReasonInvalid)
	fieldErr(t, item.SaveDraft(Draft{Title: strings.Repeat("я", 257)}, MaxBodyLen), "title", ReasonTooLong)
	fieldErr(t, item.SaveDraft(Draft{Rating: rating(0)}, MaxBodyLen), "rating", ReasonInvalid)
	fieldErr(t, item.SaveDraft(Draft{Rating: rating(11)}, MaxBodyLen), "rating", ReasonInvalid)
	if item.Revision != 1 {
		t.Fatalf("rejected save bumped revision: %d", item.Revision)
	}
	if err := item.SaveDraft(Draft{Title: strings.Repeat("я", 256), Rating: rating(1)}, MaxBodyLen); err != nil {
		t.Fatal(err)
	}
	if item.Revision != 2 {
		t.Fatalf("revision=%d", item.Revision)
	}
}

func TestPublish(t *testing.T) {
	newItem := func(d Draft) Review {
		item, err := NewReview(uuid.New(), testMedia(), d, MaxBodyLen)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	item := newItem(Draft{Body: "<p>текст</p>"})
	_, err := item.Publish()
	fieldErr(t, err, "rating", ReasonRequired)

	for _, empty := range []string{"", "   ", "<p></p>", "<p> </p><br>", "<p>&nbsp;</p>"} {
		item = newItem(Draft{Rating: rating(5), Body: empty})
		_, err = item.Publish()
		fieldErr(t, err, "body", ReasonRequired)
		if item.Status != StatusDraft || item.PublishedRevision != nil {
			t.Fatalf("failed publish changed state: %+v", item)
		}
	}

	for _, r := range []int16{1, 10} {
		item = newItem(Draft{Rating: rating(r), Body: "<p>текст</p>"})
		changed, err := item.Publish()
		if err != nil || !changed || item.Status != StatusPublished || *item.PublishedRevision != item.Revision {
			t.Fatalf("publish without title: %v %+v", err, item)
		}
	}

	changed, err := item.Publish()
	if err != nil || changed {
		t.Fatalf("repeat publish must be a no-op: %v %v", changed, err)
	}

	if err := item.SaveDraft(Draft{Body: ""}, MaxBodyLen); err != nil {
		t.Fatal(err)
	}
	if item.Status != StatusPublished || *item.PublishedRevision != item.Revision-1 {
		t.Fatalf("draft save must not touch publication: %+v", item)
	}
	if _, err := item.Publish(); err == nil {
		t.Fatal("incomplete edits must not be published")
	}
}

func TestUltimateBodyLimit(t *testing.T) {
	long := func(n int) Draft { return Draft{Rating: rating(5), Body: strings.Repeat("я", n)} }
	_, err := NewReview(uuid.New(), testMedia(), long(20001), MaxBodyLen)
	fieldErr(t, err, "body", ReasonTooLong)
	item, err := NewReview(uuid.New(), testMedia(), long(20001), MaxUltimateBodyLen)
	if err != nil {
		t.Fatal(err)
	}
	if err := item.SaveDraft(long(50000), MaxUltimateBodyLen); err != nil {
		t.Fatal(err)
	}
	fieldErr(t, item.SaveDraft(long(50001), MaxUltimateBodyLen), "body", ReasonTooLong)
	// publishing checks the maximum only: the writer's limit was applied on save
	if changed, err := item.Publish(); err != nil || !changed {
		t.Fatalf("publish long stored draft: %v %v", changed, err)
	}
	item.Body, item.Revision = long(50001).Body, item.Revision+1
	_, err = item.Publish()
	fieldErr(t, err, "body", ReasonTooLong)
}

func TestPublishProfanity(t *testing.T) {
	publish := func(t *testing.T, item *Review, field, word string) {
		t.Helper()
		before := *item
		_, err := item.Publish()
		fieldErr(t, err, field, ReasonProfanity)
		var fe contract.FieldError
		if errors.As(err, &fe); fe.Word != word {
			t.Fatalf("word = %q, want %q", fe.Word, word)
		}
		if *item != before {
			t.Fatalf("refusal changed the review: %+v", item)
		}
	}
	for _, tc := range []struct{ name, title, body, field, word string }{
		{"title", "Полный Пиздец", "<p>текст</p>", "title", "Пиздец"},
		{"body", "Обзор", "<p>Какая-то х<b>уй</b>ня</p>", "body", "хуйня"},
		{"both", "Пиздец", "<p>хуйня</p>", "title", "Пиздец"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := Draft{Title: tc.title, Rating: rating(5), Body: tc.body}
			item, err := NewReview(uuid.New(), testMedia(), draft, MaxBodyLen)
			if err != nil {
				t.Fatalf("draft is refused: %v", err)
			}
			if err := item.SaveDraft(draft, MaxBodyLen); err != nil {
				t.Fatalf("draft is refused: %v", err)
			}
			publish(t, &item, tc.field, tc.word)
			if err := item.SaveDraft(Draft{Title: "Обзор", Rating: rating(5), Body: "<p>текст</p>"}, MaxBodyLen); err != nil {
				t.Fatal(err)
			}
			if changed, err := item.Publish(); err != nil || !changed {
				t.Fatalf("clean text: changed=%v err=%v", changed, err)
			}
		})
	}

	t.Run("old public review", func(t *testing.T) {
		revision := int64(3)
		item := Review{
			ID: uuid.New(), AuthorID: uuid.New(), MediaObject: testMedia(), Status: StatusPublished, Rating: rating(5),
			Body: "<p>хуйня</p>", PublicBody: "<p>хуйня</p>", Revision: 3, PublishedRevision: &revision,
		}
		if changed, err := item.Publish(); err != nil || changed {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		if err := item.SaveDraft(Draft{Rating: rating(6), Body: item.Body}, MaxBodyLen); err != nil {
			t.Fatal(err)
		}
		publish(t, &item, "body", "хуйня")
	})
}
