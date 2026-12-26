package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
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

// GitLab names no visibility of a registry, so it is public when anyone gets the same list.
func (g *gitlabSource) imagePrivate(ctx context.Context, _ sourceImage) (bool, error) {
	if g.anyoneSeesImages == nil {
		seen, err := g.anyoneSees(ctx, gitlabImages)
		if err != nil {
			return false, err
		}
		g.anyoneSeesImages = &seen
	}
	return !*g.anyoneSeesImages, nil
}

func (g *gitlabSource) anyoneSees(ctx context.Context, list string) (bool, error) {
	resp, err := g.openAsAnyone(ctx, g.endpoint(g.path(list), url.Values{"per_page": {"1"}}), importTries)
	if err = refusedToken(err); sourceRefused(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	raw, err := readWithin(resp.Body, importMaxJSONBytes, importReadTimeout)
	if err != nil {
		return false, errors.Join(errSourceUnreadable, err)
	}
	var found []struct{}
	return resp.StatusCode == http.StatusOK && decodeAnswer(raw, &found) == nil && len(found) > 0, nil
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
