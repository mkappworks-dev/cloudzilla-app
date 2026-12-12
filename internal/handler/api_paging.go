package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	defaultPerPage = 30
	maxPerPage     = 100
	// maxPage keeps (page-1)*perPage far inside int range; no repo has this many pages.
	maxPage = 10_000_000
)

type pageParams struct{ page, perPage int }

func (p pageParams) offset() int { return (p.page - 1) * p.perPage }

// parsePageParams reads ?page and ?per_page. A per_page over maxPerPage is capped rather than refused; anything that
// isn't a positive integer is an error message for a 400.
func parsePageParams(q url.Values) (pageParams, string) {
	p := pageParams{page: 1, perPage: defaultPerPage}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxPage {
			return p, "page must be a positive integer"
		}
		p.page = n
	}
	if v := q.Get("per_page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return p, "per_page must be a positive integer"
		}
		p.perPage = min(n, maxPerPage)
	}
	return p, ""
}

// setPageHeaders writes X-Total-Count and a Link header with first, prev, next and last. A negative total means it is
// unknown, so next rests on hasNext and last is left out.
func setPageHeaders(w http.ResponseWriter, r *http.Request, p pageParams, total int, hasNext bool) {
	var links []string
	link := func(page int, rel string) {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(p.perPage))
		links = append(links, fmt.Sprintf(`<%s?%s>; rel="%s"`, r.URL.EscapedPath(), q.Encode(), rel))
	}
	last := 0
	if total >= 0 {
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		last = max(1, (total+p.perPage-1)/p.perPage)
		hasNext = p.page < last
	}
	if hasNext {
		link(p.page+1, "next")
	}
	if total >= 0 && p.page < last {
		link(last, "last")
	}
	if p.page > 1 {
		link(1, "first")
		link(p.page-1, "prev")
	}
	if len(links) > 0 {
		w.Header().Set("Link", strings.Join(links, ", "))
	}
}
