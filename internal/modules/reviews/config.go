package reviews

// Status is a fixed reference value. These lists are not stored and cannot be extended through the API.
type Status struct {
	Code    string
	Label   string
	LabelEn string
}

var publicationStatuses = []Status{
	{Code: "draft", Label: "Черновик", LabelEn: "Draft"},
	{Code: "published", Label: "Опубликован", LabelEn: "Published"},
}

var releaseStatuses = []Status{
	{Code: "announced", Label: "Анонс", LabelEn: "Announced"},
	{Code: "ongoing", Label: "Онгоинг", LabelEn: "Ongoing"},
	{Code: "completed", Label: "Завершено", LabelEn: "Completed"},
	{Code: "hiatus", Label: "Перерыв", LabelEn: "On hiatus"},
}

func PublicationStatuses() []Status {
	return cloneStatuses(publicationStatuses)
}

func ReleaseStatuses() []Status {
	return cloneStatuses(releaseStatuses)
}

func cloneStatuses(src []Status) []Status {
	out := make([]Status, len(src))
	copy(out, src)
	return out
}
