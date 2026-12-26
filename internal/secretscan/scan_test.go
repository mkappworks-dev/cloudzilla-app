package secretscan

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const maxBlob = 1 << 20

const awsKey = "AKIA" + "IOSFODNN7EXAMPQR"

var keyLine = "MIIE" + strings.Repeat("Ab3/", 15)

const rand36 = "Zx9Qm4Lk2Vb8Nc7Rt5Yp3Hd1Jw6Sf0AgTuEo"

var czpToken = "czp_" + strings.Repeat("ab12", 16)

func TestScan_Patterns(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantType string
		wantLine int
		wantMode Mode
	}{
		{"aws hit", "id = " + awsKey + "\n", "aws_access_key_id", 1, Block},
		{"aws asia hit", "x\nASIA" + "IOSFODNN7EXAMPQR", "aws_access_key_id", 2, Block},
		{"aws near miss, AKIA plus 15", "AKIA" + "IOSFODNN7EXAMPQ", "", 0, 0},
		{"aws false positive, lowercase", "akiaiosfodnn7exampqr", "", 0, 0},
		{"aws false positive, embedded in word", "X" + awsKey, "", 0, 0},
		{"aws docs key", "AKIA" + "IOSFODNN7EXAMPLE", "", 0, 0},

		{"rsa key hit", "a\nb\n-----BEGIN RSA PRIVATE KEY-----\n" + keyLine + "\n", "private_key", 3, Block},
		{"openssh key hit", "-----BEGIN OPENSSH PRIVATE KEY-----\n" + keyLine, "private_key", 1, Block},
		{"pgp key hit", "-----BEGIN PGP PRIVATE KEY BLOCK-----\nVersion: GnuPG v2\n\n" + keyLine, "private_key", 1, Block},
		{"plain key hit", "-----BEGIN PRIVATE KEY-----\n" + keyLine, "private_key", 1, Block},
		{"crlf key hit", "-----BEGIN PRIVATE KEY-----\r\n" + keyLine, "private_key", 1, Block},
		{"yaml block key hit", "key: |\n    -----BEGIN PRIVATE KEY-----\n    " + keyLine, "private_key", 2, Block},
		{"escaped newline key hit", `KEY="-----BEGIN PRIVATE KEY-----\n` + keyLine + `\n"`, "private_key", 1, Block},
		{"concatenated key hit", `k := "-----BEGIN PRIVATE KEY-----\n" +` + "\n\t\"" + keyLine, "private_key", 1, Block},
		{"encrypted key hit", "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0A1B\n\n" + keyLine, "private_key", 1, Block},
		{"escaped encrypted key hit", `-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0A1B\n\n` + keyLine, "private_key", 1, Block},
		{"commented key hit", "// -----BEGIN PRIVATE KEY-----\n// " + keyLine, "private_key", 1, Block},
		{"short-wrapped key hit", "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("Ab3dEf6hIj9lMn2pQr5t\n", 4), "private_key", 1, Block},
		{"key header before prose", "-----BEGIN PRIVATE KEY-----\nand then the rest of your key goes here", "", 0, 0},
		{"key header alone", "-----BEGIN PRIVATE KEY-----", "", 0, 0},
		{"key header in code", "return \"-----BEGIN PRIVATE KEY-----\"\n}\n// " + keyLine, "", 0, 0},
		{"key with a dummy body", "-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----\n", "", 0, 0},
		{"public key near miss", "-----BEGIN PUBLIC KEY-----", "", 0, 0},
		{"prose false positive", "a private key is secret", "", 0, 0},

		{"token hit", "Authorization: " + czpToken, "cloudzilla_token", 1, Block},
		{"token near miss, 63 hex", "czp_" + strings.Repeat("a", 63), "", 0, 0},
		{"token false positive, non-hex", "czp_" + strings.Repeat("z", 64), "", 0, 0},

		{"jwt hit", `JWT_SECRET = "s3cr3t-value-0123456789"`, "jwt_secret", 1, Block},
		{"jwt lowercase hit", "jwt_secret: 'abcdefghijklmnop'", "jwt_secret", 1, Block},
		{"jwt near miss, short", `JWT_SECRET="short"`, "", 0, 0},
		{"jwt false positive, env reference", `JWT_SECRET=${JWT_SECRET_FROM_VAULT_LONG}`, "", 0, 0},
		{"jwt unquoted hit", "JWT_SECRET=9f3kq8zlm2xvb7nrw4yp", "jwt_secret", 1, Block},
		{"jwt angle placeholder", "JWT_SECRET=<generate-a-32-byte-secret>", "", 0, 0},
		{"jwt random value holding a placeholder word", "JWT_SECRET=9XkQ2-your-7pLm4Zt8", "jwt_secret", 1, Block},
		{"jwt base64 holding a placeholder word", "JWT_SECRET=aB3xTodoK9mQ2vYourL7", "jwt_secret", 1, Block},
		{"jwt placeholder", `JWT_SECRET="your-256-bit-secret"`, "", 0, 0},

		{"github classic hit", "ghp_" + rand36, "github_token", 1, Block},
		{"github installation hit", "ghs_12345_eyJhbGciOiJSUzI1NiJ9." + rand36 + "." + rand36, "github_token", 1, Block},
		{"github fine-grained hit", "github_pat_" + rand36[:22] + "_" + rand36 + rand36[:23], "github_token", 1, Block},
		{"github near miss, 35", "ghp_" + rand36[:35], "", 0, 0},
		{"github placeholder", "ghp_" + strings.Repeat("x", 36), "", 0, 0},
		{"gitlab hit", "glpat-" + rand36[:20], "gitlab_token", 1, Block},
		{"gitlab hit with an underscore near its end", "glpat-" + rand36[:18] + "_a", "gitlab_token", 1, Block},
		{"gitlab near miss, 19", "glpat-" + rand36[:19], "", 0, 0},
		{"gitlab placeholder", "glpat-your-token-goes-here", "", 0, 0},
		{"slack bot hit", "xoxb-" + "123456789012-1234567890123-" + rand36[:24], "slack_token", 1, Block},
		{"slack user hit", "xoxp-" + "123456789012-123456789012-1234567890123-" + rand36[:32], "slack_token", 1, Block},
		{"slack near miss, no ids", "xoxb-" + rand36[:24], "", 0, 0},
		{"stripe secret hit", "sk_" + "live_" + rand36[:24], "stripe_key", 1, Block},
		{"stripe restricted hit", "rk_" + "live_" + rand36[:24], "stripe_key", 1, Block},
		{"stripe near miss, test key", "sk_" + "test_" + rand36[:24], "", 0, 0},
		{"google hit", "key=AIza" + rand36[:35] + "&x", "google_api_key", 1, Block},
		{"google near miss, too long", "AIza" + rand36, "", 0, 0},

		{"generic hit", `api_key = "9fT3kQ8zLm2XvB7nRw4YpC1dHs6J"`, "generic_api_key", 1, Alert},
		{"generic hit, token", `token: "Zx9Qm4Lk2Vb8Nc7Rt5Yp3Hd1Jw6Sf0A"`, "generic_api_key", 1, Alert},
		{"generic near miss, short", `api_key = "abc123"`, "", 0, 0},
		{"generic false positive, low entropy", `api_key = "aaaaaaaaaaaaaaaaaaaaaaaaaaaa"`, "", 0, 0},
		{"generic false positive, placeholder", `api_key = "your-api-key-goes-here-please"`, "", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Default().Scan("f.txt", []byte(tt.content), maxBlob)
			if tt.wantType == "" {
				if len(got) != 0 {
					t.Fatalf("want no findings, got %d (%s)", len(got), got[0])
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("want 1 finding, got %d", len(got))
			}
			f := got[0]
			if f.Type != tt.wantType || f.Line != tt.wantLine || f.Mode != tt.wantMode {
				t.Errorf("got type=%s line=%d mode=%v", f.Type, f.Line, f.Mode)
			}
		})
	}
}

