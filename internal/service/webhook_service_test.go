package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestWebhookBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		wantMin time.Duration
		wantMax time.Duration
	}{
		{attempt: 1, wantMin: 1 * time.Minute, wantMax: 1*time.Minute + time.Second},
		{attempt: 2, wantMin: 5 * time.Minute, wantMax: 5*time.Minute + time.Second},
		{attempt: 3, wantMin: 30 * time.Minute, wantMax: 30*time.Minute + time.Second},
		{attempt: 4, wantMin: 2 * time.Hour, wantMax: 2*time.Hour + time.Second},
		{attempt: 5, wantMin: 8 * time.Hour, wantMax: 8*time.Hour + time.Second},
		{attempt: 10, wantMin: 8 * time.Hour, wantMax: 8*time.Hour + time.Second},
	}
	for _, tt := range tests {
		d := webhookBackoff(tt.attempt)
		if d < tt.wantMin || d > tt.wantMax {
			t.Errorf("webhookBackoff(%d) = %v, want [%v, %v]", tt.attempt, d, tt.wantMin, tt.wantMax)
		}
	}
}

func TestComputeHMAC_MatchesReference(t *testing.T) {
	payload := []byte(`{"event":"push"}`)
	secret := "mysecret"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))

	got := computeHMAC(payload, secret)
	if got != want {
		t.Errorf("computeHMAC mismatch\n got  %q\n want %q", got, want)
	}
}

func TestComputeHMAC_EmptySecret_Succeeds(t *testing.T) {
	got := computeHMAC([]byte("payload"), "")
	if got == "" {
		t.Error("computeHMAC with empty secret must return a non-empty hex digest")
	}
}

func TestPushPayload_CarriesTheRequiredFields(t *testing.T) {
	repo := model.Repository{Name: "testrepo", OwnerName: "bob"}
	payload := (&WebhookService{}).PushPayload(repo, "alice", PushRef{Ref: "refs/heads/feature/my-branch", After: "deadbeef"})
	if payload["ref"] != "refs/heads/feature/my-branch" || payload["after"] != "deadbeef" {
		t.Errorf("ref %v, after %v", payload["ref"], payload["after"])
	}
	for key, want := range map[string]string{"pusher": "alice", "repository": "testrepo"} {
		if got := fmt.Sprint(payload[key]); !strings.Contains(got, want) {
			t.Errorf("%s = %s, want %s in it", key, got, want)
		}
	}
}

func TestIssuePayload_CarriesTheCloseReasonWhileClosed(t *testing.T) {
	svc := NewWebhookService(nil, config.WebhookConfig{})
	closed := svc.IssuePayload("closed", model.Repository{}, model.Issue{State: model.IssueStateClosed, CloseReason: model.IssueCloseNotPlanned})
	if got := closed["issue"].(map[string]any)["close_reason"]; got != model.IssueCloseNotPlanned {
		t.Errorf("closed payload close_reason = %v, want not_planned", got)
	}
	open := svc.IssuePayload("reopened", model.Repository{}, model.Issue{State: model.IssueStateOpen})
	if _, ok := open["issue"].(map[string]any)["close_reason"]; ok {
		t.Error("open payload carries close_reason")
	}
}
