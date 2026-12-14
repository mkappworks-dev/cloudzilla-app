package pages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestRepoSettings_RenameExplainsDisabled(t *testing.T) {
	for _, canManage := range []bool{true, false} {
		var sb strings.Builder
		data := view.RepoSettingsData{Repo: model.Repository{ID: 1, Name: "widgets"}, Owner: "acme", RepoName: "widgets", CanManage: canManage}
		if err := pages.RepoSettings(data).Render(context.Background(), &sb); err != nil {
			t.Fatalf("render: %v", err)
		}
		if got := strings.Contains(sb.String(), "Change the name to enable Rename."); got != canManage {
			t.Errorf("CanManage %v: hint shown = %v, want %v", canManage, got, canManage)
		}
	}
}
