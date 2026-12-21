package pages

import (
	"encoding/json"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

// branchListVals is the list's search, sort and page, sent with a create so the list re-renders as the page shows it.
func branchListVals(d view.BranchesFragData) string {
	b, _ := json.Marshal(map[string]string{"q": d.Query, "sort": d.Sort, "page": strconv.Itoa(d.Page), "tq": d.TagQuery})
	return string(b)
}

func tagListVals(d view.TagsFragData) string {
	b, _ := json.Marshal(map[string]string{"q": d.BranchQuery, "sort": d.BranchSort, "tq": d.Query})
	return string(b)
}
