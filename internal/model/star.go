package model

const (
	StarSortStarred = "starred"
	StarSortName    = "name"
	StarSortUpdated = "updated"
	StarSortStars   = "stars"
)

var StarSorts = []string{StarSortStarred, StarSortName, StarSortUpdated, StarSortStars}

func ValidStarSort(sort string) string {
	for _, s := range StarSorts {
		if s == sort {
			return sort
		}
	}
	return StarSortStarred
}

type StarFilter struct {
	Query    string
	Language string
	Sort     string
}

type StarPage struct {
	Repos      []Repository
	Total      int
	Page       int
	TotalPages int
	// Tells "nothing starred" from "nothing matches the filter".
	AnyStarred bool
}

func (f StarFilter) WithLanguage(lang string) StarFilter {
	f.Language = lang
	return f
}
