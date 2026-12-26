package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type SecretRuleInput struct {
	Name, Description, Expression string
	Mode                          secretscan.Mode
	// For the instance only.
	Required bool
}

func (in SecretRuleInput) choice() SecretModeChoice {
	if in.Mode == secretscan.DefaultMode(secretscan.CustomType(0)) && !in.Required {
		return SecretModeChoice{}
	}
	return SecretModeChoice{Mode: &in.Mode, Required: in.Required}
}

func (in SecretRuleInput) modeName() string {
	return SecretModeChoice{Mode: &in.Mode, Required: in.Required}.String()
}

func (in *SecretRuleInput) check() error {
	in.Name, in.Description, in.Expression = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description), strings.TrimSpace(in.Expression)
	switch {
	case !secretRuleName.MatchString(in.Name):
		return ErrSecretRuleName
	case utf8.RuneCountInString(in.Description) > maxSecretRuleDesc:
		return ErrSecretRuleDesc
	case !printable(in.Description):
		return ErrSecretRuleDescText
	case in.Mode == secretscan.Off:
		return ErrSecretModeRequired
	}
	return checkExpression(in.Expression)
}

func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

func checkExpression(expr string) error {
	if expr == "" {
		return secretExpressionError("Enter a pattern.")
	}
	if !printable(expr) {
		return secretExpressionError(`Write control characters as escapes, such as \t.`)
	}
	if _, err := secretscan.CompileCustom(expr); err != nil {
		msg := err.Error()
		return secretExpressionError(strings.ToUpper(msg[:1]) + msg[1:] + ".")
	}
	return nil
}

func secretExpressionError(reason string) error {
	return &SecretRuleInputError{Reason: reason, Expression: true}
}

func maxSecretRules(repoID int64) int {
	if repoID == InstanceSecretRules {
		return MaxGlobalSecretRules
	}
	return MaxRepoSecretRules
}

func (s *SecretRuleService) CreateRule(ctx context.Context, repoID, actorID int64, in SecretRuleInput) ([]SecretSettingChange, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	err := s.change(ctx, repoID, func(tx *store.SecretRuleTx, before *SecretRuleSettings) (store.SecretRecheckScope, error) {
		if len(before.OwnRules(repoID)) >= maxSecretRules(repoID) {
			return store.SecretRecheckNone, &SecretRuleInputError{Reason: fmt.Sprintf("There are %d custom rules already. Delete one first.", maxSecretRules(repoID))}
		}
		rule := model.SecretScanRule{RepoID: repoID, Name: in.Name, Description: in.Description, Expression: in.Expression}
		var err error
		if rule.TriedDigest, err = triedDigest(ctx, tx, repoID, rule); err != nil {
			return store.SecretRecheckNone, err
		}
		if rule.ID, err = tx.CreateRule(ctx, rule, actorID); err != nil {
			return store.SecretRecheckNone, err
		}
		return store.SecretRecheckHistory, saveRuleMode(ctx, tx, repoID, rule, in)
	})
	if err != nil {
		return nil, ruleNameError(err)
	}
	return []SecretSettingChange{{Name: "name", New: in.Name}, {Name: "expression", New: in.Expression}, {Name: "mode", New: in.modeName()}}, nil
}

