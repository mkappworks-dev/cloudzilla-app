package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestReleaseWebhook_SelectedEventIsDelivered(t *testing.T) {
	e := newRunnerEnvWith(t, func(c *config.Config) { c.Webhook.AllowLocalNetworks = true })
	ctx := context.Background()
	c := newHookCatcher(t)
	wh, err := e.svcs.Webhook.Create(ctx, e.r.id, c.srv.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/repos%s/hooks/%d", e.r.path, wh.ID)

	wantCode(t, e.call(t, http.MethodPatch, path, e.r.owner.token, map[string]string{"events": "push,release"}), http.StatusNoContent)

	release := model.Release{RepoID: e.r.id, TagName: "v1.0.0", Name: "One"}
	e.svcs.Webhook.Dispatch(e.r.id, "release", e.svcs.Webhook.ReleasePayload("published", "o", "r", release))
	eventually(t, "the release delivery", func() bool { return c.count() == 1 })
	if got := c.first().event; got != "release" {
		t.Errorf("X-Cloudzilla-Event = %q, want release", got)
	}
}
