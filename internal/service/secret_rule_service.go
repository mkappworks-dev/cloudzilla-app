package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/glob"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	InstanceSecretRules = 0

	maxSecretPaths       = 100
	maxSecretPathLength  = 200
	MaxRepoSecretRules   = 20
	MaxGlobalSecretRules = 50
	maxSecretRuleDesc    = 200
)

// SecretRuleInputError is worded for the form.
type SecretRuleInputError struct {
	Reason string
	// Set when it is about the rule's pattern.
	Expression bool
}

func (e *SecretRuleInputError) Error() string { return e.Reason }

var (
	ErrSecretRuleNotFound = store.ErrSecretRuleNotFound

	ErrSecretModeBelowFloor = &SecretRuleInputError{Reason: "The instance admin requires a stricter mode for this rule."}
	ErrSecretModeRequired   = &SecretRuleInputError{Reason: "Only Block or Alert only can be required in every repository."}
	ErrSecretRuleUntried    = &SecretRuleInputError{Reason: "Try this pattern before you let it block pushes.", Expression: true}
	ErrSecretRuleNameTaken  = &SecretRuleInputError{Reason: "Another rule has this name."}
	ErrSecretRuleName       = &SecretRuleInputError{Reason: "Use 1 to 50 letters, digits, spaces, - and _ for the name."}
	ErrSecretRuleDesc       = &SecretRuleInputError{Reason: fmt.Sprintf("Keep the description to %d characters.", maxSecretRuleDesc)}
	ErrSecretRuleDescText   = &SecretRuleInputError{Reason: "Write the description as one line of text."}
)

// SecretRuleService holds the scanner's settings for a repository, or for the instance when the repository ID is
// InstanceSecretRules. Nothing is cached: a load is a few indexed reads, and a cache would be stale in other processes.
// Authorisation is the handler's.
type SecretRuleService struct {
	rules    *store.SecretRuleStore
	trier    secretRuleTrier
	onChange func()
}

func NewSecretRuleService(rules *store.SecretRuleStore) *SecretRuleService {
	return &SecretRuleService{rules: rules, onChange: func() {}}
}

func (s *SecretRuleService) OnChange(f func()) { s.onChange = f }

func (s *SecretRuleService) WithTrier(t secretRuleTrier) { s.trier = t }

// SecretRule is a rule as one scope sees it.
type SecretRule struct {
	Key string
	// Nil for a built-in rule.
	Custom *model.SecretScanRule
	// The mode this scope chose; nil when it follows Inherited.
	Own       *secretscan.Mode
	Inherited secretscan.Mode
	secretscan.Setting
}

func (r SecretRule) Required() bool { return r.Floor != secretscan.Off }

// Blockable is false for a custom rule whose current expression nobody has tried.
func (r SecretRule) Blockable() bool {
	return r.Custom == nil || r.Custom.TriedDigest == expressionDigest(r.Custom.Expression)
}

type SecretRuleSettings struct {
	Rules             []SecretRule
	OwnPaths          []model.SecretScanPath
	InstancePaths     []model.SecretScanPath
	UsesInstancePaths bool
}

func (c SecretRuleSettings) Rule(key string) (SecretRule, bool) {
	i := slices.IndexFunc(c.Rules, func(r SecretRule) bool { return r.Key == key })
	if i < 0 {
		return SecretRule{}, false
	}
	return c.Rules[i], true
}

// OwnRules is the custom rules that belong to the scope itself, not the instance's as a repository sees them.
func (c SecretRuleSettings) OwnRules(repoID int64) []SecretRule {
	var out []SecretRule
	for _, r := range c.Rules {
		if r.Custom != nil && r.Custom.RepoID == repoID {
			out = append(out, r)
		}
	}
	return out
}

func (c SecretRuleSettings) paths() []model.SecretScanPath {
	if !c.UsesInstancePaths {
		return c.OwnPaths
	}
	return append(slices.Clip(c.InstancePaths), c.OwnPaths...)
}

