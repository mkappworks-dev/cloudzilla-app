package view

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestDeletionDialogGoes_OnlyWhatTheKindHas(t *testing.T) {
	for kind, cards := range map[string]bool{model.ThreadKindIssue: true, model.ThreadKindPull: true, model.ThreadKindDiscussion: false} {
		goes := strings.Join(DeletionDialogData{Kind: kind}.Goes(), "\n")
		if strings.Contains(goes, "project cards") != cards {
			t.Errorf("%s: %s", kind, goes)
		}
	}
}
