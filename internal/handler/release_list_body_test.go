package handler

import "testing"

func TestReleaseListBody_DropsOnlyALeadingWhatsChangedHeading(t *testing.T) {
	for in, want := range map[string]string{
		"## What's changed\n\n* a fix":          "* a fix",
		"# What’s Changed:\r\n* a fix":          "* a fix",
		"Intro\n\n## What's changed\n\n* a fix": "Intro\n\n## What's changed\n\n* a fix",
		"## Highlights\n\n* a fix":              "## Highlights\n\n* a fix",
	} {
		if got := releaseListBody(in); got != want {
			t.Errorf("releaseListBody(%q) = %q, want %q", in, got, want)
		}
	}
}