func TestScan_JWTSecretInCode(t *testing.T) {
	tests := []struct {
		path, content string
		want          bool
	}{
		{"router.go", "JWTSecret:  cfg.Auth.JWTSecret,", false},
		{"a_test.go", "config.AuthConfig{JWTSecret: ssoTestJWTSecret, JWTExpiry: time.Hour}", false},
		{"app.js", "const jwtSecret = process.env.JWT_SECRET;", false},
		{"app.py", "jwt_secret = secrets.token_urlsafe(32)", false},
		{"router.go", `JWTSecret: "cfg.Auth.JWTSecret",`, true},
		{"deploy.sh", "JWT_SECRET=9f3kq8zlm2xvb7nrw4yp", true},
		{"config/.env.production", "JWT_SECRET=correct.horse.battery", true},
		{"config.yaml", "jwt_secret: correct.horse.battery", true},
		{"deploy.sh", "export JWT_SECRET=correct.horse.battery", true},
		{"Dockerfile.prod", "ENV JWT_SECRET=correct.horse.battery", true},
		{"Dockerfile", "ENV JWT_SECRET=correct.horse.battery", true},
	}
	for _, tt := range tests {
		if got := Default().Scan(tt.path, []byte(tt.content), maxBlob); (len(got) == 1) != tt.want {
			t.Errorf("%s: %s: %d findings, want a finding = %v", tt.path, tt.content, len(got), tt.want)
		}
	}
}

