package service

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// CommentService manages issue and PR comment creation, editing, and deletion.
type CommentService struct {
	comments *store.CommentStore
	mentions *store.MentionStore
	issues   *store.IssueStore
	pulls    *store.PullStore
	users    *UserService
	notifs   *NotificationService
	repos    *RepoService
	threads  threadAutoSubscriber
	teams    *TeamService
}

// NewCommentService creates a CommentService backed by the given stores.
func NewCommentService(
	comments *store.CommentStore,
	mentions *store.MentionStore,
	issues *store.IssueStore,
	pulls *store.PullStore,
	users *UserService,
	notifs *NotificationService,
	repos *RepoService,
) *CommentService {
	return &CommentService{
		comments: comments,
		mentions: mentions,
		issues:   issues,
		pulls:    pulls,
		users:    users,
		notifs:   notifs,
		repos:    repos,
	}
}

// WithTeamMentions makes an @org/team mention notify the team's members.
func (s *CommentService) WithTeamMentions(teams *TeamService) *CommentService {
	s.teams = teams
	return s
}

// WithThreadSubscriptions makes participation subscribe the user to the thread.
func (s *CommentService) WithThreadSubscriptions(t threadAutoSubscriber) *CommentService {
	s.threads = t
	return s
}

func (s *CommentService) CreateForIssue(ctx context.Context, repo model.Repository, issueID int64, issueNumber int, authorID int64, authorName, body string) (*model.Comment, error) {
	c := &model.Comment{
		RepoID:     repo.ID,
		IssueID:    &issueID,
		AuthorID:   authorID,
		AuthorName: authorName,
		Body:       body,
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindIssue, issueNumber, model.ThreadReasonComment)
	s.processMentions(ctx, repo, c, issueNumber, authorID, authorName)
	return c, nil
}

func (s *CommentService) CreateForPull(ctx context.Context, repo model.Repository, pullID int64, pullNumber int, authorID int64, authorName, body string) (*model.Comment, error) {
	c := &model.Comment{
		RepoID:     repo.ID,
		PullID:     &pullID,
		AuthorID:   authorID,
		AuthorName: authorName,
		Body:       body,
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindPull, pullNumber, model.ThreadReasonComment)
	s.processMentions(ctx, repo, c, pullNumber, authorID, authorName)
	return c, nil
}

func (s *CommentService) GetByID(ctx context.Context, id int64) (*model.Comment, error) {
	return s.comments.GetByID(ctx, id)
}

func (s *CommentService) Update(ctx context.Context, id, callerID int64, body string) (*model.Comment, error) {
	c, err := s.comments.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("comment not found: %w", err)
	}
	if c.AuthorID != callerID {
		return nil, fmt.Errorf("forbidden")
	}
	return s.comments.Update(ctx, id, body)
}

func (s *CommentService) ListByIssue(ctx context.Context, issueID int64) ([]model.Comment, error) {
	return s.comments.ListByIssue(ctx, issueID)
}

func (s *CommentService) ListByPull(ctx context.Context, pullID int64) ([]model.Comment, error) {
	return s.comments.ListByPull(ctx, pullID)
}

func (s *CommentService) Delete(ctx context.Context, id int64) error {
	return s.comments.Delete(ctx, id)
}

func (s *CommentService) CountByPullIDs(ctx context.Context, pullIDs []int64) (map[int64]int, error) {
	return s.comments.CountByPullIDs(ctx, pullIDs)
}

func (s *CommentService) CountByIssueIDs(ctx context.Context, issueIDs []int64) (map[int64]int, error) {
	return s.comments.CountByIssueIDs(ctx, issueIDs)
}

// processMentions notifies the users and team members a comment @-mentions, once each, and records them as mentioned.
// Errors are dropped: mentions are best-effort. subjectNumber is the repo-scoped issue or PR number.
func (s *CommentService) processMentions(ctx context.Context, repo model.Repository, c *model.Comment, subjectNumber int, actorID int64, actorName string) {
	usernames, teams := parseMentions(c.Body)
	if len(usernames) == 0 && len(teams) == 0 {
		return
	}
	kind, subjectURL := model.ThreadKindIssue, fmt.Sprintf("/%s/%s/issues/%d", repo.OwnerName, repo.Name, subjectNumber)
	if c.IssueID == nil {
		kind, subjectURL = model.ThreadKindPull, fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, subjectNumber)
	}
	title := s.subjectTitle(ctx, c)
	seen := map[int64]bool{actorID: true}
	var userIDs []int64
	notify := func(userID int64) {
		if seen[userID] {
			return
		}
		seen[userID] = true
		if !s.repos.CanRead(ctx, &repo, &userID) {
			return
		}
		s.notifs.NotifyMention(ctx, repo, actorID, actorName, userID, kind, subjectNumber, subjectURL, title)
		userIDs = append(userIDs, userID)
	}
	for _, t := range teams {
		members, err := s.teamMembers(ctx, t, actorID)
		if err != nil {
			// Not a team the author can see: read it the way it was read before teams, as a mention of the user.
			usernames = append(usernames, t.Org)
			continue
		}
		for _, m := range members {
			notify(m.UserID)
		}
	}
	for _, username := range usernames {
		if u, err := s.users.GetByUsername(ctx, username); err == nil {
			notify(u.ID)
		}
	}
	_ = s.mentions.CreateBatch(ctx, c.ID, userIDs)
}

func (s *CommentService) teamMembers(ctx context.Context, t TeamMention, actorID int64) ([]model.TeamMember, error) {
	if s.teams == nil {
		return nil, ErrTeamNotFound
	}
	return s.teams.MentionedMembers(ctx, t, actorID)
}

// subjectTitle is the title of the issue or pull request c is on; a failed lookup leaves it empty, and the inbox then
// names the thread by kind and number.
func (s *CommentService) subjectTitle(ctx context.Context, c *model.Comment) string {
	switch {
	case c.IssueID != nil:
		if issue, err := s.issues.GetByID(ctx, *c.IssueID); err == nil && issue != nil {
			return issue.Title
		}
	case c.PullID != nil:
		if pr, err := s.pulls.GetByID(ctx, *c.PullID); err == nil && pr != nil {
			return pr.Title
		}
	}
	return ""
}
