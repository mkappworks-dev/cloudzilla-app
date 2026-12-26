package service

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseSettingsFile_RefusesWithTheLineAndTheField(t *testing.T) {
	many := func(n int, item string) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = fmt.Sprintf(item, i)
		}
		return strings.Join(parts, ",")
	}
	for name, tc := range map[string]struct{ file, want string }{
		"empty":              {" \n", "The file is empty."},
		"broken":             {"{\n  \"version\": 1\n  \"labels\": []\n}", "Line 3: the JSON is broken"},
		"cut short":          {"{\"version\": 1,\n\"labels\": [", "Line 2: the JSON is broken"},
		"trailing data":      {"{\"version\": 1}\n{}", "Line 2: the JSON is broken"},
		"not an object":      {`[]`, "Line 1: the file must be a JSON object"},
		"no version":         {`{"labels": []}`, "version is required"},
		"newer version":      {`{"version": 2}`, "version must be 1"},
		"unknown section":    {"{\"version\": 1,\n\"webhooks\": []}", `Line 2: "webhooks" is not a setting this file can hold`},
		"unknown field":      {"{\"version\": 1, \"branch_rules\": [\n{\"pattern\": \"main\",\n\"require_signed_commit\": true}]}", "Line 3: branch_rules[0].require_signed_commit is not a known field"},
		"other letter case":  {`{"version": 1, "features": {"Issues": true}}`, "features.Issues is not a known field"},
		"wrong type":         {`{"version": 1, "features": {"issues": "yes"}}`, "features.issues must be true or false"},
		"null":               {`{"version": 1, "branch_rules": [{"pattern": "main", "restrict_pushes": null}]}`, "branch_rules[0].restrict_pushes must be true or false"},
		"fraction":           {`{"version": 1, "branch_rules": [{"pattern": "main", "require_review_count": 1.5}]}`, "branch_rules[0].require_review_count must be a whole number"},
		"list entry":         {`{"version": 1, "branch_rules": [{"pattern": "main", "push_allowlist": [" "]}]}`, "branch_rules[0].push_allowlist[0] must not be empty"},
		"NUL":                {`{"version": 1, "labels": [{"name": "a\u0000b"}]}`, "labels[0].name has a character that can't be stored"},
		"no pattern":         {`{"version": 1, "branch_rules": [{}]}`, "branch_rules[0].pattern is required"},
		"repeated pattern":   {`{"version": 1, "branch_rules": [{"pattern": "main"}, {"pattern": " main "}]}`, `branch_rules[1].pattern: "main" is in the file twice`},
		"repeated label":     {`{"version": 1, "labels": [{"name": "bug"}, {"name": "bug"}]}`, `labels[1].name: "bug" is in the file twice`},
		"environment case":   {`{"version": 1, "environments": [{"name": "Prod"}, {"name": "prod"}]}`, "is in the file twice"},
		"repeated key":       {"{\"version\": 1, \"branch_rules\": [{\"pattern\": \"main\",\n\"restrict_pushes\": true, \"restrict_pushes\": false}]}", `Line 2: "restrict_pushes" is given twice`},
		"repeated section":   {`{"version": 1, "labels": [], "labels": []}`, `"labels" is given twice`},
		"too many labels":    {`{"version": 1, "labels": [` + many(1001, `{"name": "l%d"}`) + `]}`, "a file can have 1000 labels"},
		"too many rules":     {`{"version": 1, "branch_rules": [` + many(201, `{"pattern": "b%d"}`) + `]}`, "a file can have 200 branch rules"},
		"too many envs":      {`{"version": 1, "environments": [` + many(51, `{"name": "e%d"}`) + `]}`, "a file can have 50 environments"},
		"too large":          {`{"version": 1}` + strings.Repeat(" ", MaxSettingsFileBytes), "larger than 1 MB"},
		"not UTF-8":          {"{\"version\": 1, \"labels\": [{\"name\": \"\xff\"}]}", "not UTF-8"},
		"section not a list": {`{"version": 1, "labels": {}}`, "labels must be a list"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseSettingsFile([]byte(tc.file))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParseSettingsFile_NamesDifferingInCaseAreTwoLabels(t *testing.T) {
	f, err := parseSettingsFile([]byte("\ufeff" + `{"version": 1, "labels": [{"name": "bug"}, {"name": "Bug"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.labels.items) != 2 || f.branchRules != nil {
		t.Errorf("parsed = %+v", f)
	}
}
