package service

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

// githubHome is the account whose packages are listed, and the repository that they have to belong to.
type githubHome struct {
	packages, owner string
	repoID          int64
	user            string
}

// githubRegistry knows only github.com: the container registry of GitHub Enterprise Server is a preview.
func githubRegistry(sourceURL string) (registryAccess, bool) {
	u, err := url.Parse(sourceURL)
	if err != nil || !strings.EqualFold(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "github.com") {
		return registryAccess{}, false
	}
	return registryAccess{
		base: &url.URL{Scheme: "https", Host: "ghcr.io"}, signIn: &url.URL{Scheme: "https", Host: "ghcr.io", Path: "/token"}, service: "ghcr.io",
	}, true
}

func (g *githubSource) packageHome(ctx context.Context) (*githubHome, error) {
	if g.home != nil {
		return g.home, nil
	}
	var repo struct {
		ID    int64 `json:"id"`
		Owner struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"owner"`
	}
	if _, err := g.get(ctx, g.endpoint(g.path(""), nil), &repo); err != nil {
		return nil, err
	}
	if repo.ID == 0 || repo.Owner.Login == "" {
		return nil, errSourceUnreadable
	}
	var me githubUser
	if _, err := g.get(ctx, g.endpoint("/user", nil), &me); err != nil && !sourceRefused(err) {
		return nil, err
	}
	account := "/users/"
	if repo.Owner.Type == "Organization" {
		account = "/orgs/"
	}
	g.home = &githubHome{
		packages: account + url.PathEscape(repo.Owner.Login) + "/packages", owner: strings.ToLower(repo.Owner.Login), repoID: repo.ID,
		user: cmp.Or(me.Login, importTokenUser(g.provider)),
	}
	return g.home, nil
}

type githubPackage struct {
	Name       string `json:"name"`
	Visibility string `json:"visibility"`
	URL        string `json:"html_url"`
	Repository *struct {
		ID int64 `json:"id"`
	} `json:"repository"`
}

func (g *githubSource) packages(ctx context.Context, kind, cursor, perPage string) ([]githubPackage, string, error) {
	home, err := g.packageHome(ctx)
	if err != nil {
		return nil, "", err
	}
	if cursor == "" {
		cursor = g.endpoint(home.packages, url.Values{"package_type": {kind}, "per_page": {perPage}})
	}
	var raw []githubPackage
	next, err := g.get(ctx, cursor, &raw)
	return slices.DeleteFunc(raw, func(p githubPackage) bool {
		return p.Name == "" || p.Repository == nil || p.Repository.ID != home.repoID
	}), next, err
}

// checkPackages tells a token without read:packages before anything is created. The token could read the repository, so
// a 401 is about the packages too.
func (g *githubSource) checkPackages(ctx context.Context) error {
	if _, err := g.packageHome(ctx); err != nil {
		return err
	}
	_, _, err := g.packages(ctx, "container", "", "1")
	if err = refusedToken(err); sourceRefused(err) {
		return errImportPackagesRefused
	}
	return err
}

func (g *githubSource) images(ctx context.Context, cursor string) ([]sourceImage, string, error) {
	raw, next, err := g.packages(ctx, "container", cursor, "100")
	if err != nil {
		return nil, "", err
	}
	out := make([]sourceImage, len(raw))
	for i, p := range raw {
		out[i] = sourceImage{key: p.Name, registryName: g.home.owner + "/" + strings.ToLower(p.Name), name: p.Name, private: p.Visibility != "public", url: p.URL}
	}
	return out, next, nil
}

func (g *githubSource) imageTags(ctx context.Context, img sourceImage, cursor string) ([]sourceTag, string, error) {
	home, err := g.packageHome(ctx)
	if err != nil {
		return nil, "", err
	}
	if cursor == "" {
		cursor = g.endpoint(home.packages+"/container/"+url.PathEscape(img.key)+"/versions", url.Values{"per_page": {"100"}})
	}
	var raw []struct {
		CreatedAt time.Time `json:"created_at"`
		Metadata  struct {
			Container struct {
				Tags []string `json:"tags"`
			} `json:"container"`
		} `json:"metadata"`
	}
	next, err := g.get(ctx, cursor, &raw)
	if err != nil {
		return nil, "", err
	}
	var out []sourceTag
	for _, v := range raw {
		for _, t := range v.Metadata.Container.Tags {
			out = append(out, sourceTag{name: t, created: v.CreatedAt})
		}
	}
	slices.SortStableFunc(out, func(a, b sourceTag) int { return b.created.Compare(a.created) })
	return out, next, nil
}

func (g *githubSource) imageRegistry(ctx context.Context, _ sourceImage) (registryAccess, error) {
	home, err := g.packageHome(ctx)
	if err != nil {
		return registryAccess{}, err
	}
	access := g.registry
	if access.base == nil {
		return registryAccess{}, errors.New("no registry is known for the source")
	}
	access.user = home.user
	return access, nil
}

func (g *githubSource) imagePrivate(_ context.Context, img sourceImage) (bool, error) {
	return img.private, nil
}

func (g *githubSource) tagDate(context.Context, sourceImage, string) (time.Time, error) {
	return time.Time{}, nil
}

func (g *githubSource) otherLists() []string {
	return []string{"npm", "maven", "rubygems", "nuget", "docker"}
}

func (g *githubSource) otherPackages(ctx context.Context, list, cursor string) ([]otherPackage, string, error) {
	raw, next, err := g.packages(ctx, list, cursor, "100")
	out := make([]otherPackage, len(raw))
	for i, p := range raw {
		out[i] = otherPackage{key: p.Name, kind: list}
	}
	return out, next, err
}
