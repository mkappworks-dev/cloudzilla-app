package service

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"go.yaml.in/yaml/v3"
)

var reSlugDisallowed = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// IssueTemplate is one Markdown issue template, with its GitHub-style front matter parsed out of Body.
type IssueTemplate struct {
	Slug  string // URL-safe key: filename without .md extension
	Name  string // front matter name, else the filename with dashes and underscores as spaces
	About string
	// Title, Labels (names) and Assignees (usernames) prefill the new-issue form.
	Title     string
	Labels    []string
	Assignees []string
	Body      string
}

// prTemplateDirs are searched in order, the way GitHub, Gitea and Forgejo look; "" is the repository root.
var prTemplateDirs = []string{".github", "", "docs", ".gitea", ".forgejo"}

// templateName converts a filename to a display name.
// "bug_report.md" → "bug report", "feature-request.md" → "feature request"
func templateName(filename string) string {
	name := strings.TrimSuffix(filename, ".md")
	if name == filename {
		return name // no .md suffix — return as-is
	}
	name = strings.ReplaceAll(name, "-", " ")
	name = strings.ReplaceAll(name, "_", " ")
	return name
}

// GetIssueTemplates reads .github/ISSUE_TEMPLATE/*.md from the default branch, falling back to
// .github/ISSUE_TEMPLATE.md; both names match in any case. YAML issue forms are not read. Returns nil
// (not an error) if no templates exist.
func (s *CodeService) GetIssueTemplates(ctx context.Context, owner, repoName, defaultBranch string) ([]IssueTemplate, error) {
	tree, err := s.defaultTree(ctx, owner, repoName, defaultBranch)
	if err != nil {
		return nil, err
	}
	github := subtreeFold(tree, ".github")
	if github == nil {
		return nil, nil
	}

	if dir := subtreeFold(github, "ISSUE_TEMPLATE"); dir != nil {
		var templates []IssueTemplate
		for i := range dir.Entries {
			entry := &dir.Entries[i]
			if !isRegularFile(entry) || !strings.HasSuffix(strings.ToLower(entry.Name), ".md") {
				continue
			}
			body, ok := entryContents(dir, entry)
			if !ok {
				continue
			}
			t := parseIssueTemplate(entry.Name, body)
			t.Slug = strings.Trim(reSlugDisallowed.ReplaceAllString(entry.Name[:len(entry.Name)-len(".md")], "-"), "-")
			templates = append(templates, t)
		}
		if len(templates) > 0 {
			return templates, nil
		}
	}

	if entry := fileFold(github, "ISSUE_TEMPLATE.md"); entry != nil {
		body, ok := entryContents(github, entry)
		if !ok {
			return nil, nil
		}
		t := parseIssueTemplate("Issue.md", body)
		t.Slug = "issue"
		return []IssueTemplate{t}, nil
	}
	return nil, nil
}

// IssueTemplateConfig is .github/ISSUE_TEMPLATE/config.yml: whether the chooser offers a blank issue, and links to
// other places to ask.
type IssueTemplateConfig struct {
	BlankIssuesEnabled bool
	ContactLinks       []IssueContactLink
}

type IssueContactLink struct {
	Name, URL, About string
}

// maxIssueTemplateConfigSize caps what is read; a larger file reads as the defaults.
const maxIssueTemplateConfigSize = 64 << 10

// GetIssueTemplateConfig reads config.yml, in any case, beside the issue templates. A missing, oversized or
// malformed file reads as the defaults: blank issues on, no links. A link without a name or an http(s) URL is dropped.
func (s *CodeService) GetIssueTemplateConfig(ctx context.Context, owner, repoName, defaultBranch string) IssueTemplateConfig {
	defaults := IssueTemplateConfig{BlankIssuesEnabled: true}
	tree, err := s.defaultTree(ctx, owner, repoName, defaultBranch)
	if err != nil {
		return defaults
	}
	github := subtreeFold(tree, ".github")
	if github == nil {
		return defaults
	}
	dir := subtreeFold(github, "ISSUE_TEMPLATE")
	if dir == nil {
		return defaults
	}
	entry := fileFold(dir, "config.yml")
	if entry == nil {
		return defaults
	}
	f, err := dir.TreeEntryFile(entry)
	if err != nil || f.Size > maxIssueTemplateConfigSize {
		return defaults
	}
	body, err := f.Contents()
	if err != nil {
		return defaults
	}
	var raw struct {
		BlankIssuesEnabled *bool `yaml:"blank_issues_enabled"`
		ContactLinks       []struct {
			Name  string `yaml:"name"`
			URL   string `yaml:"url"`
			About string `yaml:"about"`
		} `yaml:"contact_links"`
	}
	if err := yaml.Unmarshal([]byte(body), &raw); err != nil {
		return defaults
	}
	cfg := defaults
	if raw.BlankIssuesEnabled != nil {
		cfg.BlankIssuesEnabled = *raw.BlankIssuesEnabled
	}
	for _, l := range raw.ContactLinks {
		name, link := strings.TrimSpace(l.Name), strings.TrimSpace(l.URL)
		u, err := url.Parse(link)
		if name == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		cfg.ContactLinks = append(cfg.ContactLinks, IssueContactLink{Name: name, URL: link, About: strings.TrimSpace(l.About)})
	}
	return cfg
}

