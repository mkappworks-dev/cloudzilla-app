package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type scimMemberResource struct {
	Value   string `json:"value"`
	Display string `json:"display"`
	Type    string `json:"type"`
	Ref     string `json:"$ref"`
}

type SCIMGroupResource struct {
	Schemas     []string `json:"schemas"`
	ID          string   `json:"id"`
	ExternalID  string   `json:"externalId,omitempty"`
	DisplayName string   `json:"displayName"`
	// Members is nil when the request left them out, and empty for a group with nobody in it.
	Members *[]scimMemberResource `json:"members,omitempty"`
	Meta    SCIMMeta              `json:"meta"`
}

var (
	scimGroupURN          = strings.ToLower(scimSchemaGroup) + ":"
	scimGroupFilterFields = map[string]string{
		"id": model.SCIMFieldID, "externalid": model.SCIMFieldExternalID, "displayname": model.SCIMFieldDisplayName,
		"members": model.SCIMFieldMember, "members.value": model.SCIMFieldMember,
	}
	scimMemberPath = regexp.MustCompile(`^members\[\s*value\s+eq\s+"([^"]*)"\s*\]$`)
	scimUUID       = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	errSCIMNoGroup = &SCIMError{Status: http.StatusNotFound, Detail: "No such group."}
)

func (s *SCIMService) groupResources(ctx context.Context, groups []model.IDPGroup, withMembers bool) ([]*SCIMGroupResource, error) {
	var members map[int64][]model.SCIMGroupMember
	if withMembers {
		ids := make([]int64, len(groups))
		for i, g := range groups {
			ids[i] = g.ID
		}
		var err error
		if members, err = s.groups.store.SCIMGroupMembers(ctx, ids); err != nil {
			return nil, err
		}
	}
	out := make([]*SCIMGroupResource, len(groups))
	for i, g := range groups {
		r := &SCIMGroupResource{
			Schemas: []string{scimSchemaGroup}, ID: g.UUID, ExternalID: g.ExternalID, DisplayName: g.Name,
			Meta: SCIMMeta{ResourceType: "Group", Created: g.CreatedAt.UTC(), LastModified: g.UpdatedAt.UTC(), Location: s.location("Groups", g.UUID)},
		}
		if withMembers {
			list := make([]scimMemberResource, len(members[g.ID]))
			for j, m := range members[g.ID] {
				list[j] = scimMemberResource{Value: m.ID, Display: m.UserName, Type: "User", Ref: s.location("Users", m.ID)}
			}
			r.Members = &list
		}
		out[i] = r
	}
	return out, nil
}

func (s *SCIMService) ListGroups(ctx context.Context, p SCIMPage, withMembers bool) (*SCIMList, error) {
	terms, err := parseSCIMFilter(p.Filter, scimGroupURN, scimGroupFilterFields)
	if err != nil {
		return nil, err
	}
	q := p.query(terms)
	groups, total, err := s.groups.store.ListSCIMGroups(ctx, q)
	if err != nil {
		return nil, err
	}
	out, err := s.groupResources(ctx, groups, withMembers)
	if err != nil {
		return nil, err
	}
	return newSCIMList(out, total, q.Offset+1), nil
}

func (s *SCIMService) GetGroup(ctx context.Context, id string, withMembers bool) (*SCIMGroupResource, error) {
	g, err := s.groups.store.GetSCIMGroup(ctx, id)
	if err != nil {
		return nil, scimGroupError(err)
	}
	out, err := s.groupResources(ctx, []model.IDPGroup{*g}, withMembers)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (s *SCIMService) CreateGroup(ctx context.Context, body []byte) (*SCIMGroupResource, error) {
	c, err := decodeSCIMGroup(body)
	if err != nil {
		return nil, err
	}
	if c.Name == nil {
		return nil, scimBad("invalidValue", "displayName is required.")
	}
	id, err := s.groups.store.CreateSCIMGroup(ctx, *c)
	if err != nil {
		return nil, scimGroupError(err)
	}
	return s.GetGroup(ctx, id, true)
}

// ReplaceGroup changes only the attributes the body has, as ReplaceUser does.
func (s *SCIMService) ReplaceGroup(ctx context.Context, id string, body []byte) (*SCIMGroupResource, error) {
	c, err := decodeSCIMGroup(body)
	if err != nil {
		return nil, err
	}
	if err := s.updateGroup(ctx, id, c); err != nil {
		return nil, err
	}
	return s.GetGroup(ctx, id, true)
}

func (s *SCIMService) PatchGroup(ctx context.Context, id string, body []byte) error {
	c, err := decodeSCIMGroupPatch(body)
	if err != nil {
		return err
	}
	return s.updateGroup(ctx, id, c)
}

func (s *SCIMService) updateGroup(ctx context.Context, id string, c *model.SCIMGroupChange) error {
	changes, err := s.groups.store.UpdateSCIMGroup(ctx, id, *c)
	if err != nil {
		return scimGroupError(err)
	}
	s.groups.record(ctx, changes)
	return nil
}

func (s *SCIMService) DeleteGroup(ctx context.Context, id string) error {
	changes, err := s.groups.store.DeleteSCIMGroup(ctx, id)
	if err != nil {
		return scimGroupError(err)
	}
	s.groups.record(ctx, changes)
	return nil
}

func scimGroupError(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errSCIMNoGroup
	case errors.Is(err, store.ErrSCIMGroupExists):
		return scimUniqueness("A group with that displayName or externalId already exists.")
	case errors.Is(err, store.ErrSCIMMemberUnknown):
		return scimBad("invalidValue", "A member isn't a user that was provisioned here.")
	}
	return err
}