type secretRuleSource interface {
	Modes(ctx context.Context, repoID int64) ([]model.SecretRuleMode, error)
	Paths(ctx context.Context, repoID int64) ([]model.SecretScanPath, error)
	UsesInstancePaths(ctx context.Context, repoID int64) (bool, error)
}

func loadSecretRules(ctx context.Context, src secretRuleSource, repoID int64, custom []model.SecretScanRule) (*SecretRuleSettings, error) {
	modes, err := src.Modes(ctx, repoID)
	if err != nil {
		return nil, err
	}
	out := &SecretRuleSettings{UsesInstancePaths: true}
	if repoID != InstanceSecretRules {
		if out.UsesInstancePaths, err = src.UsesInstancePaths(ctx, repoID); err != nil {
			return nil, err
		}
	}
	paths, err := src.Paths(ctx, repoID)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		if p.RepoID == repoID {
			out.OwnPaths = append(out.OwnPaths, p)
		} else {
			out.InstancePaths = append(out.InstancePaths, p)
		}
	}
	for _, key := range secretscan.BuiltinTypes() {
		if key != secretscan.CloudzillaToken {
			out.Rules = append(out.Rules, resolveSecretRule(key, repoID, modes))
		}
	}
	for i := range custom {
		r := resolveSecretRule(secretscan.CustomType(custom[i].ID), repoID, modes)
		r.Custom = &custom[i]
		out.Rules = append(out.Rules, r)
	}
	return out, nil
}

// The repository's mode, then the instance's, then the built-in default; a required instance mode is a floor.
func resolveSecretRule(key string, repoID int64, modes []model.SecretRuleMode) SecretRule {
	r := SecretRule{Key: key, Inherited: secretscan.DefaultMode(key)}
	for _, m := range modes {
		mode, ok := secretscan.ParseMode(m.Mode)
		if m.RuleKey != key || !ok {
			continue
		}
		if m.RepoID == repoID {
			r.Own = &mode
		} else {
			r.Inherited = mode
		}
		if m.Enforced {
			r.Floor = mode
		}
	}
	r.Mode = r.Inherited
	if r.Own != nil {
		r.Mode = *r.Own
	}
	r.Mode = max(r.Mode, r.Floor)
	return r
}

func (s *SecretRuleService) load(ctx context.Context, repoID int64, withDeleted bool) (*SecretRuleSettings, error) {
	custom, err := s.rules.Rules(ctx, repoID, withDeleted)
	if err != nil {
		return nil, err
	}
	return loadSecretRules(ctx, s.rules, repoID, custom)
}

func (s *SecretRuleService) Settings(ctx context.Context, repoID int64) (*SecretRuleSettings, error) {
	return s.load(ctx, repoID, false)
}

func (s *SecretRuleService) For(ctx context.Context, repoID int64) (*secretscan.Ruleset, error) {
	return s.ruleset(ctx, repoID, false)
}

// ForSnippets includes deleted rules, whose alerts still show their line.
func (s *SecretRuleService) ForSnippets(ctx context.Context, repoID int64) (*secretscan.Ruleset, error) {
	return s.ruleset(ctx, repoID, true)
}

func (s *SecretRuleService) ruleset(ctx context.Context, repoID int64, withDeleted bool) (*secretscan.Ruleset, error) {
	c, err := s.load(ctx, repoID, withDeleted)
	if err != nil {
		return nil, err
	}
	settings := map[string]secretscan.Setting{}
	var custom []secretscan.CustomRule
	for _, r := range c.Rules {
		settings[r.Key] = r.Setting
		if r.Custom != nil {
			custom = append(custom, secretscan.CustomRule{ID: r.Custom.ID, Name: r.Custom.Name, Expression: r.Custom.Expression})
		}
	}
	var paths []secretscan.PathMode
	for _, p := range c.paths() {
		if mode, ok := secretscan.ParseMode(p.Mode); ok {
			paths = append(paths, secretscan.PathMode{Glob: p.Glob, Mode: mode})
		}
	}
	rs, err := secretscan.NewRuleset(settings, custom, paths)
	if err != nil {
		slog.Error("secret-scan: leaving out rules that do not compile", "repo_id", repoID, "error", err)
	}
	return rs, nil
}

