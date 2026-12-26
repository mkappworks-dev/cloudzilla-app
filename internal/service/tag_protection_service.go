package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrTagProtected      = errors.New("tag protected by rule")
	ErrRuleCheckFailed   = errors.New("internal error checking repository rules")
	ErrTagPatternTaken   = store.ErrTagPatternTaken
	ErrInvalidTagPattern = errors.New("invalid tag pattern")
)

type TagProtectionService struct {
	tags  *store.TagProtectionStore
	rules *ruleDeps
}

// branches must have its rules wired: tag rules share their people lookup, admin check and audit log.
func NewTagProtectionService(tags *store.TagProtectionStore, branches *BranchProtectionService) *TagProtectionService {
	return &TagProtectionService{tags: tags, rules: branches.rules}
}

func (s *TagProtectionService) List(ctx context.Context, repoID int64) ([]*model.TagProtection, error) {
	return s.tags.ListByRepo(ctx, repoID)
}

func (s *TagProtectionService) Get(ctx context.Context, id, repoID int64) (*model.TagProtection, error) {
	return s.tags.Get(ctx, id, repoID)
}

func checkTagPattern(pattern string) error {
	if _, err := filepath.Match(pattern, ""); err != nil {
		return fmt.Errorf("%w: %q is not a valid glob", ErrInvalidTagPattern, pattern)
	}
	return nil
}

func (s *TagProtectionService) Create(ctx context.Context, tp *model.TagProtection) error {
	if err := checkTagPattern(tp.Pattern); err != nil {
		return err
	}
	return s.tags.Create(ctx, tp)
}

func (s *TagProtectionService) Update(ctx context.Context, tp *model.TagProtection) error {
	if err := checkTagPattern(tp.Pattern); err != nil {
		return err
	}
	return s.tags.Update(ctx, tp)
}

func (s *TagProtectionService) Delete(ctx context.Context, id, repoID int64) error {
	return s.tags.Delete(ctx, id, repoID)
}

type tagRuleLookup func() ([]*model.TagProtection, error)

// pushRules loads the rules at most once, so a push of many tags asks for them once.
func (s *TagProtectionService) pushRules(ctx context.Context, repoID int64) tagRuleLookup {
	return sync.OnceValues(func() ([]*model.TagProtection, error) { return s.tags.ListByRepo(ctx, repoID) })
}

// checkPushCommand's error text is what go-git reports to the pusher, so a failed lookup is logged and returned as
// ErrRuleCheckFailed.
func (s *TagProtectionService) checkPushCommand(ctx context.Context, rules tagRuleLookup, userID int64, cmd *packp.Command) error {
	tag, ok := strings.CutPrefix(cmd.Name.String(), "refs/tags/")
	if !ok {
		return nil
	}
	list, err := rules()
	if err == nil {
		rule := store.MatchTagProtection(list, tag)
		switch cmd.Action() {
		case packp.Create:
			err = s.checkCreate(ctx, rule, userID, tag)
		case packp.Delete:
			err = s.checkMove(ctx, rule, userID, tag, "delete")
		default:
			err = s.checkMove(ctx, rule, userID, tag, "move")
		}
	}
	if err != nil && !IsRuleRefusal(err) {
		slog.Error("tag rule check failed", "ref", cmd.Name.String(), "user_id", userID, "error", err)
		return ErrRuleCheckFailed
	}
	return err
}

func (s *TagProtectionService) CheckCreate(ctx context.Context, repoID, userID int64, tag string) error {
	rules, err := s.tags.ListByRepo(ctx, repoID)
	if err != nil {
		return err
	}
	return s.checkCreate(ctx, store.MatchTagProtection(rules, tag), userID, tag)
}

func (s *TagProtectionService) CheckDelete(ctx context.Context, repoID, userID int64, tag string) error {
	rules, err := s.tags.ListByRepo(ctx, repoID)
	if err != nil {
		return err
	}
	return s.checkMove(ctx, store.MatchTagProtection(rules, tag), userID, tag, "delete")
}

func (s *TagProtectionService) checkCreate(ctx context.Context, rule *model.TagProtection, userID int64, tag string) error {
	if rule == nil || !rule.RestrictCreation || rule.AllowWorkflows && jobgrant.For(ctx, userID) != nil {
		return nil
	}
	return s.refuseUnlisted(ctx, rule, userID, model.AllowanceTagCreate, tag, "create", "you may not create it")
}

func (s *TagProtectionService) checkMove(ctx context.Context, rule *model.TagProtection, userID int64, tag, action string) error {
	if rule == nil {
		return nil
	}
	why := "it can't be moved or deleted"
	if len(rule.MoveAllowances) > 0 {
		why = "you may not move or delete it"
	}
	return s.refuseUnlisted(ctx, rule, userID, model.AllowanceTagMove, tag, action, why)
}

// Undeletable are the tags among names that userID's delete would be refused for. It records no bypass.
func (s *TagProtectionService) Undeletable(ctx context.Context, repo *model.Repository, userID int64, names []string) (map[string]bool, error) {
	rules, err := s.tags.ListByRepo(ctx, repo.ID)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	refuses := map[int64]bool{}
	out := map[string]bool{}
	for _, name := range names {
		rule := store.MatchTagProtection(rules, name)
		if rule == nil {
			continue
		}
		refused, known := refuses[rule.ID]
		if !known {
			listed, err := s.tags.IsAllowed(ctx, rule.ID, model.AllowanceTagMove, userID)
			if err != nil {
				return nil, err
			}
			refused = !listed && (!rule.AllowAdminBypass || !s.rules.access.WouldManage(ctx, repo, userID))
			refuses[rule.ID] = refused
		}
		out[name] = refused
	}
	return out, nil
}

// userID is 0 for a deploy key, which no list can name.
func (s *TagProtectionService) refuseUnlisted(ctx context.Context, rule *model.TagProtection, userID int64, kind model.AllowanceKind, tag, action, why string) error {
	if userID != 0 {
		listed, err := s.tags.IsAllowed(ctx, rule.ID, kind, userID)
		if err != nil || listed {
			return err
		}
	}
	refusal := fmt.Errorf("%w %q: %s", ErrTagProtected, rule.Pattern, why)
	if !rule.AllowAdminBypass {
		return refusal
	}
	return s.rules.bypass(ctx, rule.RepoID, userID, model.AuditActionTagProtectionBypass, refusal,
		map[string]any{"action": action, "tag": tag, "rule": rule.Pattern})
}