// GetPRTemplate reads pull_request_template.md, in any case, from the first of prTemplateDirs that has
// one on the default branch. Returns "" (not an error) when there is none.
func (s *CodeService) GetPRTemplate(ctx context.Context, owner, repoName, defaultBranch string) (string, error) {
	tree, err := s.defaultTree(ctx, owner, repoName, defaultBranch)
	if err != nil {
		return "", err
	}
	for _, d := range prTemplateDirs {
		dir := tree
		if d != "" {
			if dir = subtreeFold(tree, d); dir == nil {
				continue
			}
		}
		if entry := fileFold(dir, "pull_request_template.md"); entry != nil {
			if body, ok := entryContents(dir, entry); ok {
				return body, nil
			}
		}
	}
	return "", nil
}

func (s *CodeService) defaultTree(ctx context.Context, owner, repoName, defaultBranch string) (*object.Tree, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	commit, _, err := resolveRef(repo, defaultBranch)
	if err != nil {
		return nil, err
	}
	return commit.Tree()
}

func isRegularFile(e *object.TreeEntry) bool {
	return e.Mode == filemode.Regular || e.Mode == filemode.Executable
}

// fileFold finds a regular file in tree by case-insensitive name.
func fileFold(tree *object.Tree, name string) *object.TreeEntry {
	for i := range tree.Entries {
		if e := &tree.Entries[i]; isRegularFile(e) && strings.EqualFold(e.Name, name) {
			return e
		}
	}
	return nil
}

// subtreeFold finds a directory in tree by case-insensitive name.
func subtreeFold(tree *object.Tree, name string) *object.Tree {
	for i := range tree.Entries {
		if e := &tree.Entries[i]; e.Mode == filemode.Dir && strings.EqualFold(e.Name, name) {
			sub, err := tree.Tree(e.Name)
			if err != nil {
				return nil
			}
			return sub
		}
	}
	return nil
}

func entryContents(tree *object.Tree, e *object.TreeEntry) (string, bool) {
	f, err := tree.TreeEntryFile(e)
	if err != nil {
		return "", false
	}
	body, err := f.Contents()
	return body, err == nil
}

// issueTemplateMeta is GitHub's issue template front matter.
type issueTemplateMeta struct {
	Name      string     `yaml:"name"`
	About     string     `yaml:"about"`
	Title     string     `yaml:"title"`
	Labels    stringList `yaml:"labels"`
	Assignees stringList `yaml:"assignees"`
}

// stringList accepts GitHub's two spellings: a YAML list, or one comma-separated string.
type stringList []string

func (l *stringList) UnmarshalYAML(n *yaml.Node) error {
	var raw []string
	if n.Kind == yaml.ScalarNode {
		raw = strings.Split(n.Value, ",")
	} else if err := n.Decode(&raw); err != nil {
		return err
	}
	*l = nil
	for _, v := range raw {
		if v = strings.TrimSpace(v); v != "" {
			*l = append(*l, v)
		}
	}
	return nil
}

// parseIssueTemplate splits front matter off content. Front matter that is unclosed or not valid YAML is
// left in Body, so a template is never silently cut short.
func parseIssueTemplate(filename, content string) IssueTemplate {
	t := IssueTemplate{Name: templateName(filename), Body: content}
	meta, body, ok := splitFrontMatter(content)
	if !ok {
		return t
	}
	var m issueTemplateMeta
	if err := yaml.Unmarshal([]byte(meta), &m); err != nil {
		return t
	}
	if m.Name = strings.TrimSpace(m.Name); m.Name != "" {
		t.Name = m.Name
	}
	t.About = strings.TrimSpace(m.About)
	t.Title = m.Title
	t.Labels = m.Labels
	t.Assignees = m.Assignees
	t.Body = body
	return t
}

// splitFrontMatter returns the text between a leading "---" line and the next "---" line, and what follows it.
func splitFrontMatter(content string) (meta, body string, ok bool) {
	first, rest, found := strings.Cut(content, "\n")
	if !found || strings.TrimRight(first, " \t\r") != "---" {
		return "", "", false
	}
	for off := 0; off < len(rest); {
		line, after, more := strings.Cut(rest[off:], "\n")
		if strings.TrimRight(line, " \t\r") == "---" {
			if !more {
				after = ""
			}
			return rest[:off], after, true
		}
		if !more {
			break
		}
		off = len(rest) - len(after)
	}
	return "", "", false
}
