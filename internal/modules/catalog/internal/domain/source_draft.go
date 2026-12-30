package domain

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Fit makes a draft read from a foreign source acceptable for NewImported: what is too long
// is cut, what is out of range or malformed is left out. An import by the owner is refused
// instead, because there a wrong value is a mistake that can be corrected.
func (d Draft) Fit() Draft {
	d.Title = cut(cleanLine(d.Title), maxTitleLen)
	d.OriginalTitle = cleanLine(d.OriginalTitle)
	if utf8.RuneCountInString(d.OriginalTitle) > maxTitleLen || strings.EqualFold(d.OriginalTitle, d.Title) {
		d.OriginalTitle = ""
	}
	if d.Title == "" {
		d.Title, d.OriginalTitle = d.OriginalTitle, ""
	}
	d.Genres = fitNames(d.Genres, maxGenres)
	countries := make([]string, 0, len(d.Countries))
	for _, code := range d.Countries {
		if countryCode.MatchString(code) && len(countries) < maxCountries {
			countries = append(countries, code)
		}
	}
	d.Countries = countries
	if _, ok := parsePublicHTTPS(d.PosterURL); !ok {
		d.PosterURL = ""
	}
	if d.Info == nil {
		return d
	}

	info := *d.Info
	info.Description = cut(cleanText(info.Description), maxDescriptionLen)
	for _, names := range []*[]string{
		&info.AlternativeTitles, &info.Authors, &info.Artists, &info.Illustrators, &info.Publishers,
		&info.Creators, &info.Directors, &info.Cast, &info.Studios, &info.Developers,
	} {
		*names = fitNames(*names, maxNames)
	}
	if info.En != nil {
		en := *info.En
		en.Description = cut(cleanText(en.Description), maxDescriptionLen)
		for _, names := range []*[]string{
			&en.Authors, &en.Artists, &en.Illustrators, &en.Publishers, &en.Creators, &en.Directors, &en.Cast, &en.Studios, &en.Developers,
		} {
			*names = fitNames(*names, maxNames)
		}
		info.En = &en
	}
	info.Volumes = fitCount(info.Volumes, maxCount)
	info.Chapters = fitCount(info.Chapters, maxCount)
	info.Pages = fitCount(info.Pages, maxCount)
	info.Seasons = fitCount(info.Seasons, maxSeasons)
	info.Episodes = fitCount(info.Episodes, maxCount)
	info.EpisodeDuration = fitCount(info.EpisodeDuration, maxMinutes)
	info.Runtime = fitCount(info.Runtime, maxMinutes)

	start, startOK := fitDate(&info.ReleaseDate)
	if startOK {
		year := start.Year()
		info.ReleaseYear = &year
	} else if info.ReleaseYear != nil && (*info.ReleaseYear < minYear || *info.ReleaseYear > maxYear) {
		info.ReleaseYear = nil
	}
	if end, ok := fitDate(&info.EndDate); ok && startOK && end.Before(start) {
		info.EndDate = ""
	}
	d.Info = &info
	return d
}

func cleanText(value string) string {
	value, _ = parseDescription(value)
	return value
}

// cut shortens a text at a space, so that no word is broken.
func cut(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	runes = runes[:limit-1]
	for i := len(runes) - 1; i > limit/2; i-- {
		if unicode.IsSpace(runes[i]) {
			runes = runes[:i]
			break
		}
	}
	return strings.TrimRightFunc(string(runes), unicode.IsSpace) + "…"
}

func fitNames(values []string, limit int) []string {
	out := make([]string, 0, min(len(values), limit))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = cleanLine(value)
		key := strings.ToLower(value)
		if value == "" || utf8.RuneCountInString(value) > maxNameLen || seen[key] || len(out) == limit {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}

func fitCount(value *int, upper int) *int {
	if value == nil || *value < 1 || *value > upper {
		return nil
	}
	return value
}

func fitDate(value *string) (time.Time, bool) {
	parsed, err := time.Parse(time.DateOnly, *value)
	if err != nil || parsed.Year() < minYear || parsed.Year() > maxYear {
		*value = ""
		return time.Time{}, false
	}
	return parsed, true
}
