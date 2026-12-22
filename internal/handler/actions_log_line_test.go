package handler

import "testing"

func TestLogLineMarksFailures(t *testing.T) {
	cases := map[string]bool{
		"--- FAIL: TestRetryBackoff (0.04s)":    true,
		"FAIL ./internal/retry  0.09s":          true,
		"ERROR: build failed":                   true,
		"  ERROR deploy":                        true,
		"exit status 1":                         true,
		"Process completed with exit code 2.":   true,
		"exit status 0":                         false,
		"ok   ./internal/retry    0.09s":        false,
		"FAILED_COUNT=0 is fine":                false,
		"retry_test.go:41: backoff = 400ms":     false,
		"\x1b[31mred output\x1b[0m":             true,
		"\x1b[1mFAIL\x1b[0m ./internal/retry":   true,
		"\x1b[33m--- \x1b[1mFAIL\x1b[0m: TestX": true,
		"exit \x1b[1mstatus\x1b[0m 1":           true,
		"\x1b[1mok\x1b[0m ./internal/retry":     false,
		"a mid-line ERROR is not a prefix":      false,
	}
	for text, want := range cases {
		if got := logLine(0, text).Error; got != want {
			t.Errorf("logLine(%q).Error = %v, want %v", text, got, want)
		}
	}
}
