package handler

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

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
				return `<a href="` + href + `" class="text-blue-600 hover:underline">` + match + `</a>`
			}
		}
		link := `<a href="/` + user + `" class="text-blue-600 hover:underline">@` + user + `</a>`
		if isTeam {
			return link + "/" + team
		}
		return link
	})
}

func gistLanguage(filenames []string) (label string, variant components.BadgeVariant) {
	if len(filenames) == 0 {
		return "", ""
	}
	ext := strings.ToLower(filepath.Ext(filenames[0]))
	switch ext {
	case ".css":
		return "CSS", components.BadgeOutline
	case ".sh", ".bash":
		return "Bash", components.BadgeSuccess
	case ".sql":
		return "SQL", components.BadgeWarning
	case ".py":
		return "Python", components.BadgeMerged
	case ".js":
		return "JavaScript", components.BadgeWarning
	case ".ts":
		return "TypeScript", components.BadgeOutline
	case ".go":
		return "Go", components.BadgeOutline
	case ".md":
		return "Markdown", components.BadgeSecondary
	case ".rb":
		return "Ruby", components.BadgeMerged
	case ".rs":
		return "Rust", components.BadgeWarning
	case ".json":
		return "JSON", components.BadgeSecondary
	case ".yaml", ".yml":
		return "YAML", components.BadgeSecondary
	case ".html", ".htm":
		return "HTML", components.BadgeWarning
	default:
		return "", ""
	}
}
