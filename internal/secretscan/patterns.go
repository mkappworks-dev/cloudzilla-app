package secretscan

import (
	"math"
	"path"
	"regexp"
	"strings"
)

// Mode is ordered: a higher one is stricter.
type Mode int

const (
	Off Mode = iota
	Alert
	Block
)

func (m Mode) String() string {
	switch m {
	case Alert:
		return "alert"
	case Block:
		return "block"
	}
	return "off"
}

func ParseMode(s string) (Mode, bool) {
	for _, m := range []Mode{Off, Alert, Block} {
		if s == m.String() {
			return m, true
		}
	}
	return Off, false
}

const CloudzillaToken = "cloudzilla_token"

// Mode is the default; Group is the capture group holding the secret (0 for the whole match).
type Rule struct {
	Type   string
	Mode   Mode
	Re     *regexp.Regexp
	Group  int
	accept func(m match) bool
	// Extends the value from the match through the first match of spanEnd, so a multi-line secret is identified by its
	// material and not by its header.
	spanEnd *regexp.Regexp
}

type match struct {
	path   string
	value  string
	quoted bool
}

const minGenericEntropy = 3.5

var placeholderWords = []string{"your", "example", "placeholder", "changeme", "xxxx", "<", "todo"}

var builtin = []Rule{
	{
		Type:   "aws_access_key_id",
		Mode:   Block,
		Re:     regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z2-7]{16}\b`),
		accept: notAWSDocsKey,
	},
	{
		Type:    "private_key",
		Mode:    Block,
		Re:      regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----`),
		spanEnd: regexp.MustCompile(`-----END (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----`),
		accept:  hasKeyMaterial,
	},
	{
		Type: CloudzillaToken,
		Mode: Block,
		Re:   regexp.MustCompile(`\bcz[ps]_[0-9a-f]{64}\b`),
	},
	{
		Type: "github_token",
		Mode: Block,
		// An installation token (ghs_) has been ghs_<app id>_<JWT> since 2026, about 520 characters with dots.
		Re:     regexp.MustCompile(`\b(?:gh[opru]_[A-Za-z0-9]{36,}|ghs_[A-Za-z0-9._-]{36,}|github_pat_[A-Za-z0-9]{22}_[A-Za-z0-9]{59})`),
		accept: notFiller,
	},
	{
		Type:   "gitlab_token",
		Mode:   Block,
		Re:     regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}(?:\.[0-9a-z]+)*`),
		accept: notFiller,
	},
	{
		Type:   "slack_token",
		Mode:   Block,
		Re:     regexp.MustCompile(`\b(?:xoxb(?:-[0-9]{10,13}){2}-[A-Za-z0-9]{20,}|xoxp(?:-[0-9]{10,13}){3}-[A-Za-z0-9]{28,})`),
		accept: notFiller,
	},
	{
		Type:   "stripe_key",
		Mode:   Block,
		Re:     regexp.MustCompile(`\b[rs]k_live_[A-Za-z0-9]{24,}`),
		accept: notFiller,
	},
	{
		Type:   "google_api_key",
		Mode:   Block,
		Re:     regexp.MustCompile(`\b(AIza[A-Za-z0-9_-]{35})(?:[^A-Za-z0-9_-]|$)`),
		Group:  1,
		accept: notFiller,
	},
	{
		Type:   "jwt_secret",
		Mode:   Block,
		Re:     regexp.MustCompile(`(?i)\bjwt[_-]?secret\b["']?\s*[:=]\s*["']?([^\s"'$\{][^\s"']{15,})`),
		Group:  1,
		accept: isSecretLiteral,
	},
	{
		Type:   "generic_api_key",
		Mode:   Alert,
		Re:     regexp.MustCompile(`(?i)(?:api[_-]?key|secret|token)["']?\s*[:=]\s*["']([A-Za-z0-9+/_=.-]{20,})["']`),
		Group:  1,
		accept: looksRandom,
	},
}

func BuiltinTypes() []string {
	out := make([]string, len(builtin))
	for i, r := range builtin {
		out[i] = r.Type
	}
	return out
}

const (
	minIssuerEntropy = 3
	issuerTail       = 20
)

// `ghp_xxxxxxxx…` or `glpat-your-token-goes-here` in documentation.
func notFiller(m match) bool {
	return entropy(m.value[max(len(m.value)-issuerTail, 0):]) >= minIssuerEntropy && !isPlaceholderPhrase(m.value)
}

// The other placeholder words are left out: in a random 16-character ID they would be chance, not a placeholder.
func notAWSDocsKey(m match) bool { return !strings.HasSuffix(m.value, "EXAMPLE") }

// The separators cover a key held in a string literal, a comment, a YAML block or an env value with escaped newlines, and
// the headers of an encrypted or PGP key. Three runs of 14 also match a key re-wrapped to short lines.
var keyMaterial = regexp.MustCompile("^-----BEGIN [A-Z ]+-----" +
	"(?:(?:[\\s\"'`+,|>*#/\\\\-]|\\\\[nr]|(?:Proc-Type|DEK-Info|Version|Comment|Hash|Charset|MessageID):[^\\n\\\\]*)*" +
	"[A-Za-z0-9+/]{14,}){3}")

func hasKeyMaterial(m match) bool { return keyMaterial.MatchString(m.value) }

// `cfg.Auth.JWTSecret,`, `secretKey,` or `loadSecret(ctx)`.
var codeReference = regexp.MustCompile(`^[A-Za-z_]\w*(?:(?:\??\.[A-Za-z_]\w*)+[,;)}]*$|[,;)}]+$|(?:\.[A-Za-z_]\w*)*\()`)

// Only here can an unquoted value be code. Anywhere else (.env, YAML, shell, Dockerfile.prod) it is a literal, so a dotted
// passphrase is a secret.
var sourceFileExts = map[string]bool{
	".go": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".vue": true,
	".svelte": true, ".py": true, ".rb": true, ".php": true, ".java": true, ".kt": true, ".scala": true, ".groovy": true,
	".cs": true, ".rs": true, ".swift": true, ".dart": true, ".ex": true, ".exs": true, ".c": true, ".cc": true,
	".cpp": true, ".h": true, ".templ": true,
}

func isSecretLiteral(m match) bool {
	if isPlaceholderPhrase(m.value) {
		return false
	}
	return m.quoted || !sourceFileExts[strings.ToLower(path.Ext(m.path))] || !codeReference.MatchString(m.value)
}

var placeholderPhrase = regexp.MustCompile(`(?i)^(?:<.*>|(?:[a-z]+|[0-9]+)(?:[^a-z0-9]+(?:[a-z]+|[0-9]+))*[^a-z0-9]*)$`)

var placeholderWord = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:your|example|placeholder|changeme|todo|x{4,})(?:[^a-z0-9]|$)|^<`)

// Stricter than isPlaceholder because it lifts a block: every part must be a plain word or number, so a placeholder word
// inside a random value does not hide it.
func isPlaceholderPhrase(v string) bool {
	return placeholderPhrase.MatchString(v) && placeholderWord.MatchString(v)
}

func looksRandom(m match) bool {
	return !isPlaceholder(m.value) && entropy(m.value) >= minGenericEntropy
}

func isPlaceholder(v string) bool {
	lower := strings.ToLower(v)
	for _, w := range placeholderWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func entropy(s string) float64 {
	counts := map[rune]int{}
	n := 0
	for _, r := range s {
		counts[r]++
		n++
	}
	var h float64
	for _, c := range counts {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}
