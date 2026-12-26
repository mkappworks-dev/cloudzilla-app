package secretscan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
)

const (
	binarySniffBytes = 8 << 10
	maxFindings      = 50
	maskKeep         = 4
	// A value this short would be mostly revealed by first-and-last-four.
	minMaskable = 12
	// Covers any real key; a longer value would hash a whole file for one secret.
	maxSpanBytes = 16 << 10
)

// Value stays in memory: it is never printed, so a Finding is safe to hand to a logger.
type Finding struct {
	Type  string
	Line  int
	Value string
	Mode  Mode
	// The custom rule's name; empty for a built-in one.
	Name string
}

func (f Finding) Label() string {
	if f.Name != "" {
		return f.Name
	}
	return f.Type
}

func (f Finding) String() string { return f.Type + "@line " + strconv.Itoa(f.Line) }

func (f Finding) GoString() string { return "secretscan.Finding{" + f.String() + "}" }

func (f Finding) LogValue() slog.Value {
	return slog.GroupValue(slog.String("type", f.Type), slog.Int("line", f.Line))
}

func spanValue(rest []byte, endRe *regexp.Regexp) string {
	rest = rest[:min(len(rest), maxSpanBytes)]
	if loc := endRe.FindIndex(rest); loc != nil {
		rest = rest[:loc[1]]
	}
	return string(rest)
}

// At most eight characters of the value may show.
func Mask(value string) string {
	if rest, ok := strings.CutPrefix(value, "-----BEGIN "); ok {
		kind, _, _ := strings.Cut(rest, "PRIVATE KEY")
		kind = strings.TrimSpace(kind)
		if kind == "" {
			kind = "PRIVATE"
		}
		return truncateRunes(kind, 2*maskKeep)
	}
	r := []rune(value)
	if len(r) <= minMaskable {
		return "****"
	}
	return string(r[:maskKeep]) + string(r[len(r)-maskKeep:])
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func Hash(repoID int64, value string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", repoID, value)))
	return hex.EncodeToString(sum[:])
}
