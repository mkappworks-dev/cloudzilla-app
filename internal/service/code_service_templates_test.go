package service

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	gitobj "github.com/go-git/go-git/v5/plumbing/object"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// templateRepo commits files to master of acme/app and returns a CodeService reading it.
func templateRepo(t *testing.T, files map[string]string) *CodeService {
	t.Helper()
	root := t.TempDir()
	bareDir := filepath.Join(root, "acme", "app.git")
	if err := os.MkdirAll(filepath.Dir(bareDir), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.InitBareRepo(t, bareDir)

	workDir := t.TempDir()
	work, err := gogit.PlainInit(workDir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(workDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	sig := &gitobj.Signature{Name: "T", Email: "t@example.com", When: time.Unix(0, 0).UTC()}
	if _, err := wt.Commit("templates", &gogit.CommitOptions{Author: sig, Committer: sig, AllowEmptyCommits: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := work.CreateRemote(&gitconfig.RemoteConfig{Name: "bare", URLs: []string{bareDir}}); err != nil {
		t.Fatal(err)
	}
	if err := work.Push(&gogit.PushOptions{RemoteName: "bare", RefSpecs: []gitconfig.RefSpec{"refs/heads/master:refs/heads/master"}}); err != nil {
		t.Fatal(err)
	}
	return NewCodeService(czconfig.GitConfig{ReposRoot: root})
}

func TestGetIssueTemplates_ParsesFrontMatter(t *testing.T) {
	svc := templateRepo(t, map[string]string{
		".github/ISSUE_TEMPLATE/bug_report.md": "---\n" +
			"name: Bug report\n" +
			"about: Something is broken\n" +
			"title: \"[BUG] \"\n" +
			"labels: bug, needs-triage\n" +
			"assignees:\n  - alice\n  - bob\n" +
			"---\n" +
			"## Steps\n",
		".github/ISSUE_TEMPLATE/feature-request.md": "Describe the feature.\n",
		".github/ISSUE_TEMPLATE/config.yml":         "blank_issues_enabled: false\n",
		".github/ISSUE_TEMPLATE/form.yml":           "name: Form\nbody: []\n",
	})
	got, err := svc.GetIssueTemplates(context.Background(), "acme", "app", "master")
	if err != nil {
		t.Fatal(err)
	}
	want := []IssueTemplate{
		{Slug: "bug_report", Name: "Bug report", About: "Something is broken", Title: "[BUG] ",
			Labels: []string{"bug", "needs-triage"}, Assignees: []string{"alice", "bob"}, Body: "## Steps\n"},
		{Slug: "feature-request", Name: "feature request", Body: "Describe the feature.\n"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("templates:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseIssueTemplate(t *testing.T) {
	tests := []struct {
		name, file, content string
		want                IssueTemplate
	}{
		{
			name: "labels as a list, CRLF line endings", file: "a.md",
			content: "---\r\nname: A\r\nlabels: [x, \"y z\"]\r\nassignees: carol\r\n---\r\nbody\r\n",
			want:    IssueTemplate{Name: "A", Labels: []string{"x", "y z"}, Assignees: []string{"carol"}, Body: "body\r\n"},
		},
		{
			name: "no front matter keeps the file name", file: "plain_one.md",
			content: "---- not front matter\n",
			want:    IssueTemplate{Name: "plain one", Body: "---- not front matter\n"},
		},
		{
			name: "unclosed front matter is body", file: "u.md",
			content: "---\nname: U\nbody text\n",
			want:    IssueTemplate{Name: "u", Body: "---\nname: U\nbody text\n"},
		},
		{
			name: "invalid YAML is body", file: "bad.md",
			content: "---\nname: [unterminated\n---\nrest\n",
			want:    IssueTemplate{Name: "bad", Body: "---\nname: [unterminated\n---\nrest\n"},
		},
		{
			name: "a horizontal rule later in the body is not front matter", file: "hr.md",
			content: "intro\n---\nmore\n",
			want:    IssueTemplate{Name: "hr", Body: "intro\n---\nmore\n"},
		},
		{
			name: "empty label entries dropped", file: "e.md",
			content: "---\nlabels: \"bug, , docs,\"\n---\n",
			want:    IssueTemplate{Name: "e", Labels: []string{"bug", "docs"}, Body: ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseIssueTemplate(tt.file, tt.content)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestGetIssueTemplates_SingleFileFallbackParsesFrontMatter(t *testing.T) {
	svc := templateRepo(t, map[string]string{
		".github/issue_template.md": "---\nabout: Use this\nlabels: triage\n---\nHello\n",
	})
	got, err := svc.GetIssueTemplates(context.Background(), "acme", "app", "master")
	if err != nil {
		t.Fatal(err)
	}
	want := []IssueTemplate{{Slug: "issue", Name: "Issue", About: "Use this", Labels: []string{"triage"}, Body: "Hello\n"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestGetPRTemplate_Locations(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"lowercase in .github", map[string]string{".github/pull_request_template.md": "gh lower"}, "gh lower"},
		{"uppercase in .github", map[string]string{".github/PULL_REQUEST_TEMPLATE.md": "gh upper"}, "gh upper"},
		{"repo root", map[string]string{"Pull_Request_Template.md": "root"}, "root"},
		{"docs", map[string]string{"docs/pull_request_template.md": "docs"}, "docs"},
		{"gitea", map[string]string{".gitea/PULL_REQUEST_TEMPLATE.md": "gitea"}, "gitea"},
		{"forgejo", map[string]string{".forgejo/pull_request_template.md": "forgejo"}, "forgejo"},
		{".github wins over the root", map[string]string{"pull_request_template.md": "root", ".github/pull_request_template.md": "gh"}, "gh"},
		{"a directory of templates is not a template", map[string]string{".github/PULL_REQUEST_TEMPLATE/a.md": "dir"}, ""},
		{"none", map[string]string{"README.md": "x"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := templateRepo(t, tt.files).GetPRTemplate(context.Background(), "acme", "app", "master")
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("GetPRTemplate = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGetIssueTemplateConfig(t *testing.T) {
	defaults := IssueTemplateConfig{BlankIssuesEnabled: true}
	tests := []struct {
		name  string
		files map[string]string
		want  IssueTemplateConfig
	}{
		{"no file", map[string]string{"README.md": "x"}, defaults},
		{"no .github", map[string]string{"a.txt": "x"}, defaults},
		{
			"blank off and links, any-case name",
			map[string]string{".github/issue_template/Config.YML": "blank_issues_enabled: false\n" +
				"contact_links:\n" +
				"  - name: Community chat\n    url: https://chat.example.test/\n    about: Ask the maintainers.\n" +
				"  - name: Bad scheme\n    url: javascript:alert(1)\n    about: x\n" +
				"  - name: ''\n    url: https://nameless.example.test/\n" +
				"  - name: Plain http\n    url: http://docs.example.test/help\n"},
			IssueTemplateConfig{BlankIssuesEnabled: false, ContactLinks: []IssueContactLink{
				{Name: "Community chat", URL: "https://chat.example.test/", About: "Ask the maintainers."},
				{Name: "Plain http", URL: "http://docs.example.test/help"},
			}},
		},
		{"only config.yml is read", map[string]string{".github/ISSUE_TEMPLATE/config.yaml": "blank_issues_enabled: false\n"}, defaults},
		{"malformed", map[string]string{".github/ISSUE_TEMPLATE/config.yml": "blank_issues_enabled: [nope\n"}, defaults},
		{"wrong types", map[string]string{".github/ISSUE_TEMPLATE/config.yml": "blank_issues_enabled: maybe\n"}, defaults},
		{"blank omitted", map[string]string{".github/ISSUE_TEMPLATE/config.yml": "contact_links: []\n"}, defaults},
		{"oversized", map[string]string{".github/ISSUE_TEMPLATE/config.yml": "blank_issues_enabled: false\n#" + strings.Repeat("x", maxIssueTemplateConfigSize)}, defaults},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := templateRepo(t, tt.files)
			got := svc.GetIssueTemplateConfig(context.Background(), "acme", "app", "master")
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("config = %+v, want %+v", got, tt.want)
			}
		})
	}
}
