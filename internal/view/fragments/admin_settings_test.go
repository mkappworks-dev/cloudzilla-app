package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestAdminSettings_StatesWhatEachToggleDoes(t *testing.T) {
	var buf bytes.Buffer
	data := view.AdminSettingsFragData{Settings: []model.SiteSetting{
		{Key: "allow_login", Value: "true"}, {Key: "allow_registration", Value: "true"},
	}}
	if err := AdminSettings(data).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"only superadmins and accounts created from an invitation can still sign in",
		"only people with an invitation can create an account",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("settings lack %q", want)
		}
	}
}
