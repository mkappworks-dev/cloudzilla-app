package main

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
)

func TestPrintStack(t *testing.T) {
	var b strings.Builder
	err := printStack(&b, "main", []stackRow{
		{Branch: "store", Number: 4, Title: "Add the store", State: "open", Reviews: "2 approvals", Checks: "success"},
		{Branch: "api", Number: 5, Title: "Serve it", State: "needs restack", RestackReason: "conflict in api.go", Reviews: "changes requested", Current: true},
		{Branch: "ui", State: "not submitted"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `○ ui
│   not submitted
● #5 Serve it (api)
│   needs restack: conflict in api.go · changes requested
○ #4 Add the store (store)
│   open · 2 approvals · checks: success
┴ main
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestReviewSummary_CountsEachReviewersLastVerdict(t *testing.T) {
	r := func(author, state string) cli.Review { return cli.Review{AuthorName: author, State: state} }
	for want, reviews := range map[string][]cli.Review{
		"no approvals":      {r("ada", cli.ReviewCommented)},
		"1 approval":        {r("ada", cli.ReviewChangesRequested), r("ada", cli.ReviewApproved), r("ada", cli.ReviewCommented)},
		"2 approvals":       {r("ada", cli.ReviewApproved), r("bob", cli.ReviewApproved)},
		"changes requested": {r("ada", cli.ReviewApproved), r("bob", cli.ReviewChangesRequested)},
	} {
		if got := reviewSummary(reviews); got != want {
			t.Errorf("reviewSummary(%v) = %q, want %q", reviews, got, want)
		}
	}
}

func TestStackChain(t *testing.T) {
	links := map[string]stackLink{"a": {parent: "main"}, "b": {parent: "a"}, "c": {parent: "b"}, "x": {parent: "y"}, "y": {parent: "x"}}
	for _, from := range []string{"a", "b", "c"} {
		chain, base, err := stackChain(links, from)
		if err != nil || base != "main" || strings.Join(chain, " ") != "a b c" {
			t.Errorf("from %s: %v on %q, %v", from, chain, base, err)
		}
	}
	links["b2"] = stackLink{parent: "a"}
	if chain, _, err := stackChain(links, "c"); err != nil || strings.Join(chain, " ") != "a b c" {
		t.Errorf("above a fork: %v, %v", chain, err)
	}
	for from, want := range map[string]string{"a": "b and b2 all build on a", "main": "not in a stack", "x": "loops"} {
		if _, _, err := stackChain(links, from); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("from %s: %v, want %q", from, err, want)
		}
	}
}
