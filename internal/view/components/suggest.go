package components

import "net/url"

const (
	SuggestPeople = "/search/people"
	SuggestOwners = "/search/people?orgs=1"
)

func SuggestContributors(owner, repo string) string {
	return SuggestPeople + "?" + url.Values{"owner": {owner}, "repo": {repo}}.Encode()
}
