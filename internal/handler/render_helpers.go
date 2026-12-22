package handler

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// bodyRenderer returns the renderer for repo's issue, pull request, discussion and comment bodies, which links mentions
// and #N. bodies is everything the caller will pass it, so a page looks its numbers up once; the lookup is capped, so
// the most important body goes first.
func (h *Handler) bodyRenderer(r *http.Request, repo *model.Repository, bodies ...string) func(string) string {
	kinds, err := h.Services.Project.RefKinds(r.Context(), repo.ID, viewerOf(r), bodies...)
	if err != nil {
		slog.Warn("issue reference lookup failed; #N renders as plain text", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
	base := "/" + repo.OwnerName + "/" + repo.Name
	return func(body string) string {
		return h.renderMentionsHTML(r, markdown.RenderWithRefs(r.Context(), body, base, kinds))
	}
}

func commentBodies(comments []model.Comment) []string {
	out := make([]string, len(comments))
	for i, c := range comments {
		out[i] = c.Body
	}
	return out
}

// renderMentionsHTML links the @username and @org/team mentions in already-rendered, trusted HTML. A team links only
// when the viewer can see it; otherwise the token renders as before teams, a user link followed by "/team".
func (h *Handler) renderMentionsHTML(r *http.Request, html string) string {
	viewer := viewerOf(r)
	resolved := map[service.TeamMention]string{}
	return renderMentions(html, func(m service.TeamMention) string {
		if viewer == nil {
			return ""
		}
		href, ok := resolved[m]
		if !ok {
			if org, t, err := h.Services.Team.ResolveMention(r.Context(), m, *viewer); err == nil {
				href = "/orgs/" + org.Name + "/teams/" + t.Slug
			}
			resolved[m] = href
		}
		return href
	})
}

// renderMentions does the linking; teamHref returns a team's page, or "" for a team the viewer can't see.
func renderMentions(html string, teamHref func(service.TeamMention) string) string {
	return service.MentionRegex.ReplaceAllStringFunc(html, func(match string) string {
		user, team, isTeam := strings.Cut(match[1:], "/")
		if isTeam {
			if href := teamHref(service.TeamMention{Org: user, Slug: strings.ToLower(team)}); href != "" {
				return `<a href="` + href + `" class="mention">` + match + `</a>`
			}
		}
		link := `<a href="/` + user + `" class="mention">@` + user + `</a>`
		if isTeam {
			return link + "/" + team
		}
		return link
	})
}

// gistLanguage names the first file's language for the list chip; "" when its extension isn't one it knows.
func gistLanguage(filenames []string) string {
	if len(filenames) == 0 {
		return ""
	}
	return gistLanguages[strings.ToLower(filepath.Ext(filenames[0]))]
}

var gistLanguages = map[string]string{
	".css": "CSS", ".sh": "Bash", ".bash": "Bash", ".sql": "SQL", ".py": "Python", ".js": "JavaScript",
	".ts": "TypeScript", ".go": "Go", ".md": "Markdown", ".rb": "Ruby", ".rs": "Rust", ".json": "JSON",
	".yaml": "YAML", ".yml": "YAML", ".html": "HTML", ".htm": "HTML",
}

func firstFile(filenames []string) string {
	if len(filenames) == 0 {
		return ""
	}
	return filenames[0]
}
