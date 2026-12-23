package components

import (
	"strings"
	"testing"
)

func TestMergeabilityBox_RequiredChecksRowNamesWhatHoldsItBack(t *testing.T) {
	d := writerBox()
	d.RequiredChecks, d.PassingChecks, d.FailingChecks = 4, 1, 1
	d.HeldChecks = []HeldCheck{
		{Name: "ci/test", State: "failure", Description: "Failed after 2m", URL: "https://ci.example/9"},
		{Name: "ci/lint", State: "pending", Description: "Running"},
		{Name: "ci/scan"},
	}
	out := renderBox(t, d)
	assertOrder(t, out, `href="/o/r/pulls/1/checks"`, "1 of 4 required checks passed</a>",
		`href="https://ci.example/9"`, ">ci/test</a>", "Failed after 2m",
		`href="/o/r/pulls/1/checks"`, ">ci/lint</a>", "Running",
		">ci/scan</a>", "Not reported yet")
	if strings.Contains(out, "View checks") {
		t.Errorf("the row has the link, so the footer needs none: %s", out)
	}
}

func TestMergeabilityBox_NeverLinksAnUnsafeCheckTarget(t *testing.T) {
	d := writerBox()
	d.RequiredChecks, d.FailingChecks = 1, 1
	d.HeldChecks = []HeldCheck{{Name: "ci/test", State: "failure", URL: "javascript:alert(1)"}}
	if out := renderBox(t, d); strings.Contains(out, "javascript:") {
		t.Errorf("an outside system sets the target, so it must be sanitized: %s", out)
	}
}

func TestMergeabilityBox_NamesFiveHeldChecksAtMost(t *testing.T) {
	d := writerBox()
	d.RequiredChecks = 7
	for _, n := range []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7"} {
		d.HeldChecks = append(d.HeldChecks, HeldCheck{Name: n})
	}
	out := renderBox(t, d)
	if !strings.Contains(out, ">c5</a>") || strings.Contains(out, ">c6</a>") || !strings.Contains(out, "and 2 more") {
		t.Errorf("want five names and the count of the rest: %s", out)
	}
}

func TestMergeabilityBox_BlockingRulesLinkToTheirFix(t *testing.T) {
	d := writerBox()
	d.FilesURL, d.UnresolvedThreads, d.FirstUnresolvedThreadID = "/o/r/pulls/1/files", 2, 8
	d.RuleBlocks = []RuleBlock{
		{Kind: BlockerResolvedThreads, Label: "2 unresolved conversations"},
		{Kind: BlockerSignedCommits, Label: "Commit abc1234 is not verified", LinkText: "abc1234", Href: "/o/r/commit/abc1234ff"},
		{Kind: BlockerCodeOwners, Label: "Needs code owner approval: @ada"},
	}
	out := renderBox(t, d)
	assertOrder(t, out, `href="/o/r/pulls/1/files#thread-8"`, ">2 unresolved conversations</a>",
		"Commit ", `href="/o/r/commit/abc1234ff"`, ">abc1234</a> is not verified", "Needs code owner approval: @ada")
}
