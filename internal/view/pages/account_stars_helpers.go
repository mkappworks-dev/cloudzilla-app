package pages

import (
	"net/url"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

var starSortLabels = map[string]string{
	model.StarSortStarred: "Recently starred",
	model.StarSortName:    "Name",
	model.StarSortUpdated: "Recently updated",
	model.StarSortStars:   "Most stars",
}

// starsURL is /stars with f and page, leaving out the defaults so the plain page keeps its bare address.
func starsURL(f model.StarFilter, page int) string {
	v := url.Values{}
	if f.Query != "" {
		v.Set("q", f.Query)
	}
	if f.Language != "" {
		v.Set("language", f.Language)
	}
	if f.Sort != "" && f.Sort != model.StarSortStarred {
		v.Set("sort", f.Sort)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return "/stars"
	}
	return "/stars?" + v.Encode()
}

// starsPageURL is the page step pages away from the current one, or "" when that page doesn't exist.
func starsPageURL(data view.AccountStarsData, step int) string {
	p := data.Stars.Page + step
	if p < 1 || p > data.Stars.TotalPages {
		return ""
	}
	return starsURL(data.Filter, p)
}

func starsEmpty(q string) string {
	if q == "" {
		return "You haven’t starred any repositories yet."
	}
	return "You haven’t starred any repositories yet, so there is nothing to search."
}

func starsNoMatch(q string) string {
	if q == "" {
		return "No starred repositories match."
	}
	return "No starred repositories match “" + q + "”."
}
