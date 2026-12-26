package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type SCIMMeta struct {
	ResourceType string    `json:"resourceType"`
	Created      time.Time `json:"created"`
	LastModified time.Time `json:"lastModified"`
	Location     string    `json:"location"`
}

type scimNameResource struct {
	Formatted  string `json:"formatted,omitempty"`
	GivenName  string `json:"givenName,omitempty"`
	FamilyName string `json:"familyName,omitempty"`
}

type scimEmailResource struct {
	Value   string `json:"value"`
	Type    string `json:"type"`
	Primary bool   `json:"primary"`
}

// SCIMUserResource says what the identity provider last sent, not what the account has become since: a difference would
// make it send the value again on every sync.
type SCIMUserResource struct {
	Schemas     []string            `json:"schemas"`
	ID          string              `json:"id"`
	ExternalID  string              `json:"externalId,omitempty"`
	UserName    string              `json:"userName"`
	DisplayName string              `json:"displayName,omitempty"`
	Name        *scimNameResource   `json:"name,omitempty"`
	Emails      []scimEmailResource `json:"emails"`
	Active      bool                `json:"active"`
	Meta        SCIMMeta            `json:"meta"`
}

func (s *SCIMService) userResource(u *model.SCIMUser) *SCIMUserResource {
	r := &SCIMUserResource{
		Schemas: []string{scimSchemaUser}, ID: u.ID, ExternalID: u.ExternalID, UserName: u.UserName, DisplayName: u.Name.Display,
		Emails: []scimEmailResource{{Value: u.Email, Type: "work", Primary: true}}, Active: u.Active,
		Meta: SCIMMeta{ResourceType: "User", Created: u.CreatedAt.UTC(), LastModified: u.UpdatedAt.UTC(), Location: s.location("Users", u.ID)},
	}
	if n := u.Name; n.Formatted != "" || n.Given != "" || n.Family != "" {
		r.Name = &scimNameResource{Formatted: n.Formatted, GivenName: n.Given, FamilyName: n.Family}
	}
	return r
}

var scimUserFilterFields = map[string]string{
	"id": model.SCIMFieldID, "username": model.SCIMFieldUserName, "externalid": model.SCIMFieldExternalID, "displayname": model.SCIMFieldDisplayName,
}

// SCIMPage is a list request; StartIndex counts from 1 and a negative Count means the default.
type SCIMPage struct {
	Filter            string
	StartIndex, Count int
}

func (p SCIMPage) query(terms []model.SCIMTerm) model.SCIMQuery {
	if p.Count < 0 || p.Count > scimMaxPageSize {
		p.Count = scimMaxPageSize
	}
	return model.SCIMQuery{Terms: terms, Offset: max(p.StartIndex, 1) - 1, Limit: p.Count}
}

func (s *SCIMService) ListUsers(ctx context.Context, p SCIMPage) (*SCIMList, error) {
	terms, err := parseSCIMFilter(p.Filter, scimUserURN, scimUserFilterFields)
	if err != nil {
		return nil, err
	}
	q := p.query(terms)
	users, total, err := s.store.ListUsers(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]*SCIMUserResource, len(users))
	for i := range users {
		out[i] = s.userResource(&users[i])
	}
	return newSCIMList(out, total, q.Offset+1), nil
}

var errSCIMNoUser = &SCIMError{Status: http.StatusNotFound, Detail: "No such user."}

func (s *SCIMService) getUser(ctx context.Context, id string) (*model.SCIMUser, error) {
	u, err := s.store.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errSCIMNoUser
	}
	return u, err
}

