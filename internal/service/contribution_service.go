package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrBanned                   = errors.New("banned from this repository")
	ErrContributionCheckFailed  = errors.New("internal error checking who can contribute")
	ErrInvalidContributionLevel = errors.New("invalid contribution level")
)

const bannedMessage = "You can't contribute to this repository."

// ContributionRefused's text is shown as it is, on pages and by cz.
type ContributionRefused struct {
	Action model.ContributionAction
	Level  model.ContributionLevel
}

func (e *ContributionRefused) Error() string {
	who := "Only people with write access can "
	if e.Level == model.ContributionApproved {
		who = "Only people with write access and approved contributors can "
	}
	switch e.Action {
	case model.ContributePulls:
		return who + "open pull requests here."
	case model.ContributeIssues:
		return who + "open issues here."
	case model.ContributeDiscussions:
		return who + "start discussions here."
	}
	return who + "comment here."
}

// ContributionRefusal is the sentence for a person refused by a level or a ban, and "" for any other error.
func ContributionRefusal(err error) string {
	var refused *ContributionRefused
	switch {
	case errors.Is(err, ErrBanned):
		return bannedMessage
	case errors.As(err, &refused):
		return refused.Error()
	}
	return ""
}

// ContributionProblem is a change to the Contributions settings that can't be made, in words for the person making it.
type ContributionProblem string

func (p ContributionProblem) Error() string { return string(p) }

const (
	ErrBanSelf  = ContributionProblem("You can't ban yourself.")
	ErrBanOwner = ContributionProblem("An owner of this repository can't be banned.")
	errNoName   = ContributionProblem("Enter a username or a team.")
	ErrBanAdmin = ContributionProblem("Only the repository's owner can ban an administrator, or lift that ban.")
)

type ContributionService struct {
	store *store.ContributionStore
	repos *RepoService
	users *store.UserStore
	teams *store.TeamStore
	audit *AuditService
	notif *NotificationService
	// Moves the pull requests that stopped following their heads during a ban.
	catchUp func(ctx context.Context, repo *model.Repository, userID int64)
}

func (s *ContributionService) WithPeople(users *store.UserStore, teams *store.TeamStore, audit *AuditService, notif *NotificationService) *ContributionService {
	s.users, s.teams, s.audit, s.notif = users, teams, audit, notif
	return s
}

func NewContributionService(st *store.ContributionStore, repos *RepoService) *ContributionService {
	return &ContributionService{store: st, repos: repos}
}

func (s *ContributionService) Levels(ctx context.Context, repoID int64) (model.ContributionLevels, error) {
	return s.store.Levels(ctx, repoID)
}

func (s *ContributionService) SetLevels(ctx context.Context, repoID int64, l model.ContributionLevels) error {
	if !l.Valid() {
		return ErrInvalidContributionLevel
	}
	return s.store.SaveLevels(ctx, repoID, l)
}

// Check assumes the caller has checked CanRead.
func (s *ContributionService) Check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction) error {
	return s.check(ctx, repo, userID, action, nil, true)
}

// CheckComment assumes the caller has looked up the subject as this user. No level stops people commenting on what they
// opened.
func (s *ContributionService) CheckComment(ctx context.Context, repo *model.Repository, userID int64, on model.CommentSubject) error {
	return s.check(ctx, repo, userID, model.ContributeComments, &on, true)
}

// WouldRefuse is Check without recording an admin-mode use, for a page that only shows what the viewer could do. Without
// a viewer it answers whether signing in is all that is missing.
func (s *ContributionService) WouldRefuse(ctx context.Context, repo *model.Repository, viewerID *int64, action model.ContributionAction) error {
	if viewerID == nil {
		return s.refusesStrangers(ctx, repo, action)
	}
	return s.check(ctx, repo, *viewerID, action, nil, false)
}

func (s *ContributionService) WouldRefuseComment(ctx context.Context, repo *model.Repository, viewerID *int64, on model.CommentSubject) error {
	if viewerID == nil {
		return s.refusesStrangers(ctx, repo, model.ContributeComments)
	}
	return s.check(ctx, repo, *viewerID, model.ContributeComments, &on, false)
}

func (s *ContributionService) refusesStrangers(ctx context.Context, repo *model.Repository, action model.ContributionAction) error {
	if s == nil {
		return nil
	}
	levels, err := s.store.Levels(ctx, repo.ID)
	if err != nil {
		slog.Error("contribution levels unavailable; refusing", "repo_id", repo.ID, "error", err)
		return ErrContributionCheckFailed
	}
	if level := levels.Of(action); level != model.ContributionEveryone {
		return &ContributionRefused{Action: action, Level: level}
	}
	return nil
}

// Banned is for telling the team about an author. Use CheckBan to refuse someone.
func (s *ContributionService) Banned(ctx context.Context, repoID, userID int64) (bool, error) {
	if s == nil {
		return false, nil
	}
	return s.store.Banned(ctx, repoID, userID)
}