func decodeSCIMGroup(body []byte) (*model.SCIMGroupChange, error) {
	c := &model.SCIMGroupChange{}
	return c, setSCIMGroupAll(c, model.SCIMMembersReplace, body)
}

func decodeSCIMGroupPatch(body []byte) (*model.SCIMGroupChange, error) {
	p, err := decodeSCIMPatch(body)
	if err != nil {
		return nil, err
	}
	c := &model.SCIMGroupChange{}
	for _, op := range p.Operations {
		var err error
		switch kind := strings.ToLower(op.Op); kind {
		case "add", "replace":
			if strings.TrimSpace(op.Path) == "" {
				err = setSCIMGroupAll(c, kind, op.Value)
			} else {
				err = setSCIMGroup(c, kind, op.Path, op.Value)
			}
		case "remove":
			err = removeSCIMGroup(c, op.Path, op.Value)
		default:
			err = scimBad("invalidSyntax", "op must be add, replace or remove.")
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func setSCIMGroupAll(c *model.SCIMGroupChange, op string, raw json.RawMessage) error {
	var attrs map[string]json.RawMessage
	if json.Unmarshal(raw, &attrs) != nil || attrs == nil {
		return scimBad("invalidSyntax", "The group must be a JSON object.")
	}
	// Sorted, so a request that names one attribute twice always means the same.
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if err := setSCIMGroup(c, op, name, attrs[name]); err != nil {
			return err
		}
	}
	return nil
}

// setSCIMGroup ignores attributes Cloudzilla has no use for. The id that Okta sends with a rename is one.
func setSCIMGroup(c *model.SCIMGroupChange, op, path string, raw json.RawMessage) error {
	switch path = scimPath(path, scimGroupURN); path {
	case "displayname":
		name, err := scimText("displayName", raw)
		if err != nil {
			return err
		}
		if name == "" {
			return scimBad("invalidValue", "displayName is required.")
		}
		c.Name = &name
	case "externalid":
		id, err := scimText("externalId", raw)
		if err != nil {
			return err
		}
		c.ExternalID = &id
	case "members":
		ids, err := scimMemberIDs(raw)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(ids, func(id string) bool { return !scimUUID.MatchString(id) }) {
			return scimGroupError(store.ErrSCIMMemberUnknown)
		}
		c.Members = append(c.Members, model.SCIMMemberOp{Op: op, IDs: ids})
	}
	return nil
}

func removeSCIMGroup(c *model.SCIMGroupChange, path string, raw json.RawMessage) error {
	path = scimPath(path, scimGroupURN)
	op := model.SCIMMemberOp{Op: model.SCIMMembersRemove}
	if m := scimMemberPath.FindStringSubmatch(path); m != nil {
		op.IDs = []string{m[1]}
	} else if path == "externalid" {
		c.ExternalID = new(string)
		return nil
	} else if path == "displayname" {
		return scimBad("mutability", "displayName is required.")
	} else if path != "members" {
		// Not ignored: whoever the request meant to take out would keep access.
		return scimBad("invalidPath", "A member is removed with the path members, or members[value eq \"id\"].")
	} else if raw = bytes.TrimSpace(raw); len(raw) == 0 || string(raw) == "null" {
		op.All = true
	} else {
		ids, err := scimMemberIDs(raw)
		if err != nil {
			return err
		}
		op.IDs = ids
	}
	// An unknown member is out already.
	op.IDs = slices.DeleteFunc(op.IDs, func(id string) bool { return !scimUUID.MatchString(id) })
	c.Members = append(c.Members, op)
	return nil
}

func scimMemberIDs(raw json.RawMessage) ([]string, error) {
	if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '{' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	var members []struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &members) != nil {
		return nil, scimBad("invalidValue", "members must be a list of objects with a value.")
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = strings.ToLower(strings.TrimSpace(m.Value))
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
