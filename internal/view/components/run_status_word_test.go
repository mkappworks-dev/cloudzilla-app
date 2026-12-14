package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunStatusWord_OnlyCancelledAndSkipped(t *testing.T) {
	render := func(status string) string {
		var buf bytes.Buffer
		if err := RunStatusWord(status).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render: %v", err)
		}
		return buf.String()
	}
	for status, word := range map[string]string{"cancelled": "Cancelled", "skipped": "Skipped"} {
		out := render(status)
		if !strings.Contains(out, ">"+word+"</span>") || !strings.Contains(out, `aria-hidden="true"`) {
			t.Errorf("%s: want a hidden %q word, got %q", status, word, out)
		}
	}
	for _, status := range []string{"queued", "waiting", "running", "success", "failure", "pending", "error"} {
		if out := render(status); out != "" {
			t.Errorf("%s: want no word, got %q", status, out)
		}
	}
}
