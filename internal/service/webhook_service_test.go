package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

func TestComputeHMAC_DifferentPayloads(t *testing.T) {
	secret := "testsecret"
	sig1 := computeHMAC([]byte("payload-one"), secret)
	sig2 := computeHMAC([]byte("payload-two"), secret)
	if sig1 == sig2 {
		t.Error("different payloads must produce different HMAC signatures")
	}
}

func TestComputeHMAC_DifferentSecrets(t *testing.T) {
	payload := []byte("same payload")
	sig1 := computeHMAC(payload, "secret-a")
	sig2 := computeHMAC(payload, "secret-b")
	if sig1 == sig2 {
		t.Error("different secrets must produce different HMAC signatures")
	}
}

// Some webhooks are unsigned.
func TestComputeHMAC_EmptySecret_Succeeds(t *testing.T) {
	got := computeHMAC([]byte("payload"), "")
	if got == "" {
		t.Error("computeHMAC with empty secret must return a non-empty hex digest")
	}
}

// The format X-Hub-Signature-256 expects.
func TestComputeHMAC_IsHex(t *testing.T) {
	got := computeHMAC([]byte("test"), "secret")
	for _, c := range got {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Errorf("computeHMAC returned non-hex character %q in %q", c, got)
		}
	}
	if len(got) != 64 {
		t.Errorf("want 64 hex chars, got %d", len(got))
	}
}

func TestPushPayload_ContainsRequiredFields(t *testing.T) {
	svc := &WebhookService{}
	repo := model.Repository{
		Name:      "myrepo",
		OwnerName: "alice",
	}
	payload := svc.PushPayload(repo, "alice", PushRef{Ref: "refs/heads/main", After: "abc123def456"})

	if payload["ref"] == nil {
		t.Error("PushPayload must include 'ref' field")
	}
	if payload["pusher"] == nil {
		t.Error("PushPayload must include 'pusher' field")
	}
	if payload["repository"] == nil {
		t.Error("PushPayload must include 'repository' field")
	}
	if payload["after"] == nil {
		t.Error("PushPayload must include 'after' field (head commit SHA)")
	}
}

func TestPushPayload_RefContainsBranch(t *testing.T) {
	svc := &WebhookService{}
	repo := model.Repository{Name: "testrepo", OwnerName: "bob"}
	payload := svc.PushPayload(repo, "bob", PushRef{Ref: "refs/heads/feature/my-branch", After: "deadbeef"})

	ref, ok := payload["ref"].(string)
	if !ok {
		t.Fatalf("'ref' must be a string, got %T", payload["ref"])
	}
	if !strings.Contains(ref, "feature/my-branch") {
		t.Errorf("'ref' must contain branch name, got %q", ref)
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
