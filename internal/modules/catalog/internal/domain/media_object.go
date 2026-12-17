package domain

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
)

const (
	maxTitleLen    = 200
	maxGenreLen    = 100
	maxExternalLen = 128
	minYear        = 1800
	maxYear        = 2100
	maxImportBatch = 500
)

var typeCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
var externalToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// MediaObject is a catalog title that reviews point at. Genres and countries are columns
// so they can be filtered; everything else lives in Info.
type MediaObject struct {
	ID             uuid.UUID
	Title          string
	OriginalTitle  string
	Type           string
	Genres         []string
	Countries      []string
	Info           Info
	PosterURL      string
	ExternalSource string
	ExternalID     string
	CreatedBy      *uuid.UUID
}

// Draft is an import row. Info carries the details; the flat genre, releaseYear and
// releaseStatus fields are the older form and cannot be combined with info.
type Draft struct {
	Info           *Info    `json:"info"`
	Title          string   `json:"title"`
	OriginalTitle  string   `json:"originalTitle"`
	Type           string   `json:"type"`
	Genres         []string `json:"genres"`
	Countries      []string `json:"countries"`
	Genre          string   `json:"genre"`
	ReleaseYear    *int     `json:"releaseYear"`
	PosterURL      string   `json:"posterUrl"`
	ReleaseStatus  string   `json:"releaseStatus"`
	ExternalSource string   `json:"externalSource"`
	ExternalID     string   `json:"externalId"`
}

func MaxImportBatch() int { return maxImportBatch }

func NewImported(draft Draft) (MediaObject, error) {
	var raw Info
	if draft.Info != nil {
		if draft.Genre != "" || draft.ReleaseYear != nil || draft.ReleaseStatus != "" {
			return MediaObject{}, contract.FieldError{Field: "info"}
		}
		raw = *draft.Info
	} else {
		raw = Info{Genre: draft.Genre, ReleaseYear: draft.ReleaseYear, ReleaseStatus: draft.ReleaseStatus}
	}

	title, err := parseTitle(draft.Title)
	if err != nil {
		return MediaObject{}, err
	}
	original, err := parseOptionalTitle(draft.OriginalTitle, "originalTitle")
	if err != nil {
		return MediaObject{}, err
	}
	typ, err := parseType(draft.Type)
	if err != nil {
		return MediaObject{}, err
	}
	genres, err := parseGenres(raw.Genre, draft.Genres)
	if err != nil {
		return MediaObject{}, err
	}
	countries, err := parseCountries(draft.Countries)
	if err != nil {
		return MediaObject{}, err
	}
	poster, err := parsePoster(draft.PosterURL)
	if err != nil {
		return MediaObject{}, err
	}
	info, err := parseInfo(typ, raw)
	if err != nil {
		return MediaObject{}, err
	}
	source, id, err := parseExternal(draft.ExternalSource, draft.ExternalID)
	if err != nil {
		return MediaObject{}, err
	}
	return MediaObject{
		ID:             uuid.New(),
		Title:          title,
		OriginalTitle:  original,
		Type:           typ,
		Genres:         genres,
		Countries:      countries,
		Info:           info,
		PosterURL:      poster,
		ExternalSource: source,
		ExternalID:     id,
	}, nil
}

func parseTitle(value string) (string, error) {
	value = strings.TrimSpace(strings.Map(dropControl, value))
	if value == "" || utf8.RuneCountInString(value) > maxTitleLen {
		return "", contract.FieldError{Field: "title"}
	}
	return value, nil
}

func parseOptionalTitle(value, field string) (string, error) {
	value = strings.TrimSpace(strings.Map(dropControl, value))
	if value == "" {
		return "", nil
	}
	if utf8.RuneCountInString(value) > maxTitleLen {
		return "", contract.FieldError{Field: field}
	}
	return value, nil
}

func parseType(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !typeCode.MatchString(value) {
		return "", contract.FieldError{Field: "type"}
	}
	return value, nil
}

func parsePoster(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	parsed, ok := parsePublicHTTPS(raw)
	if !ok {
		return "", contract.FieldError{Field: "posterUrl"}
	}
	return parsed.String(), nil
}

func parseExternal(source, id string) (string, string, error) {
	source = strings.TrimSpace(source)
	id = strings.TrimSpace(id)
	if source == "" && id == "" {
		return "", "", nil
	}
	if source == "" || id == "" {
		return "", "", contract.FieldError{Field: "external"}
	}
	if !externalToken.MatchString(source) || utf8.RuneCountInString(source) > maxExternalLen {
		return "", "", contract.FieldError{Field: "externalSource"}
	}
	if !externalToken.MatchString(id) || utf8.RuneCountInString(id) > maxExternalLen {
		return "", "", contract.FieldError{Field: "externalId"}
	}
	return source, id, nil
}
