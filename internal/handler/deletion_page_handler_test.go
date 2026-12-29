package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestItemOf(t *testing.T) {
	for path, want := range map[string]itemPath{
		"/bob/app/issues/42":                       {"bob", "app", model.ThreadKindIssue, 42},
		"/bob/app/pulls/42/files":                  {"bob", "app", model.ThreadKindPull, 42},
		"/fragments/bob/app/discussions/42/delete": {"bob", "app", model.ThreadKindDiscussion, 42},
		"/api/v1/repos/bob/app/issues/42/comments": {"bob", "app", model.ThreadKindIssue, 42},
		"/fragmentsbob/app/issues/42":              {"fragmentsbob", "app", model.ThreadKindIssue, 42},
		"/api/v1/repos/fragments-io/app/issues/42": {"fragments-io", "app", model.ThreadKindIssue, 42},
	} {
		if got, ok := itemOf(path); !ok || got != want {
			t.Errorf("%s: %+v, %v; want %+v", path, got, ok, want)
		}
	}
	for _, path := range []string{"/", "/bob/app/issues", "/bob/app/issues/new", "/bob/app/wiki/42", "/api/v1/repos/bob/app"} {
		if got, ok := itemOf(path); ok {
			t.Errorf("%s: %+v, want nothing", path, got)
		}
	}
}
