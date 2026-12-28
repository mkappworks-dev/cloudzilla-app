package components

import "net/url"

// Values of an input's or textarea's data-suggest: where static/name-suggest.js looks up what is typed. It fills an input
// whole and a textarea one line at a time.
const (
	SuggestPeople = "/search/people"
	SuggestOwners = "/search/people?orgs=1"
)

// SuggestContributors adds the teams of the repository's organization.
func SuggestContributors(owner, repo string) string {
	return SuggestPeople + "?" + url.Values{"owner": {owner}, "repo": {repo}}.Encode()
}