// CheckBan is for what no level covers, such as editing an old comment.
func (s *ContributionService) CheckBan(ctx context.Context, repo *model.Repository, userID int64) error {
	return s.checkBan(ctx, repo, userID, true)
}

// WouldBan is CheckBan without recording an admin-mode use.
func (s *ContributionService) WouldBan(ctx context.Context, repo *model.Repository, userID int64) error {
	return s.checkBan(ctx, repo, userID, false)
}

func (s *ContributionService) checkBan(ctx context.Context, repo *model.Repository, userID int64, record bool) error {
	if s == nil {
		return nil
	}
	banned, err := s.store.Banned(ctx, repo.ID, userID)
	if err != nil {
		slog.Error("ban check failed; refusing", "repo_id", repo.ID, "user_id", userID, "error", err)
		return ErrContributionCheckFailed
	}
	if banned && !s.writes(ctx, repo, userID, record) {
		return ErrBanned
	}
	return nil
}

// WriteRefusal is what someone whose push was refused reads.
func (s *ContributionService) WriteRefusal(ctx context.Context, repo *model.Repository, userID int64) string {
	if errors.Is(s.WouldBan(ctx, repo, userID), ErrBanned) {
		return ContributionRefusal(ErrBanned)
	}
	return "access denied"
}

// writes lets nobody banned through but by admin mode, a Workflow token or owning the repository: EffectiveRole is at
// most reader for them.
func (s *ContributionService) writes(ctx context.Context, repo *model.Repository, userID int64, record bool) bool {
	if record {
		return s.repos.CanWrite(ctx, repo, userID)
	}
	return s.repos.WouldWrite(ctx, repo, userID)
}

func (s *ContributionService) check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction, on *model.CommentSubject, record bool) error {
	// Only a service built by hand in a test has none.
	if s == nil {
		return nil
	}
	failed := func(err error) error {
		slog.Error("contribution check failed; refusing", "repo_id", repo.ID, "user_id", userID, "action", action, "error", err)
		return ErrContributionCheckFailed
	}
	st, err := s.store.Standing(ctx, repo.ID, userID)
	if err != nil {
		return failed(err)
	}
	if st.Banned {
		if s.writes(ctx, repo, userID, record) {
			return nil
		}
		return ErrBanned
	}
	level := st.Levels.Of(action)
	if level == model.ContributionEveryone || level == model.ContributionApproved && st.Approved {
		return nil
	}
	if on != nil {
		if opened, err := s.store.Opened(ctx, *on, userID); err != nil {
			return failed(err)
		} else if opened {
			return nil
		}
	}
	if s.writes(ctx, repo, userID, record) {
		return nil
	}
	return &ContributionRefused{Action: action, Level: level}
}

func (s *ContributionService) UpdateLevels(ctx context.Context, repo *model.Repository, actorID int64, actorName string, l model.ContributionLevels) error {
	if !s.repos.CanManage(ctx, repo, actorID) {
		return ErrForbidden
	}
	old, err := s.store.Levels(ctx, repo.ID)
	if err != nil {
		return err
	}
	if old == l {
		return nil
	}
	if err := s.SetLevels(ctx, repo.ID, l); err != nil {
		return err
	}
	meta := map[string]any{}
	for _, a := range model.ContributionActions {
		if from, to := old.Of(a), l.Of(a); from != to {
			meta[string(a)] = map[string]string{"old": string(from), "new": string(to)}
		}
	}
	s.record(ctx, repo, actorID, actorName, model.AuditActionContributionsUpdate, meta)
	return nil
}

func (s *ContributionService) Approved(ctx context.Context, repoID int64) ([]model.ApprovedContributor, error) {
	return s.store.ListApproved(ctx, repoID)
}

// Approve puts a username or an "org/team" on the approved list.
func (s *ContributionService) Approve(ctx context.Context, repo *model.Repository, actorID int64, actorName, name string) error {
	if !s.repos.CanManage(ctx, repo, actorID) {
		return ErrForbidden
	}
	found, unknown, err := lookupAllowances(ctx, s.users, s.teams, repo, []string{name})
	switch {
	case err != nil:
		return err
	case len(unknown) > 0:
		return ContributionProblem(unknown[0].sentence())
	case len(found) == 0:
		return errNoName
	}
	a := found[0]
	if a.UserID != nil && !s.repos.CanRead(ctx, repo, a.UserID) {
		return ContributionProblem(unknownAllowee{name: a.Name, unreadable: true}.sentence())
	}
	added, err := s.store.AddApproved(ctx, repo.ID, a, actorID)
	if err != nil {
		return err
	}
	if !added {
		if a.UserID != nil {
			if banned, err := s.store.Banned(ctx, repo.ID, *a.UserID); err != nil {
				return err
			} else if banned {
				return ContributionProblem(a.Name + " is banned from this repository. Lift the ban first.")
			}
		}
		return ContributionProblem(a.Name + " is on the list already.")
	}
	s.record(ctx, repo, actorID, actorName, model.AuditActionContributionsUpdate, map[string]any{"added": []string{a.Name}})
	s.tellApproved(ctx, repo, actorID, actorName, []model.BranchAllowance{a})
	return nil
}

