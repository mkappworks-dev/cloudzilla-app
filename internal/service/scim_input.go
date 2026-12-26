package service

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// SCIMError is a refusal in the protocol's terms: Type is one of RFC 7644's scimType keywords, or empty.
type SCIMError struct {
	Status int
	Type   string
	Detail string
}

func (e *SCIMError) Error() string { return e.Detail }

func scimBad(scimType, format string, args ...any) error {
	return &SCIMError{Status: http.StatusBadRequest, Type: scimType, Detail: fmt.Sprintf(format, args...)}
}

func scimUniqueness(format string, args ...any) error {
	return &SCIMError{Status: http.StatusConflict, Type: "uniqueness", Detail: fmt.Sprintf(format, args...)}
}

const maxSCIMText = 512

// scimChange holds only what a request sets, so that two requests for one person don't undo each other.
type scimChange struct {
	userName, externalID, email       *string
	display, formatted, given, family *string
	active                            *bool
}

var (
	scimEmailPath   = regexp.MustCompile(`^emails\[\s*(type|primary)\s+eq\s+"?([a-z]+)"?\s*\](\.value)?$`)
	scimUserURN     = strings.ToLower(scimSchemaUser) + ":"
	scimUserStrings = map[string]func(*scimChange) **string{
		"username":        func(c *scimChange) **string { return &c.userName },
		"externalid":      func(c *scimChange) **string { return &c.externalID },
		"displayname":     func(c *scimChange) **string { return &c.display },
		"name.formatted":  func(c *scimChange) **string { return &c.formatted },
		"name.givenname":  func(c *scimChange) **string { return &c.given },
		"name.familyname": func(c *scimChange) **string { return &c.family },
	}
)

func scimPath(path, urn string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(path)), urn)
}

// set ignores attributes Cloudzilla has no use for, password among them.
func (c *scimChange) set(path string, raw json.RawMessage) error {
	path = scimPath(path, scimUserURN)
	if field, ok := scimUserStrings[path]; ok {
		v, err := scimText(path, raw)
		if err != nil {
			return err
		}
		*field(c) = &v
		return nil
	}
	switch path {
	case "active":
		v, err := scimBool(raw)
		if err != nil {
			return err
		}
		c.active = &v
	case "name":
		return c.setAll("name.", raw)
	case "emails", "emails.value":
		return c.setEmails(raw)
	default:
		m := scimEmailPath.FindStringSubmatch(path)
		if m == nil || (m[1] == "type" && m[2] != "work") || (m[1] == "primary" && m[2] != "true") {
			return nil
		}
		return c.setEmails(raw)
	}
	return nil
}

func (c *scimChange) setAll(prefix string, raw json.RawMessage) error {
	var attrs map[string]json.RawMessage
	if json.Unmarshal(raw, &attrs) != nil {
		return scimBad("invalidValue", "%s must be an object.", cmp.Or(strings.TrimSuffix(prefix, "."), "The value"))
	}
	var first error
	// Sorted, so a request that names one attribute twice always means the same.
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		if err := c.set(prefix+k, attrs[k]); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (c *scimChange) clear(path string) {
	if field, ok := scimUserStrings[scimPath(path, scimUserURN)]; ok {
		*field(c) = new(string)
	}
}

func (c *scimChange) setEmails(raw json.RawMessage) error {
	type email struct {
		Value   *string         `json:"value"`
		Type    string          `json:"type"`
		Primary json.RawMessage `json:"primary"`
	}
	var all []email
	if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '{' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	if len(raw) > 0 && raw[0] == '"' {
		v, err := scimText("emails", raw)
		if err != nil {
			return err
		}
		c.email = &v
		return nil
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return scimBad("invalidValue", "emails must be a list of addresses.")
	}
	var chosen string
	for _, e := range all {
		if e.Value == nil {
			continue
		}
		v, err := scimCleanText("emails", *e.Value)
		if err != nil {
			return err
		}
		primary, _ := scimBool(e.Primary)
		if chosen == "" || primary {
			chosen = v
		}
		if primary {
			break
		}
	}
	if chosen != "" {
		c.email = &chosen
	}
	return nil
}

// scimText also reads the [{"value": …}] that Entra sends for a plain attribute in its older dialect.
func scimText(name string, raw json.RawMessage) (string, error) {
	raw = scimUnwrap(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var n json.Number
		if json.Unmarshal(raw, &n) != nil {
			return "", scimBad("invalidValue", "%s must be a string.", name)
		}
		s = n.String()
	}
	return scimCleanText(name, s)
}

func scimCleanText(name, s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) > maxSCIMText || strings.ContainsRune(s, 0) {
		return "", scimBad("invalidValue", "%s is too long or holds a character that can't be stored.", name)
	}
	return s, nil
}

// scimBool takes Entra's "True" and "False" as well. Anything else is refused: reading an unknown value as true would
// keep a leaver's access.
func scimBool(raw json.RawMessage) (bool, error) {
	raw = scimUnwrap(raw)
	var b bool
	if string(raw) != "null" && json.Unmarshal(raw, &b) == nil {
		return b, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}
	return false, scimBad("invalidValue", "active must be true or false.")
}

func scimUnwrap(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return raw
	}
	var list []struct {
		Value json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &list) == nil && len(list) == 1 && len(list[0].Value) > 0 {
		return bytes.TrimSpace(list[0].Value)
	}
	return raw
}

func (c *scimChange) apply(p model.SCIMProfile) model.SCIMProfile {
	old := p.Name
	for _, f := range []struct {
		from *string
		to   *string
	}{
		{c.userName, &p.UserName}, {c.externalID, &p.ExternalID}, {c.email, &p.Email},
		{c.display, &p.Name.Display}, {c.formatted, &p.Name.Formatted}, {c.given, &p.Name.Given}, {c.family, &p.Name.Family},
	} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if c.active != nil {
		p.Active = *c.active
	}
	if (c.given != nil || c.family != nil) && c.formatted == nil && p.Name.Formatted != "" {
		p.Name.Formatted = strings.TrimSpace(p.Name.Given + " " + p.Name.Family)
	}
	// Okta sends displayName on create and leaves it out of every PUT, so one made of the other parts follows them.
	if c.display == nil && old.Display != "" {
		switch old.Display {
		case old.Formatted:
			p.Name.Display = p.Name.Formatted
		case strings.TrimSpace(old.Given + " " + old.Family):
			p.Name.Display = strings.TrimSpace(p.Name.Given + " " + p.Name.Family)
		}
	}
	return p
}

// decodeSCIMUser returns what it could read next to an error, as decodeSCIMUserPatch does.
func decodeSCIMUser(body []byte) (*scimChange, error) {
	c := &scimChange{}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return c, scimBad("invalidSyntax", "The body is not a JSON object.")
	}
	if err := c.setAll("", body); err != nil {
		return c, err
	}
	if c.userName == nil || *c.userName == "" {
		return c, scimBad("invalidValue", "userName is required.")
	}
	return c, nil
}
