package service

import (
	"context"
	"fmt"
	"html"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// A skipID of 0 skips no one. notifications.actor_id is NOT NULL, so a system event with no acting user uses each
// recipient as their own actor.
func (s *NotificationService) notifySystem(ctx context.Context, repo *model.Repository, n model.Notification, recipients []int64, skipID int64) {
	for _, uid := range recipients {
		if uid == skipID {
			continue
		}
		r := n
		r.UserID = uid
		if r.ActorID == 0 {
			r.ActorID = uid
			r.ActorName = "Cloudzilla"
		}
		if s.create(ctx, repo, &r) {
			s.sendEmailAsync(r)
		}
	}
}

func secretAlertsURL(repo model.Repository) string {
	return fmt.Sprintf("/%s/%s/security/secrets", repo.OwnerName, repo.Name)
}

// One notification covers all count findings, so a backfill sends a digest rather than a flood.
func (s *NotificationService) NotifySecretAlert(ctx context.Context, repo model.Repository, alert *model.SecretScanAlert, count int) {
	managers, err := s.repos.ListManagers(ctx, &repo)
	if err != nil {
		slog.Error("NotifySecretAlert: failed to list repo admins", "repo_id", repo.ID, "error", err)
		return
	}
	n := model.Notification{
		Type:       model.NotifSecretAlert,
		RepoID:     repo.ID,
		RepoName:   repo.Name,
		OwnerName:  repo.OwnerName,
		SubjectURL: secretAlertsURL(repo),
	}
	if count <= 1 {
		n.SubjectID = int64(alert.Number)
		n.SubjectURL = fmt.Sprintf("%s/%d", n.SubjectURL, alert.Number)
		n.SubjectTitle = alert.TypeName()
	} else {
		n.SubjectID = int64(count)
		n.SubjectTitle = fmt.Sprintf("%d secrets", count)
	}
	s.notifySystem(ctx, &repo, n, managers, 0)
}

func (s *NotificationService) NotifySecretAllowed(ctx context.Context, repo model.Repository, alert *model.SecretScanAlert, actor model.User) {
	managers, err := s.repos.ListManagers(ctx, &repo)
	if err != nil {
		slog.Error("NotifySecretAllowed: failed to list repo admins", "repo_id", repo.ID, "error", err)
		return
	}
	n := model.Notification{
		ActorID:      actor.ID,
		ActorName:    actor.Username,
		Type:         model.NotifSecretAllowed,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(alert.Number),
		SubjectURL:   fmt.Sprintf("%s/%d", secretAlertsURL(repo), alert.Number),
		SubjectTitle: alert.TypeName(),
	}
	s.notifySystem(ctx, &repo, n, managers, actor.ID)
}

func (s *NotificationService) NotifyTokenRevoked(ctx context.Context, ownerID int64, token model.AccessToken, repo model.Repository) {
	n := model.Notification{
		Type:         model.NotifTokenRevoked,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    token.ID,
		SubjectURL:   "/settings/tokens",
		SubjectTitle: token.Name,
	}
	s.notifySystem(ctx, &repo, n, []int64{ownerID}, 0)
}

// The email goes to every superadmin and leaves the repository out: a superadmin may not be able to read it, and must
// still learn that provisioning stopped.
func (s *NotificationService) NotifySCIMTokenRevoked(ctx context.Context, superadmins []int64, token model.SCIMToken, repo model.Repository) {
	for _, id := range superadmins {
		s.create(ctx, &repo, &model.Notification{
			UserID: id, ActorID: id, ActorName: "Cloudzilla",
			Type: model.NotifTokenRevoked, RepoID: repo.ID, RepoName: repo.Name, OwnerName: repo.OwnerName,
			SubjectID: token.ID, SubjectURL: "/admin/sso#scim", SubjectTitle: token.Name + " (SCIM)",
		})
	}
	go func() {
		for _, id := range superadmins {
			u, err := s.userSvc.GetByID(context.Background(), id)
			if err == nil {
				err = s.emailSvc.SendSecurityNotice(u, "A SCIM token was revoked", fmt.Sprintf(
					"<p>The SCIM token <strong>%s</strong> appeared in a repository and was revoked. Your identity provider can't "+
						"create, update or suspend accounts until you give it a new one under Administration, Single sign-on. "+
						"The audit log names the repository.</p>", html.EscapeString(token.Name)))
			}
			if err != nil {
				slog.Error("scim token revoked: email superadmin", "user_id", id, "error", err)
			}
		}
	}()
}
