package pages

import (
	"encoding/json"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func branchListVals(d view.BranchesFragData) string {
	b, _ := json.Marshal(map[string]string{"q": d.Query, "sort": d.Sort, "page": strconv.Itoa(d.Page)})
	return string(b)
}

func tagListVals(d view.TagsFragData) string {
	b, _ := json.Marshal(map[string]string{"q": d.Query, "page": strconv.Itoa(d.Page)})
	return string(b)
}
