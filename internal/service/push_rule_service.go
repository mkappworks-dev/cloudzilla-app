package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/glob"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrFileTooLarge     = errors.New("file too large")
	ErrProtectedPath    = errors.New("protected path")
	ErrCommitMessage    = errors.New("commit message")
	ErrMalformedTree    = errors.New("malformed commit")
	ErrTooMuchToCheck   = errors.New("too much to check")
	ErrInvalidPushRules = errors.New("invalid push rules")
)

// PushRuleProblem is one field of the push rules that can't be saved.
type PushRuleProblem struct{ Field, Message string }

func (p *PushRuleProblem) Error() string { return p.Message }

func (p *PushRuleProblem) Is(target error) bool { return target == ErrInvalidPushRules }

type PushRuleService struct {
	store *store.PushRuleStore
	rules *ruleDeps
}

// branches must have its rules wired: push rules share their people lookup, admin check and audit log.
func NewPushRuleService(st *store.PushRuleStore, branches *BranchProtectionService) *PushRuleService {
	return &PushRuleService{store: st, rules: branches.rules}
}

func (s *PushRuleService) Get(ctx context.Context, repoID int64) (*model.PushRules, error) {
	return s.store.Get(ctx, repoID)
}

func (s *PushRuleService) Save(ctx context.Context, r *model.PushRules) error {
	if _, err := compilePushRules(r); err != nil {
		return err
	}
	return s.store.Save(ctx, r)
}

type protectedGlob struct {
	pattern string
	re      *regexp.Regexp
}

type compiledPushRules struct {
	*model.PushRules
	paths   []protectedGlob
	message *regexp.Regexp
}

// The error matches ErrInvalidPushRules.
func compilePushRules(r *model.PushRules) (*compiledPushRules, error) {
	c := &compiledPushRules{PushRules: r}
	if r.MaxFileBytes < 0 || r.MaxFileBytes > model.MaxPushRuleFileBytes {
		return nil, &PushRuleProblem{"max_file_bytes", "The largest file size must be between 1 byte and 2 GB."}
	}
	if len(r.ProtectedPaths) > model.MaxProtectedPaths {
		return nil, &PushRuleProblem{"protected_paths", fmt.Sprintf("There can be at most %d protected paths.", model.MaxProtectedPaths)}
	}
	for _, p := range r.ProtectedPaths {
		if problem := glob.PathProblem(p); problem != "" {
			return nil, &PushRuleProblem{"protected_paths", p + " " + problem + "."}
		}
		re, err := glob.Compile(p, true)
		if err != nil {
			return nil, err
		}
		c.paths = append(c.paths, protectedGlob{p, re})
	}
	if len(r.CommitMessagePattern) > model.MaxCommitMessagePattern {
		return nil, &PushRuleProblem{"commit_message_pattern", fmt.Sprintf("The commit message pattern can be at most %d characters.", model.MaxCommitMessagePattern)}
	}
	if r.CommitMessagePattern != "" {
		// (?m) lets ^ and $ match around the subject line, so a pattern for it accepts a message with a body.
		re, err := regexp.Compile("(?m)" + r.CommitMessagePattern)
		if err != nil {
			return nil, &PushRuleProblem{"commit_message_pattern", "The commit message pattern isn't a valid Go regular expression."}
		}
		c.message = re
	}
	return c, nil
}

// load leaves the paths out for someone who may change them. userID is 0 for a deploy key, which no list can name.
func (s *PushRuleService) load(ctx context.Context, repoID, userID int64) (*compiledPushRules, error) {
	r, err := s.store.Get(ctx, repoID)
	if err != nil {
		return nil, err
	}
	c, err := compilePushRules(r)
	if err != nil {
		return nil, err
	}
	if len(c.paths) > 0 && userID != 0 {
		listed, err := s.store.IsAllowed(ctx, repoID, userID)
		if err != nil {
			return nil, err
		}
		if listed {
			c.paths = nil
		}
	}
	return c, nil
}

// standingFor is the pattern that protects something inside path, as far as its part before any wildcard tells.
func (c *compiledPushRules) standingFor(path string) string {
	for _, g := range c.paths {
		literal := g.pattern
		if i := strings.IndexAny(literal, `*?[{\`); i >= 0 {
			literal = literal[:i]
		}
		if strings.HasPrefix(literal, path+"/") {
			return g.pattern
		}
	}
	return ""
}

func (c *compiledPushRules) protecting(path string) string {
	for _, g := range c.paths {
		if g.re.MatchString(path) {
			return g.pattern
		}
	}
	return ""
}