func TestScanUnfiltered_KeepsWhatScanRejects(t *testing.T) {
	const docsKey = "AKIA" + "IOSFODNN7EXAMPLE"
	got := Default().ScanUnfiltered("f", []byte(docsKey), maxBlob)
	if len(got) != 1 || got[0].Value != docsKey {
		t.Fatalf("got %+v, want the docs key", got)
	}
}

func TestScan_Values(t *testing.T) {
	got := Default().Scan("f", []byte(awsKey), maxBlob)
	if len(got) != 1 || got[0].Value != awsKey {
		t.Fatalf("aws value: %+v", got)
	}
	got = Default().Scan("f", []byte("x\n-----BEGIN RSA PRIVATE KEY-----\n"+keyLine), maxBlob)
	if len(got) != 1 || got[0].Value != "-----BEGIN RSA PRIVATE KEY-----\n"+keyLine {
		t.Fatalf("a key with no END marker should be valued over what is there: %+v", got)
	}
	got = Default().Scan("f", []byte(`JWT_SECRET = "s3cr3t-value-0123456789"`), maxBlob)
	if len(got) != 1 || got[0].Value != "s3cr3t-value-0123456789" {
		t.Fatalf("jwt value should be the literal: %+v", got)
	}
}

func pemKey(body string) string {
	return "-----BEGIN RSA PRIVATE KEY-----\n" + body + "\n-----END RSA PRIVATE KEY-----\n"
}

func TestScan_PrivateKeyValueCoversTheKeyMaterial(t *testing.T) {
	keyA, keyB := pemKey(keyLine+"aaaa"), pemKey(keyLine+"bbbb")
	hash := func(content string) string {
		got := Default().Scan("f", []byte(content), maxBlob)
		if len(got) != 1 {
			t.Fatalf("findings = %+v, want one", got)
		}
		return Hash(1, got[0].Value)
	}

	if hash(keyA) == hash(keyB) {
		t.Error("two different keys of one type hash alike")
	}
	if hash(keyA) != hash("# a copy\n"+keyA) {
		t.Error("the same key twice hashes differently")
	}
	got := Default().Scan("f", []byte("x\n"+keyA+"after\n"), maxBlob)
	if len(got) != 1 || got[0].Line != 2 || got[0].Value != strings.TrimSuffix(keyA, "\n") {
		t.Errorf("value should run from the header through the END marker: %+v", got)
	}
	if m := Mask(got[0].Value); m != "RSA" {
		t.Errorf("Mask = %q, want only the key kind", m)
	}
}

func TestScan_TruncatedPrivateKeyIsHashedOverWhatIsThere(t *testing.T) {
	a := Default().Scan("f", []byte("-----BEGIN RSA PRIVATE KEY-----\n"+keyLine+"aaaa\n"), maxBlob)
	b := Default().Scan("f", []byte("-----BEGIN RSA PRIVATE KEY-----\n"+keyLine+"bbbb\n"), maxBlob)
	if len(a) != 1 || len(b) != 1 || a[0].Value == b[0].Value {
		t.Fatalf("truncated keys: %+v %+v, want one finding each with different values", a, b)
	}
}

