package ssh

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/gliderlabs/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// lfsAuthenticate answers `git-lfs-authenticate <path> upload|download` with where the repository's LFS endpoint is
// and a token for it, so an SSH remote needs no second credential.
func (s *Server) lfsAuthenticate(session ssh.Session, args []string) {
	if !s.services.LFS.Enabled() {
		exitWithError(session, "Git LFS is disabled on this instance\n")
		return
	}
	if len(args) != 2 || args[1] != service.LFSUpload && args[1] != service.LFSDownload {
		exitWithError(session, "usage: git-lfs-authenticate <path> upload|download\n")
		return
	}
	operation := args[1]
	var p service.LFSPrincipal
	userVal := session.Context().Value("cloudzilla_user")
	dkVal := session.Context().Value("cloudzilla_deploy_key")
	switch {
	case userVal != nil:
		p.UserID = userVal.(*model.User).ID
	case dkVal != nil:
		p.DeployKeyID = dkVal.(*model.DeployKey).ID
	default:
		exitWithError(session, "authentication required\n")
		return
	}

	// git-lfs sends a leading slash for ssh:// remotes and none for scp-like ones.
	path := strings.TrimSuffix(strings.Trim(args[0], "'\"/"), ".git")
	owner, name, ok := strings.Cut(path, "/")
	if !ok || strings.Contains(name, "/") {
		exitWithError(session, "invalid repository path format\n")
		return
	}
	ctx := session.Context()
	repo, err := s.services.Repo.Get(ctx, owner, name)
	if err != nil {
		repo, err = s.services.Repo.ResolveAlias(ctx, owner, name)
	}
	if err != nil {
		exitWithError(session, "repository not found\n")
		return
	}
	switch err := s.services.LFS.Authorize(ctx, repo, p, operation); {
	case errors.Is(err, service.ErrLFSNotFound):
		exitWithError(session, "repository not found\n")
		return
	case errors.Is(err, service.ErrRepoArchived), errors.Is(err, service.ErrRepoMirror):
		exitWithError(session, "%s\n", service.PushRefusal(err))
		return
	case err != nil:
		if !errors.Is(err, service.ErrLFSForbidden) {
			slog.Error("ssh lfs authorize", "error", err, "owner", owner, "repo", name)
		}
		exitWithError(session, "access denied\n")
		return
	}
	token, err := s.services.LFS.IssueToken(repo.ID, operation, p)
	if err != nil {
		slog.Error("ssh lfs token", "error", err)
		exitWithError(session, "internal error\n")
		return
	}
	_ = json.NewEncoder(session).Encode(map[string]any{
		"href":       s.services.LFS.Href(repo.OwnerName, repo.Name) + "/info/lfs",
		"header":     map[string]string{"Authorization": "LFS " + token},
		"expires_in": int(service.LFSTokenTTL / time.Second),
	})
	_ = session.Exit(0)
}
