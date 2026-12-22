package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestHistoryFilterBarMarksActiveMenus(t *testing.T) {
	var buf bytes.Buffer
	d := HistoryFilterData{Since: "2026-03-01", Until: "2026-03-31", Merges: "only"}
	if err := HistoryFilterBar(d).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	summaries := map[string]string{}
	for _, part := range strings.Split(buf.String(), "<summary")[1:] {
		body := part[strings.Index(part, ">")+1 : strings.Index(part, "</summary>")]
		summaries[strings.Fields(body)[0]] = body
	}
	for title, want := range map[string]string{"Date": `aria-label="2 filters set">2<`, "Merges": `aria-label="1 filter set">1<`} {
		if !strings.Contains(summaries[title], want) {
			t.Errorf("%s menu isn't marked active: %s", title, summaries[title])
		}
	}
	if strings.Contains(summaries["Author"], "set\"") {
		t.Error("Author has no filter and shouldn't be marked")
	}
}