// ByAccount returns nil for an account that isn't provisioned.
func (s *SCIMService) ByAccount(ctx context.Context, userID int64) (*model.SCIMUser, error) {
	u, err := s.store.GetUserByAccount(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (s *SCIMService) GetUser(ctx context.Context, id string) (*SCIMUserResource, error) {
	u, err := s.getUser(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.userResource(u), nil
}

// scimUsername has no numeric fallback for a taken name: two people would swap names depending on who synced first.
func scimUsername(userName string) string {
	local, _, _ := strings.Cut(userName, "@")
	name := strings.Trim(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, strings.ToLower(local)), "-_")
	return name[:min(len(name), maxOwnerNameLen)]
}

func scimProfileEmail(c *scimChange) (string, error) {
	email := *c.userName
	if c.email != nil && *c.email != "" {
		email = *c.email
	}
	if !emailRe.MatchString(email) {
		return "", scimBad("invalidValue", "The user needs an email address: send emails, or a userName that is one.")
	}
	return email, nil
}

func (s *SCIMService) CreateUser(ctx context.Context, body []byte) (*SCIMUserResource, error) {
	c, err := decodeSCIMUser(body)
	if err != nil {
		return nil, err
	}
	p := c.apply(model.SCIMProfile{Active: true})
	if p.Email, err = scimProfileEmail(c); err != nil {
		return nil, err
	}
	u, err := s.createUser(ctx, p)
	if errors.Is(err, store.ErrUsernameTaken) || errors.Is(err, store.ErrEmailTaken) || errors.Is(err, store.ErrSCIMIdentityTaken) {
		// Someone took it after the checks, perhaps this same request sent twice; checking again names the reason.
		u, err = s.createUser(ctx, p)
	}
	switch {
	case errors.Is(err, store.ErrSCIMUserExists), errors.Is(err, store.ErrSCIMIdentityTaken):
		return nil, scimUniqueness("A user with that userName or externalId already exists.")
	case errors.Is(err, store.ErrSCIMNoNameID):
		return nil, scimBad("invalidValue", "externalId is required: this instance uses it as the SAML NameID.")
	case err != nil:
		return nil, err
	}
	if err := s.store.ClearCreateConflict(ctx, p); err != nil {
		slog.Warn("scim create: clear conflict", "user_id", u.UserID, "error", err)
	}
	return s.userResource(u), nil
}

func (s *SCIMService) createUser(ctx context.Context, p model.SCIMProfile) (*model.SCIMUser, error) {
	if known, err := s.store.IdentityProvisioned(ctx, p.UserName, p.ExternalID); err != nil {
		return nil, err
	} else if known {
		return nil, store.ErrSCIMUserExists
	}
	u, err := s.store.AdoptUser(ctx, p)
	if err != nil {
		return nil, err
	}
	if u != nil {
		s.record(ctx, model.AuditActionSCIMUserAdopt, u, map[string]any{"user_name": p.UserName, "external_id": p.ExternalID, "active": p.Active})
		if p.Active {
			return u, nil
		}
		// The adoption stands when the last superadmin can't be suspended: the answer then says active: true.
		var refused *SCIMError
		if err := s.suspend(ctx, u); err != nil && !errors.As(err, &refused) {
			return nil, err
		}
		return u, nil
	}

	username := scimUsername(p.UserName)
	if owner, err := s.store.EmailOwner(ctx, p.Email); err != nil {
		return nil, err
	} else if owner != 0 {
		return nil, s.refuseCreate(ctx, p, username, model.SCIMReasonEmailTaken, owner)
	}
	if ValidateOwnerName(username) != nil {
		return nil, s.refuseCreate(ctx, p, username, model.SCIMReasonUsernameInvalid, 0)
	}
	if taken, err := s.users.OwnerNameTaken(ctx, username); err != nil {
		return nil, err
	} else if taken {
		owner, err := s.store.UsernameOwner(ctx, username)
		if err != nil {
			return nil, err
		}
		return nil, s.refuseCreate(ctx, p, username, model.SCIMReasonUsernameTaken, owner)
	}
	if u, err = s.store.CreateUser(ctx, username, p); err != nil {
		return nil, err
	}
	s.record(ctx, model.AuditActionSCIMUserCreate, u, map[string]any{"user_name": p.UserName, "external_id": p.ExternalID, "active": p.Active})
	return u, nil
}

func (s *SCIMService) refuseCreate(ctx context.Context, p model.SCIMProfile, username, reason string, owner int64) error {
	// The account in the way may be this same person's, made by a request that ran alongside.
	if known, err := s.store.IdentityProvisioned(ctx, p.UserName, p.ExternalID); err != nil {
		return err
	} else if known {
		return store.ErrSCIMUserExists
	}
	c := model.SCIMConflict{Kind: model.SCIMConflictCreate, Reason: reason, SCIMProfile: p, WantedUsername: username}
	if owner != 0 {
		c.UserID = &owner
	}
	if err := s.store.RecordConflict(ctx, c); err != nil {
		return err
	}
	return scimUniqueness("The email or username belongs to an existing account or can't be used. An administrator can resolve this under Single sign-on.")
}

// record logs a failed write instead of returning it: the change is already made, and refusing would only make the
// identity provider repeat it.
func (s *SCIMService) record(ctx context.Context, action string, u *model.SCIMUser, meta map[string]any) {
	if meta == nil {
		meta = map[string]any{}
	}
	if t := model.SCIMTokenFrom(ctx); t != nil {
		meta["token"] = t.Name
	}
	if err := s.audit.RecordOffline(ctx, model.AuditActorSCIM, action, model.AuditTargetUser, u.UserID, u.Username, meta); err != nil {
		slog.Error("audit scim change", "action", action, "user_id", u.UserID, "error", err)
	}
}

func logSCIMFailure(op string, userID int64, err error) {
	slog.Error("scim update", "op", op, "user_id", userID, "error", err)
}
