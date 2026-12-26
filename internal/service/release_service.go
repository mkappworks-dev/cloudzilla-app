package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrReleaseTagInUse = errors.New("a release already exists for this tag")

var ErrInvalidTagName = errors.New(`tag name must match ^[A-Za-z0-9._/-]{1,255}$ and be a valid git ref name`)

// tagNamePattern excludes '@' to keep clear of reflog syntax.
var tagNamePattern = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,255}$`)

// The charset alone lets through names CodeService.CreateTag refuses (x.lock, v1., a/.b), which would surface as a 500 after the release lookups.
func validTagName(tagName string) bool {
	return tagNamePattern.MatchString(tagName) && gitref.ValidateName(tagName) == nil
}

type ReleaseService struct {
	releases *store.ReleaseStore
	repos    *store.RepoStore
	code     *CodeService
	assets   *ReleaseAssetService
	pushes   *PushMirrorService
	tags     *TagProtectionService

	pushRules *PushRuleService
	secrets   *PushScanService
}

func NewReleaseService(releases *store.ReleaseStore, repos *store.RepoStore, code *CodeService) *ReleaseService {
	return &ReleaseService{releases: releases, repos: repos, code: code}
}

func (s *ReleaseService) WithPushMirrors(p *PushMirrorService) *ReleaseService {
	s.pushes = p
	return s
}

func (s *ReleaseService) WithTagRules(t *TagProtectionService) *ReleaseService {
	s.tags = t
	return s
}

func (s *ReleaseService) WithPushRules(r *PushRuleService) *ReleaseService {
	s.pushRules = r
	return s
}

func (s *ReleaseService) WithSecretScan(scan *PushScanService) *ReleaseService {
	s.secrets = scan
	return s
}

func (s *ReleaseService) WithAssets(a *ReleaseAssetService) *ReleaseService {
	s.assets = a
	return s
}

func (s *ReleaseService) Create(ctx context.Context, owner, repoName, tagName, target, name, body string, isPrerelease, isDraft bool, authorID int64) (*model.Release, error) {
	if !validTagName(tagName) {
		return nil, ErrInvalidTagName
	}

	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}

	if _, err := s.releases.GetByTag(ctx, repo.ID, tagName); err == nil {
		return nil, ErrReleaseTagInUse
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("could not check existing releases: %w", err)
	}

	refs, err := s.code.ListRefs(ctx, owner, repoName, repo.DefaultBranch)
	if err != nil {
		return nil, fmt.Errorf("could not list refs: %w", err)
	}
	tagFound := false
	for _, t := range refs.Tags {
		if t.Name == tagName {
			tagFound = true
			break
		}
	}
	if !tagFound {
		if target == "" {
			target = repo.DefaultBranch
		}
		var checks []RefCheck
		if s.pushRules != nil {
			checks = append(checks, s.pushRules.RefCheck(ctx, repo, authorID, plumbing.NewTagReferenceName(tagName), ByPerson))
		}
		var secrets *RefScan
		if s.secrets != nil {
			secrets = s.secrets.ForRef(ctx, repo, authorID, plumbing.NewTagReferenceName(tagName))
			checks = append(checks, secrets.Check)
		}
		if s.tags != nil {
			if err := s.tags.CheckCreate(ctx, repo.ID, authorID, tagName); err != nil {
				return nil, err
			}
		}
		if err := s.code.CreateTagAs(ctx, owner, repoName, tagName, target, authorID, checks...); IsRuleRefusal(err) {
			return nil, err
		} else if err != nil {
			return nil, fmt.Errorf("could not create tag %q on %q: %w", tagName, target, err)
		}
		if secrets != nil {
			secrets.Moved()
		}
		if s.pushes != nil {
			s.pushes.OnRefsChangedAsync(repo.ID)
		}
	}

	var publishedAt *time.Time
	if !isDraft {
		now := time.Now()
		publishedAt = &now
	}

	r := &model.Release{
		RepoID:       repo.ID,
		TagName:      tagName,
		Name:         name,
		Body:         body,
		IsPrerelease: isPrerelease,
		IsDraft:      isDraft,
		AuthorID:     authorID,
		PublishedAt:  publishedAt,
	}
	if err := s.releases.Create(ctx, r); err != nil {
		// A concurrent Create won the unique violation; answer as the pre-check does so the user sees one wording.
		if errors.Is(err, store.ErrReleaseTagInUseStore) {
			return nil, ErrReleaseTagInUse
		}
		return nil, err
	}
	return r, nil
}

func (s *ReleaseService) CountPublished(ctx context.Context, repoID int64) (int, error) {
	return s.releases.CountPublished(ctx, repoID)
}

func (s *ReleaseService) ListByRepo(ctx context.Context, owner, repoName string, includeDrafts bool) ([]model.Release, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.releases.ListByRepo(ctx, repo.ID, includeDrafts)
}

func (s *ReleaseService) GetByTag(ctx context.Context, owner, repoName, tagName string) (*model.Release, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.releases.GetByTag(ctx, repo.ID, tagName)
}

func (s *ReleaseService) GetByID(ctx context.Context, owner, repoName string, id int64) (*model.Release, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.releases.GetByID(ctx, id, repo.ID)
}

func (s *ReleaseService) GetLatest(ctx context.Context, owner, repoName string) (*model.Release, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.releases.GetLatest(ctx, repo.ID)
}

func (s *ReleaseService) Update(ctx context.Context, owner, repoName string, id int64, tagName, name, body string, isPrerelease, isDraft bool) (*model.Release, error) {
	if !validTagName(tagName) {
		return nil, ErrInvalidTagName
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	r, err := s.releases.GetByID(ctx, id, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("release not found: %w", err)
	}

	r.TagName = tagName
	r.Name = name
	r.Body = body
	r.IsPrerelease = isPrerelease
	r.IsDraft = isDraft
	if !isDraft && r.PublishedAt == nil {
		now := time.Now()
		r.PublishedAt = &now
	}

	if err := s.releases.Update(ctx, r); err != nil {
		if errors.Is(err, store.ErrReleaseTagInUseStore) {
			return nil, ErrReleaseTagInUse
		}
		return nil, err
	}
	return r, nil
}

func (s *ReleaseService) EditName(ctx context.Context, owner, repoName string, id int64, name string) (*model.Release, error) {
	r, err := s.loadByID(ctx, owner, repoName, id)
	if err != nil {
		return nil, err
	}
	r.Name = name
	if err := s.releases.Update(ctx, r); err != nil {
		return nil, err
	}
	return r, nil
}

// Publishing is one-way; delete + recreate is the only way back.
var ErrReleaseAlreadyPublished = errors.New("release is already published")

func (s *ReleaseService) Publish(ctx context.Context, owner, repoName string, id int64) (*model.Release, error) {
	r, err := s.loadByID(ctx, owner, repoName, id)
	if err != nil {
		return nil, err
	}
	if !r.IsDraft {
		return nil, ErrReleaseAlreadyPublished
	}
	r.IsDraft = false
	if r.PublishedAt == nil {
		now := time.Now()
		r.PublishedAt = &now
	}
	if err := s.releases.Update(ctx, r); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *ReleaseService) EditPrerelease(ctx context.Context, owner, repoName string, id int64, isPrerelease bool) (*model.Release, error) {
	r, err := s.loadByID(ctx, owner, repoName, id)
	if err != nil {
		return nil, err
	}
	r.IsPrerelease = isPrerelease
	if err := s.releases.Update(ctx, r); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *ReleaseService) EditBody(ctx context.Context, owner, repoName string, id int64, body string) (*model.Release, error) {
	r, err := s.loadByID(ctx, owner, repoName, id)
	if err != nil {
		return nil, err
	}
	r.Body = body
	if err := s.releases.Update(ctx, r); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *ReleaseService) loadByID(ctx context.Context, owner, repoName string, id int64) (*model.Release, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	r, err := s.releases.GetByID(ctx, id, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("release not found: %w", err)
	}
	return r, nil
}

func (s *ReleaseService) Delete(ctx context.Context, owner, repoName string, id int64) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	var assets []model.ReleaseAsset
	if s.assets != nil {
		if assets, err = s.assets.ListByRelease(ctx, id); err != nil {
			return fmt.Errorf("list release assets: %w", err)
		}
	}
	if err := s.releases.Delete(ctx, id, repo.ID); err != nil {
		return err
	}
	if s.assets != nil {
		s.assets.DeleteObjects(ctx, assets)
	}
	return nil
}
