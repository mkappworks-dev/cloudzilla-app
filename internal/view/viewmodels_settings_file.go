package view

import (
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type SettingsImportData struct {
	Owner    string
	RepoName string
	Branches bool

	FileName string
	Error    string
	Plan     *model.SettingsPlan
	Replace  bool
	Stale    bool
}

func (d SettingsImportData) ID() string {
	if d.Branches {
		return "settings-import-branches"
	}
	return "settings-import-repo"
}

func (d SettingsImportData) SettingsURL() string {
	return "/" + d.Owner + "/" + d.RepoName + "/settings"
}

func (d SettingsImportData) URL(action string) string {
	u := d.SettingsURL() + "/" + action
	if d.Branches {
		u += "?only=branches"
	}
	return u
}

func (d SettingsImportData) Title() string {
	if d.Branches {
		return "Import branch rules"
	}
	return "Import settings"
}

func (d SettingsImportData) Hint() string {
	if d.Branches {
		return "A JSON file exported from Branch protection, or a whole settings file. Only its branch rules are used. Up to 1 MB."
	}
	return "A JSON file from Export settings, on this or another repository. Up to 1 MB."
}

func (d SettingsImportData) ErrorTitle() string {
	if d.FileName == "" {
		return "The file can't be imported"
	}
	return d.FileName + " can't be imported"
}

func (d SettingsImportData) NothingToDo() bool { return d.Plan.Changes+d.Plan.Removals == 0 }

func (d SettingsImportData) ApplyLabel() string {
	changes, removals := d.Plan.Changes, d.Plan.Removals
	switch {
	case changes == 0 && removals > 0:
		return "Remove " + strconv.Itoa(removals)
	case changes == 0:
		return "Apply"
	case removals > 0:
		return "Apply " + strconv.Itoa(changes) + ", remove " + strconv.Itoa(removals)
	case d.Branches:
		return "Apply " + countOf(changes, "rule")
	}
	return "Apply " + countOf(changes, "change")
}

func (d SettingsImportData) Toast() string {
	noun := "setting"
	if d.Branches {
		noun = "branch rule"
	}
	if d.Plan.Changes == 0 {
		return countOf(d.Plan.Removals, noun) + " removed"
	}
	out := countOf(d.Plan.Changes, noun) + " imported"
	if d.Plan.Removals > 0 {
		out += ", " + strconv.Itoa(d.Plan.Removals) + " removed"
	}
	return out
}

func (d SettingsImportData) Removable() string {
	var names []string
	for _, s := range d.Plan.Sections {
		if s.Removable != "" {
			names = append(names, s.Removable)
		}
	}
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
