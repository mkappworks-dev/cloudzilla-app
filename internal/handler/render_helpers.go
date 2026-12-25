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

// bodies is everything the caller will pass the renderer, so a page looks its #N numbers up once; the lookup is capped, so
// the most important body goes first.
func (h *Handler) bodyRenderer(r *http.Request, repo *model.Repository, bodies ...string) bodyRender {
	kinds, err := h.Services.Project.RefKinds(r.Context(), repo.ID, viewerOf(r), bodies...)
	if err != nil {
		slog.Warn("issue reference lookup failed; #N renders as plain text", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
	base := "/" + repo.OwnerName + "/" + repo.Name
	return func(body, importedAuthor string) string {
		return h.linkMentions(r, markdown.RenderWithRefs(r.Context(), body, base, kinds), importedAuthor)
	}
}

type bodyRender func(body, importedAuthor string) string

// linkMentions leaves imported text alone: its @alice is someone at the source, not the local alice.
func (h *Handler) linkMentions(r *http.Request, html, importedAuthor string) string {
	if importedAuthor != "" {
		return html
	}
	return h.renderMentionsHTML(r, html)
}

func commentBodies(comments []model.Comment) []string {
	out := make([]string, len(comments))
	for i, c := range comments {
		out[i] = c.Body
	}
	return out
}

// html must be already-rendered, trusted HTML.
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
