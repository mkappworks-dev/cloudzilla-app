package model

const (
	StarSortStarred = "starred"
	StarSortName    = "name"
	StarSortUpdated = "updated"
	StarSortStars   = "stars"
)

// In the order the Sort menu shows them.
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
	// Matches part of "owner/name" or the description, ignoring case.
	Query    string
	Language string
	Sort     string
}

// Page is clamped to [1, TotalPages].
type StarPage struct {
	Repos      []Repository
	Total      int
	Page       int
	TotalPages int
	// Tells "nothing starred" from "nothing matches the filter".
	AnyStarred bool
}

// lang "" drops the language.
func (f StarFilter) WithLanguage(lang string) StarFilter {
	f.Language = lang
	return f
}
