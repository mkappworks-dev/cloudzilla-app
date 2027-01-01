package service

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
)

// Owner and Repo are empty for a bare "#N", which means the text's own repo.
type ClosingRef struct {
	Owner  string
	Repo   string
	Number int
}

// \b is ASCII-only in RE2, which matches how git messages are written; the
// trailing \b rejects "#12abc" by backtracking into the digits and failing.
var closingRefRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+(?:([A-Za-z0-9][A-Za-z0-9_-]*)/([A-Za-z0-9][A-Za-z0-9._-]*))?#(\d+)\b`)

// A quoted subject can hold quotes itself, so it ends at the one that ends the line, where a squash adds "(#N)". A line
// that goes on after the subject has it up to the next quote. A squash message lists subjects with "* ".
var revertedSubjectRe = regexp.MustCompile(`(?im)^[ \t]*(?:[*-][ \t]+)?Revert[ \t]+(?:".*"(?:[ \t]*\(#\d+\))?[ \t\r]*$|"[^"\n]*")`)

// ParseClosingRefs skips the subject that a revert quotes: undoing "Fix #5" doesn't fix 5.
func ParseClosingRefs(text string) []ClosingRef {
	text = revertedSubjectRe.ReplaceAllString(text, "")
	var out []ClosingRef
	seen := map[string]bool{}
	for _, m := range closingRefRe.FindAllStringSubmatch(text, -1) {
		owner, repo := m[1], m[2]
		if owner != "" && (!ownerNameRe.MatchString(owner) || !validNameRe.MatchString(repo)) {
			continue
		}
		n, err := strconv.ParseInt(m[3], 10, 32)
		if err != nil || n <= 0 {
			continue
		}
		key := strings.ToLower(owner+"/"+repo) + "#" + strconv.FormatInt(n, 10)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ClosingRef{Owner: owner, Repo: repo, Number: int(n)})
	}
	return out
}

// Call it before the merge: a fast-forward leaves nothing between the two afterwards.
func (s *CodeService) ClosingRefsInMerge(ctx context.Context, v RefView, base string, headHash plumbing.Hash) ([]ClosingRef, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	commits, err := commitRange(repo, baseCommit.Hash, headHash)
	if err != nil {
		return nil, err
	}
	var out []ClosingRef
	seen := map[ClosingRef]bool{}
	for i := len(commits) - 1; i >= 0; i-- {
		for _, ref := range ParseClosingRefs(commits[i].Message) {
			key := ClosingRef{Owner: strings.ToLower(ref.Owner), Repo: strings.ToLower(ref.Repo), Number: ref.Number}
			if !seen[key] {
				seen[key] = true
				out = append(out, ref)
			}
		}
	}
	return out, nil
}