func (s *SecretRuleService) UpdateRule(ctx context.Context, repoID, id int64, in SecretRuleInput) ([]SecretSettingChange, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	var changes []SecretSettingChange
	err := s.change(ctx, repoID, func(tx *store.SecretRuleTx, before *SecretRuleSettings) (store.SecretRecheckScope, error) {
		scope := store.SecretRecheckNone
		was, err := ownRule(before, repoID, id)
		if err != nil {
			return scope, err
		}
		rule := *was.Custom
		rule.Name, rule.Description, rule.Expression = in.Name, in.Description, in.Expression
		if rule.TriedDigest, err = triedDigest(ctx, tx, repoID, rule); err != nil {
			return scope, err
		}
		if err := tx.UpdateRule(ctx, rule); err != nil {
			return scope, err
		}
		wasMode := SecretRuleInput{Mode: was.Mode, Required: repoID == InstanceSecretRules && was.Required()}.modeName()
		for _, c := range []SecretSettingChange{
			{"name", was.Custom.Name, in.Name},
			{"description", was.Custom.Description, in.Description},
			{"expression", was.Custom.Expression, in.Expression},
			{"mode", wasMode, in.modeName()},
		} {
			if c.Old != c.New {
				changes = append(changes, c)
			}
		}
		if wasMode != in.modeName() {
			scope = store.SecretRecheckAlerts
		}
		if was.Mode == secretscan.Off || in.Required != (repoID == InstanceSecretRules && was.Required()) {
			scope = store.SecretRecheckHistory
		}
		if rule.Expression != was.Custom.Expression {
			scope = store.SecretRecheckHistory
			if err := tx.UnblockEverywhere(ctx, was.Key); err != nil {
				return scope, err
			}
		}
		return scope, saveRuleMode(ctx, tx, repoID, rule, in)
	})
	if err != nil {
		return nil, ruleNameError(err)
	}
	return changes, nil
}

func (s *SecretRuleService) DeleteRule(ctx context.Context, repoID, id int64) (name string, err error) {
	err = s.change(ctx, repoID, func(tx *store.SecretRuleTx, before *SecretRuleSettings) (store.SecretRecheckScope, error) {
		was, err := ownRule(before, repoID, id)
		if err != nil {
			return store.SecretRecheckNone, err
		}
		name = was.Custom.Name
		return store.SecretRecheckAlerts, tx.DeleteRule(ctx, repoID, id)
	})
	return name, err
}

// CustomTypes names the custom rules that have an alert in the repository, deleted ones included.
func (s *SecretRuleService) CustomTypes(ctx context.Context, repoID int64) ([]model.SecretScanRule, error) {
	return s.rules.WithAlerts(ctx, repoID)
}

func ownRule(c *SecretRuleSettings, repoID, id int64) (SecretRule, error) {
	r, ok := c.Rule(secretscan.CustomType(id))
	if !ok || r.Custom.RepoID != repoID {
		return SecretRule{}, ErrSecretRuleNotFound
	}
	return r, nil
}

func ruleNameError(err error) error {
	if errors.Is(err, store.ErrSecretRuleName) {
		return ErrSecretRuleNameTaken
	}
	return err
}

// The digest recorded for the rule's expression, empty when nobody has tried it.
func triedDigest(ctx context.Context, tx *store.SecretRuleTx, repoID int64, r model.SecretScanRule) (string, error) {
	digest := expressionDigest(r.Expression)
	if r.TriedDigest == digest {
		return digest, nil
	}
	tried, err := tx.Tried(ctx, repoID, digest)
	if err != nil || !tried {
		return "", err
	}
	return digest, nil
}

func saveRuleMode(ctx context.Context, tx *store.SecretRuleTx, repoID int64, rule model.SecretScanRule, in SecretRuleInput) error {
	r := SecretRule{Key: secretscan.CustomType(rule.ID), Custom: &rule}
	choice := in.choice()
	if err := checkModeChoice(repoID, r, choice); err != nil {
		return err
	}
	return applyModeChoice(ctx, tx, repoID, r.Key, choice)
}

const maxTrialMatches = 20

type SecretRuleMatch struct {
	Path string
	Line int
	Hint string
}

type SecretRuleTrial struct {
	Matches, Files int
	First          []SecretRuleMatch
	// It stopped at its time or file limit.
	Incomplete bool
}

type secretRuleTrier interface {
	tryRules(ctx context.Context, repo *model.Repository, rules *secretscan.Ruleset) (*SecretRuleTrial, error)
}

