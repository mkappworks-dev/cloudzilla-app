package service

import "github.com/mkappworks-dev/cloudzilla-app/internal/model"

const (
	SCIMSchemaError   = "urn:ietf:params:scim:api:messages:2.0:Error"
	scimSchemaList    = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	scimSchemaUser    = "urn:ietf:params:scim:schemas:core:2.0:User"
	scimSchemaGroup   = "urn:ietf:params:scim:schemas:core:2.0:Group"
	scimSchemaConfig  = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	scimSchemaType    = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	scimSchemaSchema  = "urn:ietf:params:scim:schemas:core:2.0:Schema"
	scimMaxPageSize   = 200
	scimDocumentation = "https://github.com/mkappworks-dev/cloudzilla-app/blob/main/docs/sso.md#scim"
)

type SCIMList struct {
	Schemas      []string `json:"schemas"`
	TotalResults int      `json:"totalResults"`
	StartIndex   int      `json:"startIndex"`
	ItemsPerPage int      `json:"itemsPerPage"`
	Resources    any      `json:"Resources"`
}

func newSCIMList[T any](page []T, total, startIndex int) *SCIMList {
	if page == nil {
		page = []T{}
	}
	return &SCIMList{Schemas: []string{scimSchemaList}, TotalResults: total, StartIndex: startIndex, ItemsPerPage: len(page), Resources: page}
}

func SCIMListOf(all []map[string]any) *SCIMList { return newSCIMList(all, len(all), 1) }

func (s *SCIMService) location(parts ...string) string {
	out := s.BaseURL()
	for _, p := range parts {
		out += "/" + p
	}
	return out
}

func (s *SCIMService) ServiceProviderConfig() map[string]any {
	off := map[string]any{"supported": false}
	return map[string]any{
		"schemas":          []string{scimSchemaConfig},
		"documentationUri": scimDocumentation,
		"patch":            map[string]any{"supported": true},
		"bulk":             map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":           map[string]any{"supported": true, "maxResults": scimMaxPageSize},
		"changePassword":   off,
		"sort":             off,
		"etag":             off,
		"authenticationSchemes": []map[string]any{{
			"type": "oauthbearertoken", "name": "SCIM token", "primary": true,
			"description": "A token beginning with " + model.SCIMTokenPrefix + " that a superadmin creates under Single sign-on.",
		}},
		"meta": map[string]any{"resourceType": "ServiceProviderConfig", "location": s.location("ServiceProviderConfig")},
	}
}

func (s *SCIMService) ResourceTypes() []map[string]any {
	kind := func(name, schema string) map[string]any {
		return map[string]any{
			"schemas": []string{scimSchemaType}, "id": name, "name": name, "endpoint": "/" + name + "s", "schema": schema,
			"meta": map[string]any{"resourceType": "ResourceType", "location": s.location("ResourceTypes", name)},
		}
	}
	return []map[string]any{kind("User", scimSchemaUser), kind("Group", scimSchemaGroup)}
}

type scimAttr struct {
	name, kind, mutability, uniqueness string
	required, multi, exact             bool
	sub                                []scimAttr
}

func (a scimAttr) definition() map[string]any {
	d := map[string]any{
		"name": a.name, "type": a.kind, "multiValued": a.multi, "required": a.required, "caseExact": a.exact,
		"mutability": "readWrite", "returned": "default", "uniqueness": "none",
	}
	if a.mutability != "" {
		d["mutability"] = a.mutability
	}
	if a.uniqueness != "" {
		d["uniqueness"] = a.uniqueness
	}
	if len(a.sub) > 0 {
		d["subAttributes"] = scimAttrDefinitions(a.sub)
	}
	return d
}

func scimAttrDefinitions(attrs []scimAttr) []map[string]any {
	out := make([]map[string]any, len(attrs))
	for i, a := range attrs {
		out[i] = a.definition()
	}
	return out
}

func (s *SCIMService) Schemas() []map[string]any {
	schema := func(id, name string, attrs []scimAttr) map[string]any {
		return map[string]any{
			"schemas": []string{scimSchemaSchema}, "id": id, "name": name, "attributes": scimAttrDefinitions(attrs),
			"meta": map[string]any{"resourceType": "Schema", "location": s.location("Schemas", id)},
		}
	}
	return []map[string]any{
		schema(scimSchemaUser, "User", []scimAttr{
			{name: "userName", kind: "string", required: true, uniqueness: "server"},
			{name: "externalId", kind: "string", exact: true, uniqueness: "server"},
			{name: "displayName", kind: "string"},
			{name: "name", kind: "complex", sub: []scimAttr{
				{name: "formatted", kind: "string"}, {name: "givenName", kind: "string"}, {name: "familyName", kind: "string"},
			}},
			{name: "emails", kind: "complex", multi: true, sub: []scimAttr{
				{name: "value", kind: "string"}, {name: "type", kind: "string"}, {name: "primary", kind: "boolean"},
			}},
			{name: "active", kind: "boolean"},
		}),
		schema(scimSchemaGroup, "Group", []scimAttr{
			{name: "displayName", kind: "string", required: true, uniqueness: "server"},
			{name: "externalId", kind: "string", exact: true, uniqueness: "server"},
			{name: "members", kind: "complex", multi: true, sub: []scimAttr{
				{name: "value", kind: "string", mutability: "immutable"}, {name: "display", kind: "string", mutability: "readOnly"},
			}},
		}),
	}
}
