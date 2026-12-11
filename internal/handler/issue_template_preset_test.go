package handler

import (
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPresetIssueMetadata_MatchesNamesInAnyCaseAndDropsUnknown(t *testing.T) {
	data := view.IssueNewData{
		Collaborators: []string{"Alice", "bob"},
		Labels:        []model.Label{{ID: 7, Name: "bug"}, {ID: 9, Name: "Needs Triage"}},
	}
	presetIssueMetadata(&data, &service.IssueTemplate{
		Assignees: []string{"alice", "ghost", "ALICE"},
		Labels:    []string{"needs triage", "wontexist", "bug"},
	})
	if want := []string{"Alice"}; !reflect.DeepEqual(data.PresetAssignees, want) {
		t.Errorf("assignees = %v, want %v", data.PresetAssignees, want)
	}
	if want := []string{"9", "7"}; !reflect.DeepEqual(data.PresetLabels, want) {
		t.Errorf("labels = %v, want %v", data.PresetLabels, want)
	}
}
