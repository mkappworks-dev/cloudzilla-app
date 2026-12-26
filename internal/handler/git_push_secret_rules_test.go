package handler_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func setSecretMode(t *testing.T, svcs *service.Services, repoID int64, mode secretscan.Mode, required bool) {
	t.Helper()
	if _, err := svcs.SecretRule.SetModes(context.Background(), repoID,
		map[string]service.SecretModeChoice{"aws_access_key_id": {Mode: &mode, Required: required}}); err != nil {
		t.Fatal(err)
	}
}

func TestPushProtection_RuleSettings(t *testing.T) {
	key := "AWS_ACCESS_KEY_ID=" + awsKey + "\n"
	tests := []struct {
		name    string
		setup   func(*testing.T, *pushEnv)
		tune    func(*config.SecretScanningConfig)
		path    string
		refused bool
		alerts  int
	}{
		{name: "block", path: "a.env", refused: true, alerts: 1},
		{name: "alert", path: "a.env", alerts: 1, setup: func(t *testing.T, e *pushEnv) { setSecretMode(t, e.svcs, e.r.id, secretscan.Alert, false) }},
		{name: "off", path: "a.env", setup: func(t *testing.T, e *pushEnv) { setSecretMode(t, e.svcs, e.r.id, secretscan.Off, false) }},
		{name: "test path", path: "a_test.go", alerts: 1},
		{name: "required rule on a test path", path: "a_test.go", refused: true, alerts: 1,
			setup: func(t *testing.T, e *pushEnv) {
				setSecretMode(t, e.svcs, service.InstanceSecretRules, secretscan.Block, true)
			}},
		{name: "push protection off", path: "a.env", alerts: 1, tune: func(c *config.SecretScanningConfig) { c.PushProtection = false }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newPushEnv(t, testutil.OpenFreshTestDB(t), tt.tune)
			if tt.setup != nil {
				tt.setup(t, e)
			}
			c := testutil.NewPushClient(t, e.r.git)
			got := e.push(t, c, create(topicRef, c.Commit(e.r.mainTip, map[string]string{tt.path: key}, "add")))[topicRef]
			if refused := strings.HasPrefix(got, "secret detected"); refused != tt.refused || (!refused && got != "ok") {
				t.Errorf("status = %q, want refused = %v", got, tt.refused)
			}
			if !tt.refused {
				e.waitPostReceive(t, 1)
			}
			if n := len(e.alerts(t)); n != tt.alerts {
				t.Errorf("%d alerts, want %d", n, tt.alerts)
			}
		})
	}
}

type brokenRules struct{}

func (brokenRules) For(context.Context, int64) (*secretscan.Ruleset, error) {
	return nil, errors.New("db down")
}

func TestPushProtection_RulesFailToLoad_StillBlocks(t *testing.T) {
	logs := captureSlog(t)
	e := newPushEnv(t, testutil.OpenTestDB(t), nil)
	e.svcs.PushScan.WithRules(brokenRules{})
	c := testutil.NewPushClient(t, e.r.git)

	refs := e.push(t, c, create(topicRef, c.Commit(e.r.mainTip, keyFile(), "add key")))

	if got, want := refs[topicRef], e.wantRefusal(1); got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if !strings.Contains(logs.String(), "load rules, using the built-in defaults") {
		t.Error("the failure was not logged")
	}
}