// Try runs an unsaved expression over the default branch of repo and stores nothing but that it was tried.
func (s *SecretRuleService) Try(ctx context.Context, scope int64, repo *model.Repository, expr string) (*SecretRuleTrial, error) {
	expr = strings.TrimSpace(expr)
	if err := checkExpression(expr); err != nil {
		return nil, err
	}
	settings := map[string]secretscan.Setting{}
	for _, t := range secretscan.BuiltinTypes() {
		settings[t] = secretscan.Setting{Mode: secretscan.Off}
	}
	rules, err := secretscan.NewRuleset(settings, []secretscan.CustomRule{{Expression: expr}}, nil)
	if err != nil {
		return nil, err
	}
	trial, err := s.trier.tryRules(ctx, repo, rules)
	if err != nil {
		return nil, err
	}
	return trial, s.rules.RecordTry(ctx, scope, expressionDigest(expr))
}

func (s *SecretScanService) tryRules(ctx context.Context, repo *model.Repository, rules *secretscan.Ruleset) (*SecretRuleTrial, error) {
	dir, err := RepoDir(s.git.ReposRoot, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return nil, err
	}
	local, err := gogit.PlainOpen(dir)
	if err != nil {
		return nil, fmt.Errorf("secret rule trial: open repo: %w", err)
	}
	t := &ruleTrial{SecretRuleTrial: &SecretRuleTrial{}, svc: s, repo: local, rules: rules, deadline: time.Now().Add(s.cfg.PushTimeout)}
	ref, err := local.Reference(plumbing.NewBranchReferenceName(repo.DefaultBranch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return t.SecretRuleTrial, nil
	}
	if err != nil {
		return nil, fmt.Errorf("secret rule trial: %w", err)
	}
	commit, err := local.CommitObject(ref.Hash())
	if err != nil {
		return nil, fmt.Errorf("secret rule trial: %w", err)
	}
	t.Incomplete = !t.tree(ctx, commit.TreeHash, "")
	return t.SecretRuleTrial, ctx.Err()
}

type ruleTrial struct {
	*SecretRuleTrial
	svc          *SecretScanService
	repo         *gogit.Repository
	rules        *secretscan.Ruleset
	deadline     time.Time
	trees, blobs int
}

// tree reports false when it stopped at a limit.
func (t *ruleTrial) tree(ctx context.Context, h plumbing.Hash, prefix string) bool {
	if t.trees++; t.trees > maxTreeVisits || len(prefix) > maxTreePath || t.late(ctx) {
		return false
	}
	tree, err := object.GetTree(t.repo.Storer, h)
	if err != nil {
		return false
	}
	for _, e := range tree.Entries {
		switch e.Mode {
		case filemode.Dir:
			if !t.tree(ctx, e.Hash, prefix+e.Name+"/") {
				return false
			}
		case filemode.Regular, filemode.Executable, filemode.Deprecated:
			if t.blobs++; t.blobs > t.svc.cfg.MaxBlobs || t.late(ctx) || !t.blob(e.Hash, prefix+e.Name) {
				return false
			}
		}
	}
	return true
}

func (t *ruleTrial) late(ctx context.Context) bool {
	return ctx.Err() != nil || time.Now().After(t.deadline)
}

func (t *ruleTrial) blob(h plumbing.Hash, path string) bool {
	blob, err := t.repo.BlobObject(h)
	if err != nil {
		return false
	}
	if blob.Size > int64(t.svc.cfg.MaxBlobBytes) {
		return true
	}
	rd, err := blob.Reader()
	if err != nil {
		return false
	}
	content, err := io.ReadAll(rd)
	_ = rd.Close()
	if err != nil {
		return false
	}
	before := t.Matches
	t.rules.Each(path, content, t.svc.cfg.MaxBlobBytes, func(f secretscan.Finding) bool {
		t.Matches++
		if len(t.First) < maxTrialMatches {
			t.First = append(t.First, SecretRuleMatch{Path: path, Line: f.Line, Hint: secretscan.Mask(f.Value)})
		}
		return true
	})
	if t.Matches > before {
		t.Files++
	}
	return true
}
