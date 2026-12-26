package service

import (
	"encoding/json"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// parseSCIMFilter reads `attr eq "value"` terms joined by `and`, all that Entra and Okta send, for the attributes in
// allowed: the lower-case name, and the one the store knows it by.
func parseSCIMFilter(filter, urn string, allowed map[string]string) ([]model.SCIMTerm, error) {
	rest := strings.TrimSpace(filter)
	if rest == "" {
		return nil, nil
	}
	bad := func() ([]model.SCIMTerm, error) {
		return nil, scimBad("invalidFilter", "Only eq and and are supported, on id, userName, externalId, displayName and members.")
	}
	var terms []model.SCIMTerm
	for {
		var attr, op string
		attr, rest = scimWord(rest)
		op, rest = scimWord(rest)
		field, ok := allowed[scimPath(attr, urn)]
		if !ok || !strings.EqualFold(op, "eq") || rest == "" {
			return bad()
		}
		var value string
		if rest[0] == '"' {
			dec := json.NewDecoder(strings.NewReader(rest))
			if dec.Decode(&value) != nil {
				return bad()
			}
			rest = strings.TrimSpace(rest[dec.InputOffset():])
		} else {
			value, rest = scimWord(rest)
		}
		if strings.ContainsRune(value, 0) {
			return bad()
		}
		terms = append(terms, model.SCIMTerm{Field: field, Value: value})
		if rest == "" {
			return terms, nil
		}
		var and string
		if and, rest = scimWord(rest); !strings.EqualFold(and, "and") {
			return bad()
		}
	}
}

func scimWord(s string) (word, rest string) {
	word, rest, _ = strings.Cut(strings.TrimSpace(s), " ")
	return word, strings.TrimSpace(rest)
}
