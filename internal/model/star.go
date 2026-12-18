package model

// The orders /stars offers; StarSortStarred is the default.
const (
	StarSortStarred = "starred"
	StarSortName    = "name"
	StarSortUpdated = "updated"
	StarSortStars   = "stars"
)

// StarSorts lists the sort keys in the order the Sort menu shows them.
var StarSorts = []string{StarSortStarred, StarSortName, StarSortUpdated, StarSortStars}

// ValidStarSort returns sort when it is a known key and StarSortStarred otherwise.
func ValidStarSort(sort string) string {
	for _, s := range StarSorts {
		if s == sort {
			return sort
		}
	}
	return StarSortStarred
}

type StarFilter struct {
	// Query matches part of "owner/name" or the description, ignoring case.
	Query    string
	Language string
	Sort     string
}

// StarPage is one page of a user's starred repositories. Page is clamped to [1, TotalPages].
type StarPage struct {
	Repos      []Repository
	Total      int
	Page       int
	TotalPages int
	// AnyStarred tells "nothing starred" from "nothing matches the filter".
	AnyStarred bool
}

// WithLanguage returns f filtered to lang instead; "" drops the language.
func (f StarFilter) WithLanguage(lang string) StarFilter {
	f.Language = lang
	return f
}
