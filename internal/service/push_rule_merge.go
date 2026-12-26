package service

import (
	"context"
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Wording is whose words a commit message is in: the message pattern is for a person's.
type Wording int

const (
	ByPerson Wording = iota
	ByServer
)

// RefCheck judges what moving ref brings in, for a change made on the web or through the API.
func (s *PushRuleService) RefCheck(ctx context.Context, repo *model.Repository, userID int64, ref plumbing.ReferenceName, wording Wording) RefCheck {
	return func(gitRepo *gogit.Repository, _, tip plumbing.Hash) error {
		c := s.Begin(ctx, repo, gitRepo, userID)
		if wording == ByServer {
			c.WithoutMessages()
		}
		return c.Check(ctx, ref, tip)
	}
}

// PathRefusal is why userID may not change path, nil when they may. It records no bypass.
func (s *PushRuleService) PathRefusal(ctx context.Context, repo *model.Repository, userID int64, path string) (refusal, err error) {
	rules, err := s.load(ctx, repo.ID, userID)
	if err != nil {
		return nil, err
	}
	return s.unlessBypassable(ctx, repo, userID, rules, rules.pathRefusal(path)), nil
}

// CheckPath is PathRefusal for a change about to be made.
func (s *PushRuleService) CheckPath(ctx context.Context, repo *model.Repository, userID int64, ref plumbing.ReferenceName, path string) error {
	rules, err := s.load(ctx, repo.ID, userID)
	if err != nil {
		return err
	}
	return s.unlessBypassed(ctx, repo.ID, userID, rules, rules.pathRefusal(path), map[string]any{"ref": ref.String()})
}

// CheckSize judges one file that is no commit's yet.
func (s *PushRuleService) CheckSize(ctx context.Context, repo *model.Repository, userID int64, ref plumbing.ReferenceName, path string, size int64) error {
	rules, err := s.load(ctx, repo.ID, userID)
	if err != nil || rules.MaxFileBytes == 0 || size <= rules.MaxFileBytes {
		return err
	}
	refusal := fmt.Errorf("%w: %s is %s", ErrFileTooLarge, refusalText(path), rules.overLimit(size, 1))
	return s.unlessBypassed(ctx, repo.ID, userID, rules, refusal, map[string]any{"ref": ref.String()})
}

// Merge is a pull request about to land. Head is its pinned commit, and a blank Message leaves a squash's title out.
type Merge struct {
	Pull     *model.PullRequest
	Head     plumbing.Hash
	Strategy string
	Message  string
	// Auto-merge lands whatever the head has become since someone turned it on, so it carries nobody's permission.
	Auto bool
}

func (m Merge) judgedAs(userID int64) int64 {
	if m.Auto {
		return 0
	}
	return userID
}

// CheckMerge judges a merge against userID, who does it. The commits of a pull request from this repository were judged
// when they were pushed. A fork's weren't, nor were those of a head that is no branch: a client may name a commit a push
// was refused for, or refs/pull/*.
func (s *PushRuleService) CheckMerge(ctx context.Context, repo *model.Repository, userID int64, m Merge) error {
	userID = m.judgedAs(userID)
	rules, err := s.load(ctx, repo.ID, userID)
	if err != nil {
		return err
	}
	refusal := s.mergeRefusal(ctx, repo, userID, rules, m)
	return s.unlessBypassed(ctx, repo.ID, userID, rules, refusal, map[string]any{"action": "merge", "branch": m.Pull.BaseBranch, "pull": m.Pull.Number})
}

// MergeRefusal is why userID can merge by none of strategies, nil when one passes. It records no bypass.
func (s *PushRuleService) MergeRefusal(ctx context.Context, repo *model.Repository, userID int64, m Merge, strategies []string) (refusal, err error) {
	userID = m.judgedAs(userID)
	rules, err := s.load(ctx, repo.ID, userID)
	if err != nil {
		return nil, err
	}
	// Every strategy but a squash brings in the same commits.
	judged := map[bool]bool{}
	for _, strategy := range strategies {
		squash := strategy == "squash"
		if judged[squash] {
			continue
		}
		judged[squash] = true
		m.Strategy = strategy
		found := s.unlessBypassable(ctx, repo, userID, rules, s.mergeRefusal(ctx, repo, userID, rules, m))
		if found == nil {
			return nil, nil
		}
		if !IsRuleRefusal(found) {
			return nil, found
		}
		if refusal == nil {
			refusal = found
		}
	}
	return refusal, nil
}

func (s *PushRuleService) unlessBypassable(ctx context.Context, repo *model.Repository, userID int64, rules *compiledPushRules, refusal error) error {
	if refusal != nil && IsRuleRefusal(refusal) && rules.AllowAdminBypass && userID != 0 && s.rules.access.WouldManage(ctx, repo, userID) {
		return nil
	}
	return refusal
}

func (s *PushRuleService) mergeRefusal(ctx context.Context, repo *model.Repository, userID int64, rules *compiledPushRules, m Merge) error {
	squash := m.Strategy == "squash"
	if rules.MaxFileBytes > 0 || len(rules.paths) > 0 || rules.message != nil && !squash {
		gitRepo, err := s.rules.code.openRepo(ctx, repo.OwnerName, repo.Name)
		if err != nil {
			return err
		}
		c := s.Begin(ctx, repo, gitRepo, userID)
		if !squash {
			err = c.judge(ctx, rules, m.Head)
		} else if m.Pull.CrossRepo || c.bringsNew(m.Head) {
			err = c.judgeSquash(ctx, rules, m.Pull.BaseBranch, m.Head)
		}
		if err != nil {
			return err
		}
	}
	// The default message lists the squashed commits' subjects, and one of those must not satisfy the pattern.
	if !squash || m.Message == "" || rules.message == nil || rules.message.MatchString(FirstLine(m.Message)) {
		return nil
	}
	return fmt.Errorf("%w: the squash commit's %q doesn't match this repository's pattern %s", ErrCommitMessage, subjectOf(m.Message), rules.CommitMessagePattern)
}

func (c *PushRuleCheck) bringsNew(head plumbing.Hash) bool {
	c.tips = []plumbing.Hash{head}
	return c.walk() != nil || len(c.unread) > 0 || len(c.commits) > 0
}

// judgeSquash judges only the net change: what the squashed commits added and took back never reaches the branch.
func (c *PushRuleCheck) judgeSquash(ctx context.Context, rules *compiledPushRules, base string, head plumbing.Hash) error {
	headCommit, err := c.git.CommitObject(head)
	if err != nil {
		return err
	}
	baseCommit, _, err := resolveRef(c.git, base)
	if err != nil {
		return err
	}
	net := *headCommit
	net.ParentHashes = nil
	mb, err := findMergeBase(c.git, baseCommit, headCommit)
	if err == nil {
		net.ParentHashes = []plumbing.Hash{mb.Hash}
	} else if !errors.Is(err, ErrNoCommonAncestor) {
		return err
	}
	return c.WithoutMessages().judgeCommit(ctx, rules, &net)
}

func (c *compiledPushRules) pathRefusal(path string) error {
	pattern := c.protecting(path)
	if pattern == "" {
		return nil
	}
	return fmt.Errorf("%w: %s matches %q", ErrProtectedPath, refusalText(path), pattern)
}
