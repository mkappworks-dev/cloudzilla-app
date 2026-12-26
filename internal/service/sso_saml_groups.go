package service

import (
	"context"
	"log/slog"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *SSOService) WithGroupSync(g *GroupSyncService) *SSOService {
	s.groups = g
	return s
}

// syncSAMLGroups never blocks the sign-in: the person keeps the memberships they had.
func (s *SSOService) syncSAMLGroups(ctx context.Context, u *model.User, stmts []samlAttrStmt) {
	if s.groups == nil {
		return
	}
	set, err := s.groups.Settings(ctx)
	if err != nil {
		slog.Error("saml groups", "user_id", u.ID, "error", err)
		return
	}
	if set.Source != model.GroupSourceSAML {
		return
	}
	groups, known := samlGroups(stmts, set.Attribute)
	if !known {
		slog.Warn("saml groups: the identity provider sent a link instead of the groups, because the person is in too many; memberships are left as they are",
			"user_id", u.ID)
		return
	}
	if err := s.groups.SetSAMLGroups(ctx, u.ID, groups); err != nil {
		slog.Error("saml groups", "user_id", u.ID, "error", err)
	}
}

// samlGroups reads a missing attribute as no groups: Keycloak and Okta leave it out for someone in none. known is false
// when Entra sends the link that replaces the groups of a person in more than 150.
func samlGroups(stmts []samlAttrStmt, attribute string) (groups []string, known bool) {
	found, linked := false, false
	for _, stmt := range stmts {
		for _, a := range stmt.Attributes {
			if strings.HasSuffix(strings.ToLower(a.Name), "/groups.link") {
				linked = true
			}
			if !strings.EqualFold(a.Name, attribute) {
				continue
			}
			found = true
			for _, v := range a.Values {
				if v = strings.TrimSpace(v); v != "" {
					groups = append(groups, v)
				}
			}
		}
	}
	return groups, found || !linked
}
