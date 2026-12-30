package sources

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

const (
	steamImages = "https://shared.akamai.steamstatic.com/store_item_assets/"

	steamSuccess        = 1
	steamTypeGame       = 0
	steamAdultOnly      = 3 // content descriptor "Adult Only Sexual Content"
	steamTagEarlyAccess = 493
)

type steamItem struct {
	ID          int    `json:"id"`
	Success     int    `json:"success"`
	Type        int    `json:"type"`
	Name        string `json:"name"`
	TagIDs      []int  `json:"tagids"`
	Descriptors []int  `json:"content_descriptorids"`
	Categories  struct {
		Players []int `json:"supported_player_categoryids"`
	} `json:"categories"`
	BasicInfo struct {
		Description string  `json:"short_description"`
		Publishers  []named `json:"publishers"`
		Developers  []named `json:"developers"`
	} `json:"basic_info"`
	Assets struct {
		Format  string `json:"asset_url_format"`
		Capsule string `json:"library_capsule"`
	} `json:"assets"`
	Release struct {
		Date       int64 `json:"steam_release_date"`
		ComingSoon bool  `json:"is_coming_soon"`
	} `json:"release"`
	Platforms struct {
		Windows bool `json:"windows"`
		Mac     bool `json:"mac"`
		Linux   bool `json:"steamos_linux"`
	} `json:"platforms"`
}

func (s *Sources) game(ctx context.Context, id string) (domain.Draft, error) {
	item, err := s.steamItem(ctx, id, "russian")
	if err != nil {
		return domain.Draft{}, err
	}
	if slices.Contains(item.Descriptors, steamAdultOnly) {
		return domain.Draft{}, contract.RefuseLink(contract.ReasonAdult)
	}
	if item.Type != steamTypeGame {
		return domain.Draft{}, contract.RefuseLink(contract.ReasonUnsupportedKind)
	}
	english, err := s.steamItem(ctx, id, "english")
	if err != nil {
		return domain.Draft{}, err
	}

	info := &domain.Info{
		ReleaseStatus: statusCompleted,
		Description:   item.BasicInfo.Description,
		Developers:    names(item.BasicInfo.Developers),
		Publishers:    names(item.BasicInfo.Publishers),
		Platforms:     item.platforms(),
		GameModes:     item.modes(),
		EarlyAccess:   slices.Contains(item.TagIDs, steamTagEarlyAccess),
		Links:         []domain.Link{{Kind: "steam", URL: "https://store.steampowered.com/app/" + id + "/"}},
		En:            &domain.InfoText{Description: english.BasicInfo.Description},
	}
	if item.Release.Date > 0 {
		released := time.Unix(item.Release.Date, 0).UTC()
		info.ReleaseDate = released.Format(time.DateOnly)
		if released.After(time.Now()) {
			info.ReleaseStatus = statusAnnounced
		}
	}
	if item.Release.ComingSoon {
		info.ReleaseStatus = statusAnnounced
	}
	var genres []string
	for _, tag := range item.TagIDs {
		if genre := steamGenres[tag]; genre != "" && !slices.Contains(genres, genre) {
			genres = append(genres, genre)
		}
	}
	draft := domain.Draft{
		Title: item.Name, OriginalTitle: english.Name, Type: "game", Genres: genres,
		ExternalSource: "steam", ExternalID: id, Info: info,
	}
	if strings.Contains(item.Assets.Format, "${FILENAME}") && item.Assets.Capsule != "" {
		draft.PosterURL = steamImages + strings.Replace(item.Assets.Format, "${FILENAME}", item.Assets.Capsule, 1)
	}
	return draft, nil
}

func (s *Sources) steamItem(ctx context.Context, id, language string) (steamItem, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return steamItem{}, errNotFound
	}
	input, err := json.Marshal(map[string]any{
		"ids":     []map[string]int{{"appid": number}},
		"context": map[string]string{"language": language, "country_code": "US"},
		"data_request": map[string]any{
			"include_basic_info": true, "include_assets": true, "include_release": true,
			"include_platforms": true, "include_tag_count": 15,
		},
	})
	if err != nil {
		return steamItem{}, err
	}
	var answer struct {
		Response struct {
			Items []steamItem `json:"store_items"`
		} `json:"response"`
	}
	err = s.client.get(ctx, s.steam+"/IStoreBrowseService/GetItems/v1/", url.Values{"input_json": {string(input)}}, &answer)
	if err != nil {
		return steamItem{}, err
	}
	if len(answer.Response.Items) == 0 {
		return steamItem{}, unavailable("steam: no items")
	}
	item := answer.Response.Items[0]
	if item.Success != steamSuccess || item.ID != number || item.Name == "" {
		return steamItem{}, errNotFound
	}
	return item, nil
}

func (i steamItem) platforms() []string {
	var out []string
	if i.Platforms.Windows {
		out = append(out, "pc")
	}
	if i.Platforms.Mac {
		out = append(out, "mac")
	}
	if i.Platforms.Linux {
		out = append(out, "linux")
	}
	return out
}

// modes reads the player categories of the store: 2 single-player, 1 multi-player, 36 and 37
// online and shared PvP, 9 co-op, 38 and 39 online and shared co-op.
func (i steamItem) modes() []string {
	var out []string
	for _, mode := range []struct {
		code       string
		categories []int
	}{
		{"single_player", []int{2}}, {"multiplayer", []int{1, 36, 37}}, {"coop", []int{9, 38, 39}},
	} {
		if slices.ContainsFunc(i.Categories.Players, func(c int) bool { return slices.Contains(mode.categories, c) }) {
			out = append(out, mode.code)
		}
	}
	return out
}
