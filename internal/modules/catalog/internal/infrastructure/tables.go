// Package infrastructure holds what the catalog repositories share.
package infrastructure

// tables maps a type code to its table. It is the only source of table names in SQL:
// request input is validated against it and never interpolated.
var tables = map[string]string{
	"manga":          "manga",
	"manhwa":         "manhwa",
	"manhua":         "manhua",
	"light_novel":    "light_novels",
	"comic":          "comics",
	"book":           "books",
	"series":         "series",
	"movie":          "movies",
	"dorama":         "doramas",
	"anime_series":   "anime_series",
	"anime_movie":    "anime_movies",
	"cartoon_series": "cartoon_series",
	"cartoon_movie":  "cartoon_movies",
	"game":           "games",
}

// Table returns the table of a type code; false for an unknown code.
func Table(code string) (string, bool) {
	name, ok := tables[code]
	return name, ok
}
