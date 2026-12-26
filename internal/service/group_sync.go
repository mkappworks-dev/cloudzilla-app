package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrSyncedMember      = store.ErrSyncedMember
	ErrMappingExists     = store.ErrMappingExists
	ErrMappingTarget     = store.ErrMappingTarget
	ErrGroupUnknown      = store.ErrGroupUnknown
	ErrGroupSyncOff      = store.ErrGroupSyncOff
	ErrGroupSource       = errors.New("groups come from saml, from scim or from nowhere")
	ErrGroupAttribute    = errors.New("saml groups need the name of an attribute")
	ErrGroupValueMissing = errors.New("the mapping needs a group")
)

// maxGroupName is in bytes: a unique index holds the name, and an index entry has a limit.
const maxGroupName = 1000

// GroupSyncService gives organization and team membership from groups at the identity provider. Admin methods expect a
// superadmin whose identity the caller has confirmed.
type GroupSyncService struct {
	store *store.GroupSyncStore
	audit *AuditService
}

func NewGroupSyncService(s *store.GroupSyncStore, audit *AuditService) *GroupSyncService {
	return &GroupSyncService{store: s, audit: audit}
}

func (s *GroupSyncService) Settings(ctx context.Context) (model.GroupSyncSettings, error) {
	return s.store.Settings(ctx)
}

func (s *GroupSyncService) SaveSettings(ctx context.Context, set model.GroupSyncSettings) error {
	set.Attribute = strings.TrimSpace(set.Attribute)
	switch set.Source {
	case model.GroupSourceOff, model.GroupSourceSCIM:
	case model.GroupSourceSAML:
		if set.Attribute == "" || len(set.Attribute) > maxGroupName {
			return ErrGroupAttribute
		}
	default:
		return ErrGroupSource
	}
	return s.store.SaveSettings(ctx, set)
}

type GroupMappingPage struct {
	model.GroupSyncSettings
	Mappings []model.GroupMapping
	// Groups are those received over SCIM, while they are the source.
	Groups  []model.IDPGroup
	Targets []string
}

func (s *GroupSyncService) Page(ctx context.Context) (*GroupMappingPage, error) {
	set, err := s.store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	p := &GroupMappingPage{GroupSyncSettings: set}
	if set.Source == model.GroupSourceOff {
		return p, nil
	}
	if p.Mappings, err = s.store.ListMappings(ctx, set.Source); err != nil {
		return nil, err
	}
	if p.Targets, err = s.store.ListTargets(ctx); err != nil {
		return nil, err
	}
	if set.Source == model.GroupSourceSCIM {
		if p.Groups, _, err = s.store.ListSCIMGroups(ctx, model.SCIMQuery{Limit: math.MaxInt32}); err != nil {
			return nil, err
		}
		slices.SortFunc(p.Groups, func(a, b model.IDPGroup) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
	}
	return p, nil
}

// AddMapping maps group, a value of the SAML attribute or the ID of a SCIM group, to target, "org" or "org/team".
func (s *GroupSyncService) AddMapping(ctx context.Context, source, group, target string) (*model.GroupMapping, error) {
	group = strings.TrimSpace(group)
	if group == "" || len(group) > maxGroupName {
		return nil, ErrGroupValueMissing
	}
	org, team, isTeam := strings.Cut(strings.TrimSpace(target), "/")
	if org == "" || (isTeam && team == "") {
		return nil, ErrMappingTarget
	}
	m, changes, err := s.store.AddMapping(ctx, source, group, org, team)
	if err != nil {
		return nil, err
	}
	s.record(ctx, changes)
	return m, nil
}

func (s *GroupSyncService) DeleteMapping(ctx context.Context, id int64) (*model.GroupMapping, error) {
	m, changes, err := s.store.DeleteMapping(ctx, id)
	if err != nil {
		return nil, err
	}
	s.record(ctx, changes)
	return m, nil
}

// SetSAMLGroups makes values the groups a person is in. It does nothing unless groups come from SAML.
func (s *GroupSyncService) SetSAMLGroups(ctx context.Context, userID int64, values []string) error {
	changes, err := s.store.SetSAMLGroups(ctx, userID, values)
	if err != nil {
		return err
	}
	s.record(ctx, changes)
	return nil
}

func (s *GroupSyncService) record(ctx context.Context, changes []model.MembershipChange) {
	if s == nil {
		return
	}
	for _, c := range changes {
		action := model.AuditActionSSOMemberRemove
		meta := map[string]any{"organization": c.OrgName}
		if c.Added {
			action = model.AuditActionSSOMemberAdd
			meta["group"] = c.Groups
		}
		if c.TeamName != "" {
			meta["team"] = c.TeamName
		}
		if t := model.SCIMTokenFrom(ctx); t != nil {
			meta["token"] = t.Name
		}
		if err := s.audit.RecordOffline(ctx, c.Source, action, model.AuditTargetUser, c.UserID, c.Username, meta); err != nil {
			slog.Error("audit group sync", "action", action, "user_id", c.UserID, "error", err)
		}
	}
}
