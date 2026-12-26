package view

import (
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
)

func TestSecretTypes_NameEveryBuiltinRule(t *testing.T) {
	var named []string
	for _, st := range SecretTypes {
		named = append(named, st.ID)
	}
	want := secretscan.BuiltinTypes()
	slices.Sort(named)
	slices.Sort(want)
	if !slices.Equal(named, want) {
		t.Errorf("SecretTypes = %v, want the scanner's %v", named, want)
	}
}
