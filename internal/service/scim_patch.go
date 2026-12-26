package service

import (
	"encoding/json"
	"strings"
)

type scimPatch struct {
	Operations []struct {
		Op    string          `json:"op"`
		Path  string          `json:"path"`
		Value json.RawMessage `json:"value"`
	} `json:"Operations"`
}

func decodeSCIMPatch(body []byte) (*scimPatch, error) {
	var p scimPatch
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, scimBad("invalidSyntax", "The body is not a PatchOp message.")
	}
	if len(p.Operations) == 0 {
		return nil, scimBad("invalidSyntax", "Operations is empty.")
	}
	return &p, nil
}

// decodeSCIMUserPatch reads every operation even after a bad one, so that a request to suspend is seen whatever else is
// wrong with it.
func decodeSCIMUserPatch(body []byte) (*scimChange, error) {
	c := &scimChange{}
	p, err := decodeSCIMPatch(body)
	if err != nil {
		return c, err
	}
	var first error
	for _, op := range p.Operations {
		var err error
		switch strings.ToLower(op.Op) {
		case "add", "replace":
			if strings.TrimSpace(op.Path) == "" {
				err = c.setAll("", op.Value)
			} else {
				err = c.set(op.Path, op.Value)
			}
		case "remove":
			c.clear(op.Path)
		default:
			err = scimBad("invalidSyntax", "op must be add, replace or remove.")
		}
		if first == nil {
			first = err
		}
	}
	if first == nil && c.userName != nil && *c.userName == "" {
		first = scimBad("invalidValue", "userName is required.")
	}
	return c, first
}