func (s *ContributionService) RemoveApproved(ctx context.Context, repo *model.Repository, actorID int64, actorName string, id int64) error {
	if !s.repos.CanManage(ctx, repo, actorID) {
		return ErrForbidden
	}
	name, err := s.store.RemoveApproved(ctx, repo.ID, id)
	if err != nil || name == "" {
		return err
	}
	s.record(ctx, repo, actorID, actorName, model.AuditActionContributionsUpdate, map[string]any{"removed": []string{name}})
	return nil
}

// tellApproved leaves out whom the list gave nothing: people with write access, and everybody while no level uses it.
func (s *ContributionService) tellApproved(ctx context.Context, repo *model.Repository, actorID int64, actorName string, added []model.BranchAllowance) {
	levels, err := s.store.Levels(ctx, repo.ID)
	if err != nil {
		slog.Error("approved contributors not told", "repo_id", repo.ID, "error", err)
		return
	}
	if !levels.UsesApproved() {
		return
	}
	for _, a := range added {
		if a.UserID != nil && !s.repos.writesOrdinarily(ctx, repo, *a.UserID) {
			s.notif.NotifyContributorApproved(ctx, *repo, actorID, actorName, *a.UserID)
		}
	}
}

// Ban reports whether the account wasn't banned already. removeRole takes its collaborator role as well.
func (s *ContributionService) Ban(ctx context.Context, repo *model.Repository, actorID int64, actorName, username string, removeRole bool) (bool, error) {
	if !s.repos.CanManage(ctx, repo, actorID) {
		return false, ErrForbidden
	}
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if username == "" {
		return false, ContributionProblem("Enter a username.")
	}
	user, err := s.users.GetByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ContributionProblem(unknownAllowee{name: username}.sentence())
	}
	if err != nil {
		return false, err
	}
	switch {
	case user.ID == actorID:
		return false, ErrBanSelf
	case s.repos.ownsOrdinarily(ctx, repo, user.ID):
		return false, ErrBanOwner
	}
	if err := s.mayBan(ctx, repo, actorID, user.ID); err != nil {
		return false, err
	}
	added, removed, err := s.store.Ban(ctx, repo.ID, user.ID, actorID, removeRole)
	if err != nil || !added {
		return false, err
	}
	meta := map[string]any{"username": user.Username}
	if removed != "" {
		meta["removed_role"] = removed
	}
	s.record(ctx, repo, actorID, actorName, model.AuditActionContributionsBan, meta)
	return true, nil
}

func (s *ContributionService) Unban(ctx context.Context, repo *model.Repository, actorID int64, actorName string, userID int64) error {
	if !s.repos.CanManage(ctx, repo, actorID) {
		return ErrForbidden
	}
	if err := s.mayBan(ctx, repo, actorID, userID); err != nil {
		return err
	}
	lifted, err := s.store.Unban(ctx, repo.ID, userID)
	if err != nil || !lifted {
		return err
	}
	name := strconv.FormatInt(userID, 10)
	if names, err := s.users.UsernamesByIDs(ctx, []int64{userID}); err == nil && names[userID] != "" {
		name = names[userID]
	}
	s.record(ctx, repo, actorID, actorName, model.AuditActionContributionsUnban, map[string]any{"username": name})
	if s.catchUp != nil {
		concurrency.Go("contributions.catch_up", func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterPushTimeout)
			defer cancel()
			s.catchUp(ctx, repo, userID)
		})
	}
	return nil
}

// An admin who could ban admins could take the role away, which only the owner may.
func (s *ContributionService) mayBan(ctx context.Context, repo *model.Repository, actorID, userID int64) error {
	role, err := s.repos.repos.RoleBeforeBan(ctx, repo.ID, userID)
	if err != nil {
		return err
	}
	if role == string(model.RoleAdmin) && !s.repos.IsOwner(ctx, repo, actorID) {
		return ErrBanAdmin
	}
	return nil
}

func (s *ContributionService) Bans(ctx context.Context, repoID int64) ([]model.RepoBan, error) {
	return s.store.ListBans(ctx, repoID)
}

func (s *ContributionService) record(ctx context.Context, repo *model.Repository, actorID int64, actorName, action string, meta map[string]any) {
	if err := s.audit.RecordAs(ctx, actorID, actorName, action, model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, meta); err != nil {
		slog.Error("contributions change not audited", "repo_id", repo.ID, "user_id", actorID, "action", action, "error", err)
	}
}
