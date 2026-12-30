package sources

import (
	"slices"
	"strings"
	"unicode"
)

// genreWords maps whole words of a source's genre to a genre of the catalog. Sources name
// the same thing differently: "Drama", "drama film", "drama television series".
var genreWords = []struct{ words, genre string }{
	{"action", "action"}, {"adventure", "adventure"}, {"fantasy", "fantasy"},
	{"drama", "drama"}, {"comedy", "comedy"}, {"sitcom", "comedy"}, {"parody", "comedy"}, {"gag humor", "comedy"},
	{"romance", "romance"}, {"romantic", "romance"}, {"sci fi", "sci-fi"}, {"science fiction", "sci-fi"},
	{"thriller", "thriller"}, {"suspense", "thriller"}, {"mystery", "mystery"}, {"detective", "mystery"},
	{"horror", "horror"}, {"historical", "historical"}, {"crime", "crime"}, {"organized crime", "crime"},
	{"psychological", "psychological"}, {"supernatural", "supernatural"}, {"superhero", "superhero"},
	{"slice of life", "slice of life"}, {"martial arts", "martial arts"}, {"war", "war"}, {"military", "war"},
	{"western", "western"}, {"music", "music"}, {"musical", "music"}, {"sport", "sports"}, {"sports", "sports"},
	{"biographical", "biography"}, {"biography", "biography"}, {"non fiction", "non-fiction"},
	{"family", "family"}, {"children s", "family"}, {"kids", "family"},
	{"school", "school"}, {"isekai", "isekai"}, {"mecha", "mecha"},
	{"lgbt", "lgbtq"}, {"lgbtq", "lgbtq"}, {"lgbtqia", "lgbtq"}, {"girls love", "lgbtq"}, {"boys love", "lgbtq"},
	{"ecchi", "erotic"}, {"erotica", "erotic"}, {"erotic", "erotic"},
}

// genresOf returns the genres of the catalog named by the labels, in the order of the labels.
func genresOf(labels []string) []string {
	var out []string
	for _, label := range labels {
		words := " " + strings.Join(strings.FieldsFunc(strings.ToLower(label), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " ") + " "
		for _, entry := range genreWords {
			if strings.Contains(words, " "+entry.words+" ") && !slices.Contains(out, entry.genre) {
				out = append(out, entry.genre)
			}
		}
	}
	return out
}

// steamGenres maps the tags of Steam (IStoreService/GetTagList, read on 2026-12-30).
var steamGenres = map[int]string{
	9: "strategy", 19: "action", 21: "adventure", 122: "rpg", 128: "mmo", 597: "casual", 599: "simulation",
	699: "racing", 701: "sports", 1621: "music", 1625: "platformer", 1647: "western", 1662: "survival",
	1663: "shooter", 1664: "puzzle", 1667: "horror", 1671: "superhero", 1678: "war", 1684: "fantasy",
	1716: "roguelike", 1719: "comedy", 1721: "horror", 1743: "fighting", 1754: "mmo", 1774: "shooter",
	3799: "visual novel", 3814: "shooter", 3942: "sci-fi", 3959: "roguelike", 3987: "historical",
	4064: "thriller", 4821: "mecha", 4947: "romance", 5186: "psychological", 5613: "mystery", 5716: "mystery",
	6378: "crime", 6915: "martial arts", 10808: "supernatural", 42804: "roguelike", 44868: "lgbtq",
}
