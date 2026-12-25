package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	ciSecretPurpose = "ci-secret"
	// MaxCISecrets and MaxCISecretBytes keep a claim response and the masker small.
	MaxCISecrets     = 100
	MaxCISecretBytes = 16 << 10
)

var (
	ErrCISecretNoKey     = errors.New("secrets need security.secret_key, which is not set on this Instance")
	ErrCISecretName      = errors.New("a secret name is letters, digits and underscores, not starting with a digit, up to 100 characters")
	ErrCISecretValue     = errors.New("a secret value is 1 byte to 16 KiB")
	ErrCISecretLimit     = errors.New("a repository, an organization or an environment can hold 100 secrets")
	ErrCISecretForbidden = errors.New("forbidden: managing this repository is required")
	ErrCISecretNotFound  = errors.New("secret not found")
)

var ciSecretNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,99}$`)

// CISecretService keeps repo secrets sealed with security.secret_key. Values go in and are never read back by a page:
// only the claim response and the log masker open them.
type CISecretService struct {
	secrets *store.CISecretStore
	box     *secretbox.Box
	repoSvc *RepoService
}

func NewCISecretService(secrets *store.CISecretStore, box *secretbox.Box, repoSvc *RepoService) *CISecretService {
	return &CISecretService{secrets: secrets, box: box, repoSvc: repoSvc}
}

func (s *CISecretService) HasKey() bool { return s.box != nil }

func (s *CISecretService) List(ctx context.Context, repoID int64) ([]model.CISecret, error) {
	return s.names(ctx, store.RepoSecrets(repoID))
}

func (s *CISecretService) ListOrg(ctx context.Context, orgID int64) ([]model.CISecret, error) {
	return s.names(ctx, store.OrgSecrets(orgID))
}

func (s *CISecretService) ListEnvironment(ctx context.Context, envID int64) ([]model.CISecret, error) {
	return s.names(ctx, store.EnvironmentSecrets(envID))
}

func (s *CISecretService) names(ctx context.Context, o store.SecretOwner) ([]model.CISecret, error) {
	rows, err := s.secrets.List(ctx, o, false)
	if err != nil {
		return nil, err
	}
	return secretModels(rows), nil
}

func secretModels(rows []store.SecretRow) []model.CISecret {
	out := make([]model.CISecret, len(rows))
	for i, r := range rows {
		out[i] = model.CISecret{ID: r.ID, Name: r.Name, CreatedBy: r.CreatedBy, CreatedByName: r.CreatedByName,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	}
	return out
}

func (s *CISecretService) ListInherited(ctx context.Context, repoID int64) ([]model.CISecret, error) {
	rows, err := s.secrets.ListOrgOfRepo(ctx, repoID, false)
	if err != nil {
		return nil, err
	}
	return secretModels(rows), nil
}

func (s *CISecretService) seal(name, value string) ([]byte, error) {
	if !ciSecretNameRe.MatchString(name) {
		return nil, ErrCISecretName
	}
	if value == "" || len(value) > MaxCISecretBytes {
		return nil, ErrCISecretValue
	}
	sealed, err := s.box.Seal(ciSecretPurpose, []byte(value))
	if errors.Is(err, secretbox.ErrNoKey) {
		return nil, ErrCISecretNoKey
	}
	if err != nil {
		return nil, fmt.Errorf("seal ci secret: %w", err)
	}
	return sealed, nil
}

// The caller has checked that userID may manage o.
func (s *CISecretService) save(ctx context.Context, o store.SecretOwner, userID int64, name, value string) error {
	sealed, err := s.seal(name, value)
	if err != nil {
		return err
	}
	exists, err := s.secrets.Exists(ctx, o, name)
	if err != nil {
		return err
	}
	if !exists {
		if n, err := s.secrets.Count(ctx, o); err != nil {
			return err
		} else if n >= MaxCISecrets {
			return ErrCISecretLimit
		}
	}
	return s.secrets.Upsert(ctx, o, name, sealed, userID)
}

// The caller has checked that the user may manage o.
func (s *CISecretService) remove(ctx context.Context, o store.SecretOwner, name string) error {
	ok, err := s.secrets.Delete(ctx, o, name)
	if err != nil {
		return err
	}
	if !ok {
		return ErrCISecretNotFound
	}
	return nil
}

// The caller has checked that userID owns the organization.
func (s *CISecretService) SaveOrg(ctx context.Context, orgID, userID int64, name, value string) error {
	return s.save(ctx, store.OrgSecrets(orgID), userID, name, value)
}

// The caller has checked ownership.
func (s *CISecretService) DeleteOrg(ctx context.Context, orgID int64, name string) error {
	return s.remove(ctx, store.OrgSecrets(orgID), name)
}

func (s *CISecretService) Save(ctx context.Context, repo *model.Repository, userID int64, name, value string) error {
	if !s.repoSvc.CanManage(ctx, repo, userID) {
		return ErrCISecretForbidden
	}
	return s.save(ctx, store.RepoSecrets(repo.ID), userID, name, value)
}

func (s *CISecretService) Delete(ctx context.Context, repo *model.Repository, userID int64, name string) error {
	if !s.repoSvc.CanManage(ctx, repo, userID) {
		return ErrCISecretForbidden
	}
	return s.remove(ctx, store.RepoSecrets(repo.ID), name)
}

func (s *CISecretService) Has(ctx context.Context, repoID int64, name string) (bool, error) {
	own, err := s.secrets.List(ctx, store.RepoSecrets(repoID), false)
	if err != nil {
		return false, err
	}
	org, err := s.secrets.ListOrgOfRepo(ctx, repoID, false)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(slices.Concat(own, org), func(r store.SecretRow) bool { return r.Name == name }), nil
}

// The environment's secrets override the repo's of the same name, and those its organization's. A value that no longer opens (the key changed)
// is left out and logged, so one bad row cannot fail a claim. The caller withholds them from a fork Run.
func (s *CISecretService) Values(ctx context.Context, repoID int64, envID *int64) (map[string]string, error) {
	orgRows, err := s.secrets.ListOrgOfRepo(ctx, repoID, true)
	if err != nil {
		return nil, err
	}
	repoRows, err := s.secrets.List(ctx, store.RepoSecrets(repoID), true)
	if err != nil {
		return nil, err
	}
	var envRows []store.SecretRow
	if envID != nil {
		if envRows, err = s.secrets.List(ctx, store.EnvironmentSecrets(*envID), true); err != nil {
			return nil, err
		}
	}
	return s.open(slices.Concat(orgRows, repoRows, envRows)), nil
}

func (s *CISecretService) EnvironmentValues(ctx context.Context, envID int64) (map[string]string, error) {
	rows, err := s.secrets.List(ctx, store.EnvironmentSecrets(envID), true)
	if err != nil {
		return nil, err
	}
	return s.open(rows), nil
}

func (s *CISecretService) open(rows []store.SecretRow) map[string]string {
	if len(rows) == 0 {
		return nil
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		v, err := s.box.Open(ciSecretPurpose, r.ValueEnc)
		if err != nil {
			slog.Warn("ci secret does not open; leaving it out", "secret_id", r.ID, "name", r.Name, "error", err)
			continue
		}
		out[r.Name] = string(v)
	}
	return out
}

// SecretValues has the repository's value too where the environment has one of the same name: a called Workflow can be
// given that one under another name.
func (s *CISecretService) SecretValues(ctx context.Context, repoID int64, envID *int64) ([]string, error) {
	m, err := s.Values(ctx, repoID, nil)
	if err != nil {
		return nil, err
	}
	vals := slices.Collect(maps.Values(m))
	if envID != nil {
		own, err := s.EnvironmentValues(ctx, *envID)
		if err != nil {
			return nil, err
		}
		vals = slices.AppendSeq(vals, maps.Values(own))
	}
	slices.Sort(vals)
	return slices.Compact(vals), nil
}
