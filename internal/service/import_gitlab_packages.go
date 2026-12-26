package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

type gitlabImage struct {
	ID        int64     `json:"id"`
	Path      string    `json:"path"`
	Location  string    `json:"location"`
	CreatedAt time.Time `json:"created_at"`
}

const gitlabImages = "/registry/repositories"

func (g *gitlabSource) images(ctx context.Context, cursor string) ([]sourceImage, string, error) {
	if _, err := g.projectID(ctx); err != nil {
		return nil, "", err
	}
	project := strings.ToLower(cmp.Or(g.fullPath, g.project))
	var raw []gitlabImage
	next, err := g.get(ctx, g.page(cursor, gitlabImages, nil), &raw)
	out := make([]sourceImage, len(raw))
	for i, v := range raw {
		out[i] = sourceImage{
			key: v.Path, registryName: v.Path, name: path.Base(g.project) + strings.TrimPrefix(strings.ToLower(v.Path), project), id: v.ID, location: v.Location, created: v.CreatedAt,
			url: g.webURL.String() + fmt.Sprintf("/container_registry/%d", v.ID),
		}
	}
	return out, next, err
}

// imageTags reads the whole list, because GitLab sorts it only by name and names no dates.
func (g *gitlabSource) imageTags(ctx context.Context, img sourceImage, _ string) ([]sourceTag, string, error) {
	type tag struct {
		Name string `json:"name"`
	}
	raw, err := allPages(g.sourceClient, func(cursor string) (page []tag, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, fmt.Sprintf("%s/%d/tags", gitlabImages, img.id), nil), &page)
		return page, next, err
	})
	slices.SortFunc(raw, func(a, b tag) int {
		switch {
		case a.Name == b.Name:
			return 0
		case a.Name == "latest":
			return -1
		case b.Name == "latest":
			return 1
		}
		return strings.Compare(b.Name, a.Name)
	})
	out := make([]sourceTag, len(raw))
	for i, t := range raw {
		out[i].name = t.Name
	}
	return out, "", err
}

// tagDate falls back to the date of the image: GitLab names none for some indexes.
func (g *gitlabSource) tagDate(ctx context.Context, img sourceImage, tag string) (time.Time, error) {
	var detail struct {
		CreatedAt *time.Time `json:"created_at"`
	}
	_, err := g.get(ctx, g.endpoint(g.path(fmt.Sprintf("%s/%d/tags/%s", gitlabImages, img.id, url.PathEscape(tag))), nil), &detail)
	if err != nil && !sourceRefused(err) {
		return time.Time{}, err
	}
	return *orTime(detail.CreatedAt, img.created), nil
}

// imageRegistry takes only the host from the answer. The sign-in is on the origin that the person named.
func (g *gitlabSource) imageRegistry(ctx context.Context, img sourceImage) (registryAccess, error) {
	host, _, _ := strings.Cut(img.location, "/")
	base := &url.URL{Scheme: "https", Host: host}
	if guard := importGuardFrom(ctx); g.webURL.Scheme == "http" && guard != nil && guard.allowLocal {
		base.Scheme = "http"
	}
	if u, err := url.Parse(base.String()); err != nil || u.Host != host || u.Hostname() == "" || strings.HasSuffix(host, ":") || u.User != nil {
		return registryAccess{}, &packageProblem{"The source names no registry for it."}
	}
	return registryAccess{
		base: base, signIn: &url.URL{Scheme: g.webURL.Scheme, Host: g.webURL.Host, Path: "/jwt/auth"}, service: "container_registry", user: importTokenUser(g.provider),
	}, nil
}

func (g *gitlabSource) imagePrivate(ctx context.Context, _ sourceImage) (bool, error) {
	return g.membersOnly(ctx, gitlabImages, url.Values{})
}

// membersOnly tells by a request without the token: GitLab names no visibility for a registry.
func (g *gitlabSource) membersOnly(ctx context.Context, list string, query url.Values) (bool, error) {
	if public, asked := g.public[list]; asked {
		return !public, nil
	}
	query.Set("per_page", "1")
	resp, err := g.openAsAnyone(ctx, g.endpoint(g.path(list), query), importTries)
	if err = refusedToken(err); err != nil && !sourceRefused(err) {
		return false, err
	}
	var found []struct{}
	if err == nil {
		raw, err := readWithin(resp.Body, importMaxJSONBytes, importReadTimeout)
		if err != nil {
			return false, errors.Join(errSourceUnreadable, err)
		}
		_ = decodeAnswer(raw, &found)
	}
	if g.public == nil {
		g.public = map[string]bool{}
	}
	g.public[list] = len(found) > 0
	return len(found) == 0, nil
}

type gitlabPackage struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Type      string    `json:"package_type"`
	CreatedAt time.Time `json:"created_at"`
}

func (g *gitlabSource) otherLists() []string { return []string{""} }

func (g *gitlabSource) otherPackages(ctx context.Context, _, cursor string) ([]otherPackage, string, error) {
	var raw []gitlabPackage
	next, err := g.get(ctx, g.page(cursor, "/packages", nil), &raw)
	out := make([]otherPackage, 0, len(raw))
	for _, p := range raw {
		if p.Type != "generic" {
			out = append(out, otherPackage{key: p.Name, kind: p.Type})
		}
	}
	return out, next, err
}

func (g *gitlabSource) filePackages(ctx context.Context, cursor string) ([]sourcePackage, string, error) {
	var raw []gitlabPackage
	next, err := g.get(ctx, g.page(cursor, "/packages", url.Values{"package_type": {"generic"}}), &raw)
	out := make([]sourcePackage, 0, len(raw))
	for _, p := range raw {
		if p.Type == "generic" {
			out = append(out, sourcePackage{id: p.ID, name: p.Name, version: p.Version, created: p.CreatedAt, url: g.webURL.String() + fmt.Sprintf("/-/packages/%d", p.ID)})
		}
	}
	return out, next, err
}

func (g *gitlabSource) filesPrivate(ctx context.Context) (bool, error) {
	return g.membersOnly(ctx, "/packages", url.Values{"package_type": {"generic"}})
}

func (g *gitlabSource) filesOf(ctx context.Context, p sourcePackage) ([]sourcePackageFile, error) {
	type file struct {
		ID        int64     `json:"id"`
		Name      string    `json:"file_name"`
		Size      int64     `json:"size"`
		SHA256    string    `json:"file_sha256"`
		CreatedAt time.Time `json:"created_at"`
	}
	raw, err := allPages(g.sourceClient, func(cursor string) (page []file, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, fmt.Sprintf("/packages/%d/package_files", p.id), nil), &page)
		return page, next, err
	})
	out := make([]sourcePackageFile, len(raw))
	for i, v := range raw {
		out[i] = sourcePackageFile{
			id: v.ID, name: v.Name, size: v.Size, sha256: strings.ToLower(v.SHA256), created: v.CreatedAt,
			address: g.endpoint(g.path(fmt.Sprintf("/packages/generic/%s/%s/%s", url.PathEscape(p.name), url.PathEscape(p.version), url.PathEscape(v.Name))), nil),
		}
	}
	return out, err
}
