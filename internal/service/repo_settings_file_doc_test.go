package service

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestSettingsFileDoc_ExampleHoldsEveryField(t *testing.T) {
	doc, err := os.ReadFile("../../docs/settings-file.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "```json\n")
	example, _, closed := strings.Cut(rest, "```")
	if !ok || !closed {
		t.Fatal("no JSON example")
	}
	if _, err := parseSettingsFile([]byte(example)); err != nil {
		t.Fatal(err)
	}
	var f model.RepoSettingsFile
	if err := json.Unmarshal([]byte(example), &f); err != nil {
		t.Fatal(err)
	}
	var shown, full any
	written, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal([]byte(example), &shown) != nil || json.Unmarshal(written, &full) != nil {
		t.Fatal("not JSON")
	}
	a, _ := json.Marshal(shown)
	b, _ := json.Marshal(full)
	if string(a) != string(b) {
		t.Errorf("the example leaves fields out:\n%s\n%s", a, b)
	}
}
