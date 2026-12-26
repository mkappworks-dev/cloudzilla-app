package service

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const awsRule = "aws_access_key_id"

func newRuleFixture(t *testing.T) (*SecretRuleService, *sql.DB, int64) {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, owner, "owner"+suffix, suffix)
	return NewSecretRuleService(store.New(db).SecretRule), db, repoID
}

func choice(m secretscan.Mode) SecretModeChoice { return SecretModeChoice{Mode: &m} }

func required(m secretscan.Mode) SecretModeChoice { return SecretModeChoice{Mode: &m, Required: true} }

func setMode(t *testing.T, s *SecretRuleService, repoID int64, key string, c SecretModeChoice) {
	t.Helper()
	if _, err := s.SetModes(context.Background(), repoID, map[string]SecretModeChoice{key: c}); err != nil {
		t.Fatal(err)
	}
}

func awsMode(t *testing.T, s *SecretRuleService, repoID int64, path string) secretscan.Mode {
	t.Helper()
	rs, err := s.For(context.Background(), repoID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rs.Scan(path, []byte(awsKey), 1<<20) {
		return f.Mode
	}
	return secretscan.Off
}

func TestSecretRules_ResolutionOrder(t *testing.T) {
	s, _, repoID := newRuleFixture(t)
	want := func(what string, mode secretscan.Mode) {
		t.Helper()
		if got := awsMode(t, s, repoID, "a.go"); got != mode {
			t.Errorf("%s: %s, want %s", what, got, mode)
		}
	}
	want("built-in default", secretscan.Block)
	setMode(t, s, InstanceSecretRules, awsRule, choice(secretscan.Block))
	if c, err := s.Settings(context.Background(), InstanceSecretRules); err != nil {
		t.Fatal(err)
	} else if r, _ := c.Rule(awsRule); r.Own != nil {
		t.Error("the instance's form pinned a rule nobody changed")
	}
	setMode(t, s, InstanceSecretRules, awsRule, choice(secretscan.Alert))
	want("instance mode", secretscan.Alert)
	setMode(t, s, repoID, awsRule, choice(secretscan.Off))
	want("repository mode", secretscan.Off)
	setMode(t, s, InstanceSecretRules, awsRule, required(secretscan.Alert))
	want("a required mode raises a weaker one", secretscan.Alert)
	setMode(t, s, repoID, awsRule, choice(secretscan.Block))
	want("a repository may be stricter than required", secretscan.Block)
	setMode(t, s, repoID, awsRule, SecretModeChoice{})
	want("back to the instance's", secretscan.Alert)
}

func TestSecretRules_RefusedModes(t *testing.T) {
	s, _, repoID := newRuleFixture(t)
	setMode(t, s, InstanceSecretRules, awsRule, required(secretscan.Block))
	tests := []struct {
		name   string
		repoID int64
		key    string
		choice SecretModeChoice
		want   error
	}{
		{"below the floor", repoID, awsRule, choice(secretscan.Alert), ErrSecretModeBelowFloor},
		{"required off", InstanceSecretRules, awsRule, required(secretscan.Off), ErrSecretModeRequired},
		{"required default", InstanceSecretRules, awsRule, SecretModeChoice{Required: true}, ErrSecretModeRequired},
		{"required by a repository", repoID, "jwt_secret", required(secretscan.Block), ErrSecretModeRequired},
		{"Cloudzilla tokens", InstanceSecretRules, secretscan.CloudzillaToken, choice(secretscan.Off), ErrSecretRuleNotFound},
		{"unknown rule", repoID, "nope", choice(secretscan.Off), ErrSecretRuleNotFound},
	}
	for _, tt := range tests {
		if _, err := s.SetModes(context.Background(), tt.repoID, map[string]SecretModeChoice{tt.key: tt.choice}); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	if got := awsMode(t, s, repoID, "a_test.go"); got != secretscan.Block {
		t.Errorf("a required rule on a test path: %s, want block", got)
	}
}

func TestSecretRules_Paths(t *testing.T) {
	s, _, repoID := newRuleFixture(t)
	ctx := context.Background()
	if got := awsMode(t, s, repoID, "a_test.go"); got != secretscan.Alert {
		t.Errorf("a test path by default: %s, want alert", got)
	}
	changes, err := s.SetPaths(ctx, repoID, SecretPathsInput{Alert: []string{"docs/**", "", "docs/**"}, Off: []string{" vendor/** "}})
	if err != nil || len(changes) != 3 {
		t.Fatalf("changes = %+v, err = %v", changes, err)
	}
	for path, want := range map[string]secretscan.Mode{
		"a_test.go": secretscan.Block, "docs/a.md": secretscan.Alert, "vendor/a.go": secretscan.Off,
	} {
		if got := awsMode(t, s, repoID, path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	for _, bad := range []SecretPathsInput{
		{Alert: []string{"/docs"}}, {Alert: []string{"!docs"}}, {Alert: []string{"a[b]"}}, {Alert: []string{"++"}},
		{Alert: []string{"docs/**"}, Off: []string{"docs/**"}},
	} {
		var input *SecretRuleInputError
		if _, err := s.SetPaths(ctx, repoID, bad); !errors.As(err, &input) {
			t.Errorf("%+v: %v, want an input error", bad, err)
		}
	}
}

func TestSecretRules_ChangesQueueARecheck(t *testing.T) {
	s, db, repoID := newRuleFixture(t)
	ctx := context.Background()
	settle := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, `UPDATE repo_secret_scans SET state = 'done', recheck_done = recheck_requested`); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what string, recheck bool, state string) {
		t.Helper()
		var due bool
		var got string
		if err := db.QueryRowContext(ctx,
			`SELECT recheck_requested > recheck_done, state FROM repo_secret_scans WHERE repo_id = $1`, repoID).Scan(&due, &got); err != nil {
			t.Fatal(err)
		}
		if due != recheck || got != state {
			t.Errorf("%s: re-check due = %v, state = %q; want %v, %q", what, due, got, recheck, state)
		}
		settle()
	}
	settle()
	setMode(t, s, repoID, awsRule, choice(secretscan.Off))
	want("turned off", true, "done")
	setMode(t, s, repoID, awsRule, choice(secretscan.Off))
	want("unchanged", false, "done")
	setMode(t, s, repoID, awsRule, SecretModeChoice{})
	want("turned on", true, "pending")
	setMode(t, s, InstanceSecretRules, awsRule, required(secretscan.Block))
	want("required by the instance", true, "pending")
	if _, err := s.SetPaths(ctx, repoID, SecretPathsInput{Off: []string{"vendor/**"}, UseInstancePaths: true}); err != nil {
		t.Fatal(err)
	}
	want("path ignored", true, "pending")
	if _, err := s.SetPaths(ctx, repoID, SecretPathsInput{Alert: []string{"docs/**"}, Off: []string{"vendor/**"}, UseInstancePaths: true}); err != nil {
		t.Fatal(err)
	}
	want("path alerts only", true, "done")
	if _, err := s.SetPaths(ctx, repoID, SecretPathsInput{UseInstancePaths: true}); err != nil {
		t.Fatal(err)
	}
	want("path no longer ignored", true, "pending")
}