func (s *SecretRuleService) change(ctx context.Context, repoID int64,
	fn func(*store.SecretRuleTx, *SecretRuleSettings) (store.SecretRecheckScope, error)) error {
	err := s.rules.Change(ctx, repoID, func(tx *store.SecretRuleTx) (store.SecretRecheckScope, error) {
		custom, err := tx.Rules(ctx, repoID)
		if err != nil {
			return store.SecretRecheckNone, err
		}
		before, err := loadSecretRules(ctx, tx, repoID, custom)
		if err != nil {
			return store.SecretRecheckNone, err
		}
		return fn(tx, before)
	})
	if err != nil {
		return err
	}
	s.onChange()
	return nil
}

// A nil Mode follows the inherited one. Required is for the instance only.
type SecretModeChoice struct {
	Mode     *secretscan.Mode
	Required bool
}

func (c SecretModeChoice) String() string {
	switch {
	case c.Mode == nil:
		return "default"
	case c.Required:
		return "required " + c.Mode.String()
	}
	return c.Mode.String()
}

type SecretSettingChange struct{ Name, Old, New string }

// A rule that choices leaves out keeps its mode.
func (s *SecretRuleService) SetModes(ctx context.Context, repoID int64, choices map[string]SecretModeChoice) ([]SecretSettingChange, error) {
	var changes []SecretSettingChange
	err := s.change(ctx, repoID, func(tx *store.SecretRuleTx, before *SecretRuleSettings) (store.SecretRecheckScope, error) {
		known := 0
		scope := store.SecretRecheckNone
		for _, r := range before.Rules {
			choice, ok := choices[r.Key]
			if !ok {
				continue
			}
			known++
			// The instance's form always names a mode. Left at the built-in default, the rule keeps following it.
			if repoID == InstanceSecretRules && r.Custom == nil && !choice.Required && choice.Mode != nil && *choice.Mode == r.Inherited {
				choice.Mode = nil
			}
			was := SecretModeChoice{Mode: r.Own, Required: repoID == InstanceSecretRules && r.Required()}
			if choice.String() == was.String() {
				continue
			}
			if err := checkModeChoice(repoID, r, choice); err != nil {
				return scope, err
			}
			if err := applyModeChoice(ctx, tx, repoID, r.Key, choice); err != nil {
				return scope, err
			}
			changes = append(changes, SecretSettingChange{Name: r.name(), Old: was.String(), New: choice.String()})
			after := r.Inherited
			if choice.Mode != nil {
				after = *choice.Mode
			}
			if (r.Mode == secretscan.Off && after != secretscan.Off) || choice.Required != was.Required {
				scope = store.SecretRecheckHistory
			} else {
				scope = max(scope, store.SecretRecheckAlerts)
			}
		}
		if known != len(choices) {
			return scope, ErrSecretRuleNotFound
		}
		return scope, nil
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}

func (r SecretRule) name() string {
	if r.Custom != nil {
		return r.Custom.Name
	}
	return r.Key
}

func checkModeChoice(repoID int64, r SecretRule, c SecretModeChoice) error {
	if c.Required && (repoID != InstanceSecretRules || c.Mode == nil || *c.Mode == secretscan.Off) {
		return ErrSecretModeRequired
	}
	if c.Mode == nil {
		return nil
	}
	if repoID != InstanceSecretRules && *c.Mode < r.Floor {
		return ErrSecretModeBelowFloor
	}
	if *c.Mode == secretscan.Block && !r.Blockable() {
		return ErrSecretRuleUntried
	}
	return nil
}

func applyModeChoice(ctx context.Context, tx *store.SecretRuleTx, repoID int64, key string, c SecretModeChoice) error {
	if c.Mode == nil {
		return tx.ClearMode(ctx, repoID, key)
	}
	return tx.SetMode(ctx, model.SecretRuleMode{RepoID: repoID, RuleKey: key, Mode: c.Mode.String(), Enforced: c.Required})
}

type SecretPathsInput struct {
	Alert, Off []string
	// Ignored for the instance.
	UseInstancePaths bool
}

func (s *SecretRuleService) SetPaths(ctx context.Context, repoID int64, in SecretPathsInput) ([]SecretSettingChange, error) {
	paths, err := parseSecretPaths(repoID, in)
	if err != nil {
		return nil, err
	}
	var changes []SecretSettingChange
	err = s.change(ctx, repoID, func(tx *store.SecretRuleTx, before *SecretRuleSettings) (store.SecretRecheckScope, error) {
		after := *before
		after.OwnPaths = paths
		if repoID != InstanceSecretRules {
			after.UsesInstancePaths = in.UseInstancePaths
		}
		for _, mode := range []secretscan.Mode{secretscan.Alert, secretscan.Off} {
			was, now := globsOf(before.OwnPaths, mode), globsOf(paths, mode)
			if !slices.Equal(was, now) {
				changes = append(changes, SecretSettingChange{Name: mode.String(), Old: strings.Join(was, ", "), New: strings.Join(now, ", ")})
			}
		}
		if after.UsesInstancePaths != before.UsesInstancePaths {
			changes = append(changes, SecretSettingChange{Name: "instance_paths",
				Old: fmt.Sprint(before.UsesInstancePaths), New: fmt.Sprint(after.UsesInstancePaths)})
			if err := tx.SetUsesInstancePaths(ctx, repoID, after.UsesInstancePaths); err != nil {
				return store.SecretRecheckNone, err
			}
		}
		if len(changes) == 0 {
			return store.SecretRecheckNone, nil
		}
		if err := tx.ReplacePaths(ctx, repoID, paths); err != nil {
			return store.SecretRecheckNone, err
		}
		if !slices.Equal(globsOf(before.paths(), secretscan.Off), globsOf(after.paths(), secretscan.Off)) {
			return store.SecretRecheckHistory, nil
		}
		return store.SecretRecheckAlerts, nil
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}

func globsOf(paths []model.SecretScanPath, mode secretscan.Mode) []string {
	var out []string
	for _, p := range paths {
		if p.Mode == mode.String() {
			out = append(out, p.Glob)
		}
	}
	return out
}

func parseSecretPaths(repoID int64, in SecretPathsInput) ([]model.SecretScanPath, error) {
	var out []model.SecretScanPath
	seen := map[string]secretscan.Mode{}
	for _, list := range []struct {
		mode  secretscan.Mode
		globs []string
	}{{secretscan.Alert, in.Alert}, {secretscan.Off, in.Off}} {
		for _, g := range list.globs {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			if was, dup := seen[g]; dup {
				if was != list.mode {
					return nil, &SecretRuleInputError{Reason: g + " is in both lists. Keep it in one."}
				}
				continue
			}
			if len(g) > maxSecretPathLength {
				return nil, &SecretRuleInputError{Reason: fmt.Sprintf("%.40s… is longer than %d characters.", g, maxSecretPathLength)}
			}
			if strings.HasPrefix(g, "!") {
				return nil, &SecretRuleInputError{Reason: g + " starts with !, which is not supported here."}
			}
			if problem := glob.PathProblem(g); problem != "" {
				return nil, &SecretRuleInputError{Reason: g + " " + problem + "."}
			}
			seen[g] = list.mode
			out = append(out, model.SecretScanPath{RepoID: repoID, Glob: g, Mode: list.mode.String()})
		}
	}
	if len(out) > maxSecretPaths {
		return nil, &SecretRuleInputError{Reason: fmt.Sprintf("Use at most %d patterns.", maxSecretPaths)}
	}
	return out, nil
}

var secretRuleName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9 _-]{0,49}$`)

func expressionDigest(expr string) string {
	sum := sha256.Sum256([]byte(expr))
	return hex.EncodeToString(sum[:])
}
