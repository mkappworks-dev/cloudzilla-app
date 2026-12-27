package service

import (
	"context"
	"errors"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrSecretAlertNotFound = store.ErrSecretAlertNotFound
	ErrSecretAlertState    = store.ErrSecretAlertState
	ErrSecretAllowRefused  = errors.New("only a false positive or a test value can be allowed, and not a Cloudzilla token")
	ErrSecretResolution    = errors.New("unknown resolution")
)

const secretAlertsPerPage = 25

// Records the actor and checks nothing about them: authorisation is the handler's.
type SecretAlertService struct{ alerts *store.SecretAlertStore }

func NewSecretAlertService(alerts *store.SecretAlertStore) *SecretAlertService {
	return &SecretAlertService{alerts: alerts}
}

func (s *SecretAlertService) Record(ctx context.Context, repoID int64, f secretscan.Finding, loc model.SecretSighting, kind string) (*model.SecretScanAlert, bool, error) {
	if kind != model.SecretEventFound && kind != model.SecretEventBlocked {
		return nil, false, errors.New("secret alert record: kind must be found or blocked")
	}
	loc.Line = f.Line
	return s.alerts.Record(ctx, repoID, f.Type, secretscan.Hash(repoID, f.Value), secretscan.Mask(f.Value), kind, loc)
}

func (s *SecretAlertService) AppendLocation(ctx context.Context, repoID int64, f secretscan.Finding, loc model.SecretSighting) error {
	loc.Line = f.Line
	return s.alerts.AppendLocation(ctx, repoID, secretscan.Hash(repoID, f.Value), loc)
}

func (s *SecretAlertService) Close(ctx context.Context, alertID, actorID int64, resolution string) error {
	if !validResolution(resolution) {
		return ErrSecretResolution
	}
	return s.alerts.Close(ctx, alertID, actorID, resolution, model.SecretEventClosed, false)
}

func (s *SecretAlertService) Reopen(ctx context.Context, alertID, actorID int64) error {
	return s.alerts.Reopen(ctx, alertID, actorID)
}

func (s *SecretAlertService) Open(ctx context.Context, repoID int64) ([]model.SecretScanAlert, error) {
	return s.alerts.Open(ctx, repoID)
}

func (s *SecretAlertService) CloseByRuleChange(ctx context.Context, repoID, alertID int64, locations int) (bool, error) {
	return s.alerts.CloseByRuleChange(ctx, repoID, alertID, locations)
}

func (s *SecretAlertService) Allow(ctx context.Context, alertID, actorID int64, resolution string) error {
	if resolution != model.SecretResolutionFalsePositive && resolution != model.SecretResolutionUsedInTests {
		return ErrSecretAllowRefused
	}
	alert, err := s.alerts.GetByID(ctx, alertID)
	if err != nil {
		return err
	}
	if alert.SecretType == model.SecretTypeCloudzillaToken {
		return ErrSecretAllowRefused
	}
	return s.alerts.Close(ctx, alertID, actorID, resolution, model.SecretEventAllowed, false)
}

func (s *SecretAlertService) AutoRevoke(ctx context.Context, alertID int64) error {
	return s.alerts.Close(ctx, alertID, 0, model.SecretResolutionRevoked, model.SecretEventAutoRevoked, true)
}

func (s *SecretAlertService) BlockedOpen(ctx context.Context, repoID int64, hashes []string) ([]model.SecretScanAlert, error) {
	return s.alerts.BlockedOpen(ctx, repoID, hashes)
}

func (s *SecretAlertService) MarkReached(ctx context.Context, repoID int64, commitSHAs []string) error {
	return s.alerts.MarkReached(ctx, repoID, commitSHAs)
}

func (s *SecretAlertService) IsClosed(ctx context.Context, repoID int64, hash string) (bool, error) {
	return s.alerts.IsClosed(ctx, repoID, hash)
}

func (s *SecretAlertService) List(ctx context.Context, v RefView, state, secretType string, page int) ([]model.SecretScanAlert, int, error) {
	return s.alerts.List(ctx, v.repoID(), v.pullSight(), state, secretType, page, secretAlertsPerPage)
}

func (s *SecretAlertService) Get(ctx context.Context, v RefView, number int) (*model.SecretScanAlert, error) {
	return s.alerts.Get(ctx, v.repoID(), number, v.pullSight())
}

func (s *SecretAlertService) Locations(ctx context.Context, v RefView, alertID int64) ([]model.SecretScanLocation, error) {
	return s.alerts.Locations(ctx, alertID, v.pullSight())
}

func (s *SecretAlertService) Events(ctx context.Context, v RefView, alertID int64) ([]model.SecretScanEvent, error) {
	return s.alerts.Events(ctx, alertID, v.pullSight())
}

func (s *SecretAlertService) OpenCount(ctx context.Context, v RefView) (int, error) {
	return s.alerts.OpenCount(ctx, v.repoID(), v.pullSight())
}

func (s *SecretAlertService) OpenCountByType(ctx context.Context, v RefView) (map[string]int, error) {
	return s.alerts.OpenCountByType(ctx, v.repoID(), v.pullSight())
}

func (s *SecretAlertService) SweepBlocked(ctx context.Context, olderThan time.Time) (int, error) {
	return s.alerts.SweepBlocked(ctx, olderThan)
}

func validResolution(r string) bool {
	return r == model.SecretResolutionRevoked || r == model.SecretResolutionFalsePositive || r == model.SecretResolutionUsedInTests
}