func TestScan_PrivateKeyValueIsCapped(t *testing.T) {
	huge := "-----BEGIN RSA PRIVATE KEY-----\n" + strings.Repeat("A", 100<<10)
	got := Default().Scan("f", []byte(huge), maxBlob)
	if len(got) != 1 || len(got[0].Value) > 16<<10 {
		t.Errorf("value length = %d, want a finding capped at 16 KiB", len(got[0].Value))
	}
}

func TestScan_Skips(t *testing.T) {

	t.Run("binary", func(t *testing.T) {
		c := append([]byte("\x00"), awsKey...)
		if got := Default().Scan("f.bin", c, maxBlob); len(got) != 0 {
			t.Fatalf("binary blob scanned: %d", len(got))
		}
	})
	t.Run("nul after 8 KiB is text", func(t *testing.T) {
		c := bytes.Repeat([]byte("a\n"), 4097)
		c = append(c, awsKey+"\n\x00"...)
		if got := Default().Scan("f", c, maxBlob); len(got) != 1 {
			t.Fatalf("want 1, got %d", len(got))
		}
	})
	t.Run("over size", func(t *testing.T) {
		c := []byte(awsKey + strings.Repeat(" ", 100))
		if got := Default().Scan("f", c, 50); len(got) != 0 {
			t.Fatalf("over-size blob scanned: %d", len(got))
		}
		if got := Default().Scan("f", c, len(c)); len(got) != 1 {
			t.Fatalf("blob at the limit must be scanned: %d", len(got))
		}
	})
	t.Run("cap at 50", func(t *testing.T) {
		var b strings.Builder
		for i := range 200 {
			fmt.Fprintf(&b, "AKIAIOSFODNN7EXAAA%c%c\n", 'A'+i/26, 'A'+i%26)
		}
		got := Default().Scan("f", []byte(b.String()), maxBlob)
		if len(got) != 50 {
			t.Fatalf("want 50, got %d", len(got))
		}
	})
}

func TestMask(t *testing.T) {
	tests := map[string]string{
		"AKIAIOSFODNN7EXAMPLE":                "AKIAMPLE",
		"-----BEGIN RSA PRIVATE KEY-----":     "RSA",
		"-----BEGIN PRIVATE KEY-----":         "PRIVATE",
		"-----BEGIN OPENSSH PRIVATE KEY-----": "OPENSSH",
		"short":                               "****",
		"":                                    "****",
	}
	for in, want := range tests {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{czpToken, strings.Repeat("é", 30), "-----BEGIN ENCRYPTED PRIVATE KEY-----"} {
		if n := len([]rune(Mask(in))); n > 8 {
			t.Errorf("Mask(%q) returned %d chars", in, n)
		}
	}
}

func TestHash(t *testing.T) {
	a := Hash(1, "v")
	if a != Hash(1, "v") {
		t.Error("hash not stable")
	}
	if a == Hash(2, "v") {
		t.Error("hash equal across repos")
	}
	if a == Hash(1, "w") {
		t.Error("hash equal across values")
	}
	const want = "0c5de15765b4dd2dfcf354493709ffcadc55c8aa28ed7f738bf1d1e6fd921b39"
	if a != want {
		t.Errorf("Hash(1, v) = %s, want sha256 of \"1:v\"", a)
	}
}

func TestFinding_NeverLogsValue(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	found := Default().Scan("f", []byte("k = "+awsKey), maxBlob)
	if len(found) != 1 {
		t.Fatalf("want 1 finding, got %d", len(found))
	}
	f := found[0]
	log.Info("found", "finding", f)
	log.Info("found", "finding", &f)
	fmt.Fprintf(&buf, "%v %+v %s %#v", f, f, f, f)
	out := buf.String()
	if !strings.Contains(out, "aws_access_key_id") {
		t.Fatalf("expected type in output: %q", out)
	}
	if strings.Contains(out, awsKey) || strings.Contains(out, "IOSFODNN") {
		t.Fatalf("value leaked: %q", out)
	}
}
