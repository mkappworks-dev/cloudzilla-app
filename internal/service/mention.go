package service

import (
	"regexp"
	"strings"
)

// The second group is set only for a team.
var MentionRegex = regexp.MustCompile(`@([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?`)

// Slug is lowercased because team slugs are.
type TeamMention struct {
	Org  string
	Slug string
}

func parseMentions(body string) (users []string, teams []TeamMention) {
	seenUser := map[string]bool{}
	seenTeam := map[TeamMention]bool{}
	for _, m := range MentionRegex.FindAllStringSubmatch(body, -1) {
		if m[2] != "" {
			t := TeamMention{Org: m[1], Slug: strings.ToLower(m[2])}
			if !seenTeam[t] {
				seenTeam[t] = true
				teams = append(teams, t)
			}
			continue
		}
		if !seenUser[m[1]] {
			seenUser[m[1]] = true
			users = append(users, m[1])
		}
	}
	return users, teams
}
