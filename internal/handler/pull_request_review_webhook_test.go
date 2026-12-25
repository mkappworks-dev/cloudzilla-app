package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestPullRequestReviewWebhook_OffByDefaultAndSavedFromTheSettingsForm(t *testing.T) {
	e := newRunnerEnvWith(t, func(c *config.Config) { c.Webhook.AllowLocalNetworks = true })
	ctx := context.Background()
	wh, err := e.svcs.Webhook.Create(ctx, e.r.id, "http://127.0.0.1:9/hook", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(wh.Events, "pull_request_review") {
		t.Fatalf("a new hook subscribes to %q, want pull_request_review off", wh.Events)
	}
	path := fmt.Sprintf("/api/v1/repos%s/hooks/%d", e.r.path, wh.ID)

	form := url.Values{"push": {"1"}, "pull_request_review": {"1"}}
	req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Authorization", "Bearer "+e.r.owner.token)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code >= 300 {
		t.Fatalf("form PATCH = %d %s", rr.Code, rr.Body)
	}

	hooks, _ := e.svcs.Webhook.ListByRepo(ctx, e.r.id)
	if len(hooks) != 1 || hooks[0].Events != "push,pull_request_review" {
		t.Errorf("events after the form save = %+v", hooks)
	}
}

func TestPullRequestReviewWebhook_PatchAcceptsTheEventAndRejectsATypo(t *testing.T) {
	e := newRunnerEnvWith(t, func(c *config.Config) { c.Webhook.AllowLocalNetworks = true })
	wh, err := e.svcs.Webhook.Create(context.Background(), e.r.id, "http://127.0.0.1:9/hook", "", "")
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/repos%s/hooks/%d", e.r.path, wh.ID)

	wantCode(t, e.call(t, http.MethodPatch, path, e.r.owner.token, map[string]string{"events": "pull_request,pull_request_review"}), http.StatusNoContent)
	wantCode(t, e.call(t, http.MethodPatch, path, e.r.owner.token, map[string]string{"events": "pull_request_reviews"}), http.StatusBadRequest)

	hooks, _ := e.svcs.Webhook.ListByRepo(context.Background(), e.r.id)
	if len(hooks) != 1 || hooks[0].Events != "pull_request,pull_request_review" {
		t.Errorf("events = %+v", hooks)
	}
}
