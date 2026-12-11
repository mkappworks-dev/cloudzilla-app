package service

import "testing"

func TestRecoveryContactHref(t *testing.T) {
	for in, want := range map[string]string{
		"help@example.com":          "mailto:help@example.com",
		"https://help.example.com/": "https://help.example.com/",
		"http://intranet/it":        "http://intranet/it",
		"javascript:alert(1)":       "",
		"Help <help@example.com>":   "",
		"help@example.com?cc=x":     "",
		"ftp://example.com":         "",
		"just text":                 "",
	} {
		if got := RecoveryContactHref(in); got != want {
			t.Errorf("RecoveryContactHref(%q) = %q, want %q", in, got, want)
		}
	}
}
