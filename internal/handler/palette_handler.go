package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	gogit "github.com/go-git/go-git/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// PaletteResults serves the server rows of the ⌘K palette. A scope the viewer cannot read answers like a missing
// one: the 404 must not tell a private repository from an absent one.
func (h *Handler) PaletteResults(w http.ResponseWriter, r *http.Request) {
	// The same URL answers differently per viewer; a shared cache must not replay it.
	w.Header().Set("Cache-Control", "private, no-store")

	q := r.URL.Query()
	scope, ok := h.paletteScope(r, q.Get("owner"), q.Get("repo"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	mode := service.PaletteModeDefault
	switch q.Get("mode") {
	case "issues":
		mode = service.PaletteModeIssues
	case "people":
		mode = service.PaletteModePeople
	}

	res, _ := h.Services.Search.Palette(r.Context(), q.Get("q"), mode, scope, viewerOf(r))
	if q.Get("format") == "json" {
		writeJSON(w, http.StatusOK, editorSuggestions(res))
		return
	}

	keys := make(map[string]string, len(res.People))
	for _, p := range res.People {
		keys[p.Name] = p.AvatarKey
	}
	h.render(w, withKnownAvatars(r, keys), fragments.PaletteResults(res, scope.Repo != ""))
}

// paletteScope resolves the owner and repo parameters to canonical names, or reports that the scope is unusable.
func (h *Handler) paletteScope(r *http.Request, owner, repoName string) (service.PaletteScope, bool) {
	ctx := r.Context()
	switch {
	case owner == "" && repoName == "":
		return service.PaletteScope{}, true
	case owner == "":
		return service.PaletteScope{}, false
	case repoName != "":
		repo, ok := h.paletteRepo(r, owner, repoName)
		if !ok {
			return service.PaletteScope{}, false
		}
		return service.PaletteScope{Owner: repo.OwnerName, Repo: repo.Name}, true
	}
	if u, err := h.Services.User.GetByUsername(ctx, owner); err == nil {
		return service.PaletteScope{Owner: u.Username}, true
	}
	if o, err := h.Services.Org.Get(ctx, owner); err == nil {
		return service.PaletteScope{Owner: o.Name}, true
	}
	return service.PaletteScope{}, false
}

// paletteRepo is the repository the viewer may read, or false for one they may not or that does not exist.
func (h *Handler) paletteRepo(r *http.Request, owner, repoName string) (*model.Repository, bool) {
	ctx := r.Context()
	repo, err := h.Services.Repo.Get(ctx, owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(ctx, repo, viewerOf(r)) {
		return nil, false
	}
	return repo, true
}

type paletteFiles struct {
	Ref       string   `json:"ref"`
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated"`
}

// PaletteFiles serves the default branch's file paths for the palette's `/` mode, which matches them in the browser.
func (h *Handler) PaletteFiles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")

	q := r.URL.Query()
	if q.Get("owner") == "" || q.Get("repo") == "" {
		http.NotFound(w, r)
		return
	}
	repo, ok := h.paletteRepo(r, q.Get("owner"), q.Get("repo"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	out := paletteFiles{Ref: repo.DefaultBranch, Files: []string{}}
	files, truncated, err := h.Services.Code.ListAllFilesTruncated(repo.OwnerName, repo.Name, repo.DefaultBranch)
	switch {
	case err == nil:
		out.Files, out.Truncated = files, truncated
	case errors.Is(err, service.ErrEmptyRepo), errors.Is(err, service.ErrRefNotFound), errors.Is(err, gogit.ErrRepositoryNotExists):
	default:
		slog.Warn("palette: list files failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		writeError(w, http.StatusInternalServerError, "could not list files")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// editorSuggest feeds the Markdown editor's @ and # autocomplete. Organizations are left out because a mention
// notifies users only.
type editorSuggest struct {
	People []editorPerson `json:"people"`
	Issues []editorIssue  `json:"issues"`
}

type editorPerson struct {
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

type editorIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Pull   bool   `json:"pull"`
	Ref    string `json:"ref"`
}

func editorSuggestions(res *service.PaletteResults) editorSuggest {
	out := editorSuggest{People: []editorPerson{}, Issues: []editorIssue{}}
	for _, p := range res.People {
		if !p.Org {
			out.People = append(out.People, editorPerson{Name: p.Name, AvatarURL: components.AvatarURL(p.AvatarKey)})
		}
	}
	for _, i := range res.Issues {
		out.Issues = append(out.Issues, editorIssue{Number: i.Number, Title: i.Title, Pull: i.Pull, Ref: i.Owner + "/" + i.Repo + "#" + strconv.Itoa(i.Number)})
	}
	return out
}
