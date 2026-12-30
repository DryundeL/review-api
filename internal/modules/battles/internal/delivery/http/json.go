package battleshttp

import (
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/command"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/modules/battles/internal/application/query"
	catalogcontract "review-api/internal/modules/catalog/contract"
	gamificationcontract "review-api/internal/modules/gamification/contract"
)

type createBody struct {
	Question string       `json:"question"`
	Options  []optionBody `json:"options"`
	// DurationDays is 1, 3 or 7; absent for a battle without an end.
	DurationDays *int `json:"durationDays"`
}

// optionBody links a catalog work by mediaObjectType and mediaObjectId: both or neither.
type optionBody struct {
	Title           string     `json:"title"`
	ImageID         *uuid.UUID `json:"imageId"`
	MediaObjectType *string    `json:"mediaObjectType"`
	MediaObjectID   *string    `json:"mediaObjectId"`
}

// mediaObject parses the catalog key of the option at index i; nil for a manual one.
func (b optionBody) mediaObject(i int) (*catalogcontract.Key, error) {
	switch {
	case b.MediaObjectType == nil && b.MediaObjectID == nil:
		return nil, nil
	case b.MediaObjectType == nil:
		return nil, contract.FieldAt("options.mediaObjectType", i, contract.ReasonRequired)
	case b.MediaObjectID == nil:
		return nil, contract.FieldAt("options.mediaObjectId", i, contract.ReasonRequired)
	}
	if !catalogcontract.IsType(*b.MediaObjectType) {
		return nil, contract.FieldAt("options.mediaObjectType", i, contract.ReasonInvalid)
	}
	key, err := catalogcontract.ParseKey(*b.MediaObjectType, *b.MediaObjectID)
	if err != nil {
		return nil, contract.FieldAt("options.mediaObjectId", i, contract.ReasonInvalid)
	}
	return &key, nil
}

func (b createBody) options() ([]command.OptionInput, error) {
	out := make([]command.OptionInput, 0, len(b.Options))
	for i, o := range b.Options {
		key, err := o.mediaObject(i)
		if err != nil {
			return nil, err
		}
		out = append(out, command.OptionInput{Title: o.Title, ImageID: o.ImageID, MediaObject: key})
	}
	return out, nil
}

type voteBody struct {
	OptionID uuid.UUID `json:"optionId"`
}

type reportBody struct {
	ReasonCode string `json:"reasonCode"`
}

type authorJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	PhotoURL    string `json:"photoUrl,omitempty"`
	AvatarFrame string `json:"avatarFrame,omitempty"`
	Nameplate   string `json:"nameplate,omitempty"`
	Badge       string `json:"badge,omitempty"`
}

type optionJSON struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	ImageURL        string `json:"imageUrl"`
	MediaObjectType string `json:"mediaObjectType,omitempty"`
	MediaObjectID   string `json:"mediaObjectId,omitempty"`
	VotesCount      *int64 `json:"votesCount,omitempty"`
}

type battleJSON struct {
	ID             string       `json:"id"`
	Question       string       `json:"question"`
	Author         authorJSON   `json:"author"`
	VotesCount     int64        `json:"votesCount"`
	ViewerOptionID string       `json:"viewerOptionId,omitempty"`
	Options        []optionJSON `json:"options"`
	Moderation     string       `json:"moderation,omitempty"`
	CreatedAt      string       `json:"createdAt"`
	EndsAt         string       `json:"endsAt,omitempty"`
	Ended          bool         `json:"ended"`
}

type pageJSON struct {
	Items      []battleJSON `json:"items"`
	NextCursor string       `json:"nextCursor,omitempty"`
}

type reportJSON struct {
	ID         string  `json:"id"`
	BattleID   string  `json:"battleId"`
	ReasonCode string  `json:"reasonCode"`
	Status     string  `json:"status"`
	CreatedAt  string  `json:"createdAt"`
	ResolvedAt *string `json:"resolvedAt,omitempty"`
}

type adminReportJSON struct {
	reportJSON
	ReporterID     string `json:"reporterId"`
	BattleQuestion string `json:"battleQuestion"`
	BattleAuthorID string `json:"battleAuthorId"`
	BattleHidden   bool   `json:"battleHidden"`
	BattleDeleted  bool   `json:"battleDeleted"`
}

type reportPageJSON struct {
	Items      []adminReportJSON `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func timeJSON(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func battleResponse(v ports.BattleView) battleJSON {
	out := battleJSON{
		ID: v.ID.String(), Question: v.Question, VotesCount: v.VotesCount, CreatedAt: timeJSON(v.CreatedAt), Ended: v.Ended,
		Author: authorJSON{
			ID: v.Author.ID.String(), Username: v.Author.Username, PhotoURL: v.Author.PhotoURL,
			AvatarFrame: gamificationcontract.CosmeticURL(v.Author.AvatarFrame),
			Nameplate:   gamificationcontract.CosmeticURL(v.Author.Nameplate),
			Badge:       gamificationcontract.CosmeticURL(v.Author.Badge),
		},
		Options: make([]optionJSON, 0, len(v.Options)),
	}
	if v.ViewerOptionID != nil {
		out.ViewerOptionID = v.ViewerOptionID.String()
	}
	if v.EndsAt != nil {
		out.EndsAt = timeJSON(*v.EndsAt)
	}
	if v.Hidden {
		out.Moderation = "hidden"
	}
	for _, o := range v.Options {
		option := optionJSON{ID: o.ID.String(), Title: o.Title, ImageURL: o.ImageURL, VotesCount: o.VotesCount}
		if o.MediaObject != nil {
			option.MediaObjectType, option.MediaObjectID = o.MediaObject.Type, o.MediaObject.ID.String()
		}
		out.Options = append(out.Options, option)
	}
	return out
}

func pageResponse(p query.Page) pageJSON {
	out := pageJSON{Items: make([]battleJSON, 0, len(p.Items)), NextCursor: p.NextCursor}
	for _, v := range p.Items {
		out.Items = append(out.Items, battleResponse(v))
	}
	return out
}

func reportResponse(r ports.Report) reportJSON {
	out := reportJSON{
		ID: r.ID.String(), BattleID: r.BattleID.String(), ReasonCode: r.ReasonCode,
		Status: string(r.Status), CreatedAt: timeJSON(r.CreatedAt),
	}
	if r.ResolvedAt != nil {
		at := timeJSON(*r.ResolvedAt)
		out.ResolvedAt = &at
	}
	return out
}

func reportPageResponse(p query.ReportPage) reportPageJSON {
	out := reportPageJSON{Items: make([]adminReportJSON, 0, len(p.Items)), NextCursor: p.NextCursor}
	for _, c := range p.Items {
		out.Items = append(out.Items, adminReportJSON{
			reportJSON: reportResponse(c.Report), ReporterID: c.ReporterID.String(), BattleQuestion: c.Question,
			BattleAuthorID: c.AuthorID.String(), BattleHidden: c.Hidden, BattleDeleted: c.Deleted,
		})
	}
	return out
}
