package service

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238, appendix B, cut to six digits.
func TestTOTPCode_MatchesTheStandard(t *testing.T) {
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	for second, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got, err := totpCode(secret, second/30); err != nil || got != want {
			t.Errorf("at second %d: %q, %v; want %q", second, got, err, want)
		}
	}
}

func TestTOTPCode_InvalidSecret(t *testing.T) {
	_, err := totpCode("not-valid-base32!!!", 0)
	if err == nil {
		t.Error("expected error for invalid base32 secret")
	}
}

func TestTOTPService_Verify_AcceptsOnlyTheNeighbouringSteps(t *testing.T) {
	const secret, step = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", int64(37037036)
	svc := NewTOTPService(nil).WithClock(func() time.Time { return time.Unix(step*30, 0) })
	for delta := int64(-20); delta <= 20; delta++ {
		code, err := totpCode(secret, step+delta)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(0)
		if delta >= -1 && delta <= 1 {
			want = step + delta
		}
		if got := svc.Verify(secret, code); got != want {
			t.Errorf("the code of step %+d: %d, want %d", delta, got, want)
		}
	}
}

func TestTOTPService_Verify_InvalidSecret(t *testing.T) {
	svc := NewTOTPService(nil)
	if svc.Verify("!!!invalid!!!", "123456") != 0 {
		t.Error("Verify with invalid secret should match no step")
	}
}

func TestBuildOTPAuthURL_ContainsRequiredComponents(t *testing.T) {
	url := buildOTPAuthURL("alice", "Cloudzilla", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(url, "otpauth://totp/") {
		t.Errorf("URL must start with otpauth://totp/, got %q", url)
	}
	if !strings.Contains(url, "secret=JBSWY3DPEHPK3PXP") {
		t.Errorf("URL must contain secret param, got %q", url)
	}
	if !strings.Contains(url, "issuer=Cloudzilla") {
		t.Errorf("URL must contain issuer=Cloudzilla, got %q", url)
	}
	if !strings.Contains(url, "algorithm=SHA1") {
		t.Errorf("URL must contain algorithm=SHA1, got %q", url)
	}
	if !strings.Contains(url, "digits=6") {
		t.Errorf("URL must contain digits=6, got %q", url)
	}
	if !strings.Contains(url, "period=30") {
		t.Errorf("URL must contain period=30, got %q", url)
	}
}

func TestTOTPService_Generate_ReturnsNonEmptyValues(t *testing.T) {
	svc := NewTOTPService(nil)
	secret, otpURL, err := svc.Generate("bob", "Cloudzilla")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if secret == "" {
		t.Error("Generate must return a non-empty secret")
	}
	if !strings.HasPrefix(otpURL, "otpauth://totp/") {
		t.Errorf("Generate must return valid otpauth URL, got %q", otpURL)
	}
}

func TestTOTPService_Generate_UniqueSecrets(t *testing.T) {
	svc := NewTOTPService(nil)
	s1, _, _ := svc.Generate("alice", "Cloudzilla")
	s2, _, _ := svc.Generate("alice", "Cloudzilla")
	if s1 == s2 {
		t.Error("Generate must produce unique secrets on each call")
	}
}

func TestTOTPService_GenerateBackupCodes(t *testing.T) {
	svc := NewTOTPService(nil)
	raw, hashes, err := svc.GenerateBackupCodes()
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if len(raw) != 10 {
		t.Errorf("want 10 raw codes, got %d", len(raw))
	}
	if len(hashes) != 10 {
		t.Errorf("want 10 hashes, got %d", len(hashes))
	}
	for i, code := range raw {
		if len(code) != 8 {
			t.Errorf("raw[%d] %q: want 8 hex chars", i, code)
		}
	}
	seen := make(map[string]bool)
	for _, c := range raw {
		if seen[c] {
			t.Errorf("duplicate backup code: %q", c)
		}
		seen[c] = true
	}
}
