//go:build live

package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"review-api/internal/modules/catalog/internal/domain"
)

type recorder struct {
	next    http.RoundTripper
	answers map[string]json.RawMessage
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	// Wikipedia allows few requests in a row, so what is saved is not asked again.
	if known, ok := r.answers[answerKey(req, body)]; ok && strings.HasSuffix(req.URL.Path, "/w/api.php") {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req, Body: io.NopCloser(bytes.NewReader(known))}, nil
	}
	res, err := r.next.RoundTrip(req)
	if err != nil || res.StatusCode != http.StatusOK || req.Method == http.MethodHead {
		return res, err
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(raw))
	var compact bytes.Buffer
	if key := answerKey(req, body); key != "" && json.Compact(&compact, raw) == nil {
		r.answers[key] = compact.Bytes()
	}
	return res, nil
}

// TestLive reads real titles once, one after another. With RECORD=1 it also renews the saved
// answers of the ordinary tests, and ONLY=<regexp> picks the links:
//
//	RECORD=1 go test -tags live -run TestLive -v ./internal/modules/catalog/internal/infrastructure/sources
func TestLive(t *testing.T) {
	s := New("")
	rec := &recorder{next: http.DefaultTransport, answers: savedAnswers(t)}
	s.client.http.Transport = rec
	for _, raw := range []string{
		"https://www.kinopoisk.ru/film/535341/",
		"https://www.imdb.com/title/tt0063496/", // named only in Spanish
		"https://www.imdb.com/title/tt0073099/", // a short cartoon
		"https://www.imdb.com/title/tt0001724/", // a silent film
		"https://www.imdb.com/title/tt2861424/",
		"https://www.imdb.com/title/tt10919420/",
		"https://www.themoviedb.org/tv/1396",
		"https://www.imdb.com/title/tt2301451/",
		"https://www.imdb.com/title/tt0245429/",
		"https://en.wikipedia.org/wiki/Watchmen",
		"https://ru.wikipedia.org/wiki/Мастер_и_Маргарита",
		"https://ru.wikipedia.org/wiki/Булгаков,_Михаил_Афанасьевич",
		"https://en.wikipedia.org/wiki/Mercury",
		"https://en.wikipedia.org/wiki/No_such_article_at_all_42",
		"https://www.wikidata.org/wiki/Q83495",
		"https://openlibrary.org/works/OL45804W",
		"https://shikimori.io/animes/z5114-fullmetal-alchemist-brotherhood",
		"https://store.steampowered.com/app/620/Portal_2/",
	} {
		if only := os.Getenv("ONLY"); only != "" && !regexp.MustCompile(only).MatchString(raw) {
			continue
		}
		link, err := domain.ParseSourceLink(raw)
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		started := time.Now()
		draft, err := s.Fetch(context.Background(), link)
		took := time.Since(started).Round(time.Millisecond)
		if err != nil {
			t.Logf("%s %s: %s %v", took, raw, reasonOf(err), err)
			continue
		}
		item, err := domain.NewImported(draft)
		if err != nil {
			t.Errorf("%s: refused by the catalog: %v", raw, err)
			continue
		}
		info := item.Info
		year := 0
		if info.ReleaseYear != nil {
			year = *info.ReleaseYear
		}
		t.Logf("%s %s\n  %s %s/%s %q / %q %d %s..%s %s %v %v\n  poster %s links %v\n  people %v %v ru %d en %d", took, raw, item.Type, item.ExternalSource, item.ExternalID,
			item.Title, item.OriginalTitle, year, info.ReleaseDate, info.EndDate, info.ReleaseStatus, item.Countries, item.Genres, item.PosterURL, info.Links,
			append(info.Directors, info.Authors...), len(info.Cast), len(info.Description), func() int {
				if info.En == nil {
					return 0
				}
				return len(info.En.Description)
			}())
		time.Sleep(time.Second)
	}
	if os.Getenv("RECORD") == "" {
		return
	}
	raw, err := json.MarshalIndent(rec.answers, "", " ")
	if err == nil {
		err = os.WriteFile("testdata/answers.json", raw, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}
