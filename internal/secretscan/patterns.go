package secretscan

import (
	"math"
	"path"
	"regexp"
	"strings"
)

type Confidence int

const (
	Low Confidence = iota + 1
	High
)

func (c Confidence) String() string {
	if c == High {
		return "high"
	}
	return "low"
}

// Group is the capture group holding the secret (0 for the whole match).
type Pattern struct {
	Type       string
	Confidence Confidence
	Re         *regexp.Regexp
	Group      int
	accept     func(m match) bool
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

// Ordered high confidence first: Scan drops a lower-confidence finding that repeats a value already found on the same
// line.
var Patterns = []Pattern{
	{
		Type:       "aws_access_key_id",
		Confidence: High,
		Re:         regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z2-7]{16}\b`),
		accept:     notAWSDocsKey,
	},
	{
		Type:       "private_key",
		Confidence: High,
		Re:         regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----`),
		spanEnd:    regexp.MustCompile(`-----END (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----`),
		accept:     hasKeyMaterial,
	},
	{
		Type:       "cloudzilla_token",
		Confidence: High,
		Re:         regexp.MustCompile(`\bczp_[0-9a-f]{64}\b`),
	},
	{
		Type:       "jwt_secret",
		Confidence: High,
		Re:         regexp.MustCompile(`(?i)\bjwt[_-]?secret\b["']?\s*[:=]\s*["']?([^\s"'$\{][^\s"']{15,})`),
		Group:      1,
		accept:     isSecretLiteral,
	},
	{
		Type:       "generic_api_key",
		Confidence: Low,
		Re:         regexp.MustCompile(`(?i)(?:api[_-]?key|secret|token)["']?\s*[:=]\s*["']([A-Za-z0-9+/_=.-]{20,})["']`),
		Group:      1,
		accept:     looksRandom,
	},
}

// The other placeholder words are left out: in a random 16-character ID they would be chance, not a placeholder.
func notAWSDocsKey(m match) bool { return !strings.HasSuffix(m.value, "EXAMPLE") }

// The separators cover a key held in a string literal, a YAML block or an env value with escaped newlines, and the
// headers of an encrypted or PGP key. The shortest real key (Ed25519, PKCS#8) has a 64-character first line.
var keyMaterial = regexp.MustCompile("^-----BEGIN [A-Z ]+-----" +
	"(?:[\\s\"'`+,|>*#\\\\-]|\\\\[nr]|(?:Proc-Type|DEK-Info|Version|Comment|Hash|Charset|MessageID):[^\\n\\\\]*)*" +
	"[A-Za-z0-9+/]{40}")

func hasKeyMaterial(m match) bool { return keyMaterial.MatchString(m.value) }

// `cfg.Auth.JWTSecret,`, `secretKey,` or `loadSecret(ctx)`.
var codeReference = regexp.MustCompile(`^[A-Za-z_]\w*(?:(?:\??\.[A-Za-z_]\w*)+[,;)}]*$|[,;)}]+$|(?:\.[A-Za-z_]\w*)*\()`)

// In these an unquoted value is always a literal, so a dotted passphrase is a secret and not a field.
var literalFileExts = map[string]bool{
	".env": true, ".yml": true, ".yaml": true, ".toml": true, ".ini": true, ".cfg": true, ".conf": true,
	".properties": true, ".json": true, ".txt": true, "": true,
}

func isSecretLiteral(m match) bool {
	if isPlaceholder(m.value) {
		return false
	}
	return m.quoted || isLiteralFile(m.path) || !codeReference.MatchString(m.value)
}

func isLiteralFile(p string) bool {
	base := strings.ToLower(path.Base(p))
	return strings.HasPrefix(base, ".env") || literalFileExts[path.Ext(base)]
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
