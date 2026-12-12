package handler

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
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

func gistLanguage(filenames []string) (label, chipClass string) {
	if len(filenames) == 0 {
		return "", ""
	}
	ext := strings.ToLower(filepath.Ext(filenames[0]))
	switch ext {
	case ".css":
		return "CSS", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-primary/15 text-primary border-primary/30 whitespace-nowrap"
	case ".sh", ".bash":
		return "Bash", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-success/15 text-success border-success/30 whitespace-nowrap"
	case ".sql":
		return "SQL", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-warning/15 text-warning border-warning/30 whitespace-nowrap"
	case ".py":
		return "Python", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-[hsl(270_70%_50%/0.15)] text-[hsl(270_60%_50%)] dark:text-[hsl(270_70%_70%)] border-[hsl(270_70%_50%/0.30)] whitespace-nowrap"
	case ".js":
		return "JavaScript", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-warning/15 text-warning border-warning/30 whitespace-nowrap"
	case ".ts":
		return "TypeScript", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-primary/15 text-primary border-primary/30 whitespace-nowrap"
	case ".go":
		return "Go", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-primary/15 text-primary border-primary/30 whitespace-nowrap"
	case ".md":
		return "Markdown", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border border-border bg-accent text-muted-foreground whitespace-nowrap"
	case ".rb":
		return "Ruby", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-[hsl(270_70%_50%/0.15)] text-[hsl(270_60%_50%)] dark:text-[hsl(270_70%_70%)] border-[hsl(270_70%_50%/0.30)] whitespace-nowrap"
	case ".rs":
		return "Rust", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-warning/15 text-warning border-warning/30 whitespace-nowrap"
	case ".json":
		return "JSON", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border border-border bg-accent text-muted-foreground whitespace-nowrap"
	case ".yaml", ".yml":
		return "YAML", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border border-border bg-accent text-muted-foreground whitespace-nowrap"
	case ".html", ".htm":
		return "HTML", "inline-flex items-center text-[10px] leading-none px-1.5 py-0.5 rounded-full border bg-warning/15 text-warning border-warning/30 whitespace-nowrap"
	default:
		return "", ""
	}
}
