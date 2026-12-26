package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const entraGroupsLink = "http://schemas.microsoft.com/claims/groups.link"

// withSAMLGroups maps each group to the team of the same position in the organization "acme".
func withSAMLGroups(t *testing.T, sso *SSOService, db *sql.DB, groupTeam map[string]string) {
	t.Helper()
	ctx := context.Background()
	sync := NewGroupSyncService(store.NewGroupSyncStore(db), NewAuditService(store.NewAuditLogStore(db)))
	sso.WithGroupSync(sync)
	if err := sync.SaveSettings(ctx, model.GroupSyncSettings{Source: model.GroupSourceSAML, Attribute: "groups"}); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO organizations (name) VALUES ('acme')`)
	for group, team := range groupTeam {
		testutil.Exec(t, db, `INSERT INTO teams (org_id, name, slug) SELECT id, $1, $1 FROM organizations WHERE name = 'acme'`, team)
		if _, err := sync.AddMapping(ctx, model.GroupSourceSAML, group, "acme/"+team); err != nil {
			t.Fatal(err)
		}
	}
}

func teamsOf(t *testing.T, db *sql.DB, userID int64) string {
	t.Helper()
	var s string
	if err := db.QueryRow(`SELECT COALESCE(string_agg(t.slug, ' ' ORDER BY t.slug), '') FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id = $1`, userID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSAMLGroups_FromARealKeycloakResponse(t *testing.T) {
	svc, db := newSSOTestService(t)
	withSAMLGroups(t, svc, db, map[string]string{"engineering": "eng", "Release Managers": "release", "sales": "sales"})
	resp := saveKeycloakSAML(t, svc)
	svc.now = func() time.Time { return keycloakValidAt }

	u, _, err := callback(svc, resp)
	if err != nil {
		t.Fatal(err)
	}
	if got := teamsOf(t, db, u.ID); got != "eng release" {
		t.Errorf("teams of a new account = %q, want those of both groups", got)
	}
}

func TestSAMLGroups_AtEachSignIn(t *testing.T) {
	svc, db := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	withSAMLGroups(t, svc, db, map[string]string{"engineering": "eng"})
	testutil.Exec(t, db, `INSERT INTO teams (org_id, name, slug) SELECT id, 'hand', 'hand' FROM organizations`)
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	n := 0
	signIn := func(cb SAMLCallback, attrs map[string]string) int64 {
		t.Helper()
		n++
		spec := validSAMLSpec(fmt.Sprintf("_groups%d", n))
		for k, v := range attrs {
			spec.Attrs[k] = v
		}
		u, token, err := svc.HandleSAMLCallback(context.Background(), base64.StdEncoding.EncodeToString([]byte(buildSAMLResponse(t, idpSigner(), spec))), cb)
		if err != nil || token == "" {
			t.Fatalf("sign-in: %v", err)
		}
		return u.ID
	}
	in := map[string]string{"Groups": "engineering"}
	uid := signIn(SAMLCallback{}, in)
	testutil.Exec(t, db, `INSERT INTO team_members (team_id, user_id) SELECT id, $1 FROM teams WHERE slug = 'hand'`, uid)

	steps := []struct {
		name  string
		cb    SAMLCallback
		attrs map[string]string
		want  string
	}{
		{"Entra's link", SAMLCallback{}, map[string]string{entraGroupsLink: "https://graph.test.invalid"}, "eng hand"},
		{"a confirmation without groups", SAMLCallback{Reauth: true}, nil, "eng hand"},
		{"an empty attribute", SAMLCallback{}, map[string]string{"groups": " "}, "hand"},
		{"a confirmation with groups", SAMLCallback{Reauth: true}, in, "hand"},
		{"the group again", SAMLCallback{}, in, "eng hand"},
		{"no attribute", SAMLCallback{}, nil, "hand"},
		{"another case of the group", SAMLCallback{}, map[string]string{"groups": "Engineering"}, "hand"},
	}
	for _, s := range steps {
		logs.Reset()
		signIn(s.cb, s.attrs)
		if got := teamsOf(t, db, uid); got != s.want {
			t.Errorf("after %s: teams = %q, want %q", s.name, got, s.want)
		}
		if warned := strings.Contains(logs.String(), "level=WARN"); warned != (s.attrs[entraGroupsLink] != "") {
			t.Errorf("after %s: warned = %v", s.name, warned)
		}
	}

	logs.Reset()
	testutil.Exec(t, db, `ALTER TABLE idp_group_members RENAME TO gone`)
	signIn(SAMLCallback{}, in)
	if !strings.Contains(logs.String(), "level=ERROR") {
		t.Error("a failed sync was not logged")
	}
}
