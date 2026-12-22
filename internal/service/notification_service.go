package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// NotificationService creates and delivers in-app and email notifications.
type NotificationService struct {
	notifs   *store.NotificationStore
	watches  *store.WatchStore
	repos    *RepoService
	emailSvc *EmailService
	userSvc  *UserService
	threads  *ThreadSubscriptionService
	unsub    unsubscribeKeys
}

// NewNotificationService creates a NotificationService backed by the given stores and services.
func NewNotificationService(notifs *store.NotificationStore, watches *store.WatchStore, repos *RepoService, emailSvc *EmailService, userSvc *UserService) *NotificationService {
	return &NotificationService{notifs: notifs, watches: watches, repos: repos, emailSvc: emailSvc, userSvc: userSvc}
}

// WithThreadSubscriptions makes fan-out honour per-thread subscriptions and mutes.
func (s *NotificationService) WithThreadSubscriptions(t *ThreadSubscriptionService) *NotificationService {
	s.threads = t
	return s
}

// create stores n for n.UserID and reports whether it did. Read access is
// checked here, not when the user watched or authored the subject: a watch or
// an authorship outlives a revoked collaborator role or org ownership.
func (s *NotificationService) create(ctx context.Context, repo *model.Repository, n *model.Notification) bool {
	if !s.canSeeSubject(ctx, repo, n.UserID, n.SubjectKind, n.SubjectID) {
		return false
	}
	if err := s.notifs.Create(ctx, n); err != nil {
		slog.Error("failed to create notification", "type", n.Type, "user_id", n.UserID, "repo_id", n.RepoID, "error", err)
		return false
	}
	return true
}

// canSeeSubject is read access to the repo plus, for an issue, the private-issue rule: a row carries the issue's title.
func (s *NotificationService) canSeeSubject(ctx context.Context, repo *model.Repository, userID int64, kind string, number int64) bool {
	if !s.repos.CanRead(ctx, repo, &userID) {
		return false
	}
	if kind != model.ThreadKindIssue {
		return true
	}
	hidden, err := s.notifs.IssueHiddenFrom(ctx, repo.ID, number, userID)
	if err != nil {
		slog.Error("failed to check issue visibility", "user_id", userID, "repo_id", repo.ID, "number", number, "error", err)
		return false
	}
	return !hidden
}

// notifyThread sends n to everyone following one thread: its author, its
// subscribed users and, if withWatchers, the repo's non-ignoring watchers. The
// actor and users who muted the thread are left out. Email goes only to the
// author and to users with a subscribed row, so a bare watcher gets the
// in-app copy and the digest.
func (s *NotificationService) notifyThread(ctx context.Context, repo *model.Repository, n *model.Notification, kind string, authorID int64, withWatchers bool) {
	n.SubjectKind = kind
	var muted, subscribed []int64
	if s.threads != nil {
		var err error
		if muted, err = s.threads.MutedUsers(ctx, n.RepoID, kind, n.SubjectID); err != nil {
			slog.Error("notifyThread: failed to list muted users", "repo_id", n.RepoID, "kind", kind, "number", n.SubjectID, "error", err)
			return
		}
		if subscribed, err = s.threads.SubscribedUsers(ctx, n.RepoID, kind, n.SubjectID); err != nil {
			slog.Error("notifyThread: failed to list subscribers", "repo_id", n.RepoID, "kind", kind, "number", n.SubjectID, "error", err)
			return
		}
	}
	var watchers []int64
	if withWatchers && s.watches != nil {
		var err error
		if watchers, err = s.watches.ListWatchersByRepo(ctx, n.RepoID, ""); err != nil {
			slog.Error("notifyThread: failed to list watchers", "repo_id", n.RepoID, "error", err)
			return
		}
	}

	emailed := map[int64]bool{authorID: true}
	for _, uid := range subscribed {
		emailed[uid] = true
	}
	skip := map[int64]bool{n.ActorID: true}
	for _, uid := range muted {
		skip[uid] = true
	}
	for _, uid := range slices.Concat([]int64{authorID}, subscribed, watchers) {
		if skip[uid] {
			continue
		}
		skip[uid] = true
		recipient := *n
		recipient.UserID = uid
		if s.create(ctx, repo, &recipient) && emailed[uid] {
			s.sendEmailAsync(recipient)
		}
	}
}

func (s *NotificationService) sendEmailAsync(notif model.Notification) {
	go func() {
		u, err := s.userSvc.GetByID(context.Background(), notif.UserID)
		if err != nil {
			return
		}
		if err := s.emailSvc.SendNotification(context.Background(), u, &notif); err != nil {
			slog.Error("sendEmailAsync: failed to send notification email", "user_id", notif.UserID, "notif_type", notif.Type, "error", err)
		}
	}()
}

func (s *NotificationService) List(ctx context.Context, userID int64) ([]model.Notification, error) {
	return s.notifs.ListByUser(ctx, userID)
}

const NotificationsPerPage = 25

// NotificationPage is one page of inbox rows, one per thread, plus the thread counts the filter sidebar shows.
type NotificationPage struct {
	Items  []model.NotificationGroup
	Filter string
	Reason string // empty for any
	Repo   string // "owner/name"; empty for any
	Text   string
	// Repos are the Repository menu's choices, most recently active first.
	Repos       []string
	Page        int
	TotalPages  int
	Total       int // matching Filter and Reason
	InboxCount  int
	UnreadCount int
	ReadCount   int
	SavedCount  int
	// All is each tab's size without the reason, repository and text, so a search with no hits still says what it
	// searched; it equals the counts above when nothing filters.
	All NotifTabCounts
}

type NotifTabCounts struct {
	Inbox, Unread, Read, Saved int
}

// Filtered reports whether a reason, repository or text narrows the tabs.
func (p NotificationPage) Filtered() bool {
	return p.Reason != "" || p.Repo != "" || p.Text != ""
}

var notifReasons = []string{store.NotifReasonMention, store.NotifReasonReviewRequested, store.NotifReasonAssigned, store.NotifReasonSubscribed}

func normalizeInbox(f store.NotifFilter) store.NotifFilter {
	if f.State != store.NotifFilterUnread && f.State != store.NotifFilterRead && f.State != store.NotifFilterSaved {
		f.State = store.NotifFilterInbox
	}
	if !slices.Contains(notifReasons, f.Reason) {
		f.Reason = ""
	}
	f.Repo, f.Text = strings.TrimSpace(f.Repo), strings.TrimSpace(f.Text)
	return f
}

// bulkChunk keeps one statement under Postgres's bind-parameter limit when a bulk action spans every page.
const bulkChunk = 1000

func inChunks(ids []int64, fn func([]int64) error) error {
	for len(ids) > 0 {
		n := min(len(ids), bulkChunk)
		if err := fn(ids[:n]); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

// MatchingIDs returns one notification id per inbox row matching f, across all pages.
func (s *NotificationService) MatchingIDs(ctx context.Context, userID int64, f store.NotifFilter) ([]int64, error) {
	return s.notifs.ThreadHeadIDs(ctx, userID, normalizeInbox(f))
}

const MaxInboxRepos = 50

// ListPage returns the requested page of userID's inbox rows. An unknown state means the inbox, an unknown reason means
// any, and a page past the end clamps to the last page. The counts follow the reason, repository and text, and a thread
// with read and unread notifications counts under both Unread and Read.
func (s *NotificationService) ListPage(ctx context.Context, userID int64, f store.NotifFilter, page int) (NotificationPage, error) {
	f = normalizeInbox(f)
	p := NotificationPage{Filter: f.State, Reason: f.Reason, Repo: f.Repo, Text: f.Text}
	counts, err := s.tabCounts(ctx, userID, f)
	if err != nil {
		return NotificationPage{}, err
	}
	p.InboxCount, p.UnreadCount, p.ReadCount, p.SavedCount = counts.Inbox, counts.Unread, counts.Read, counts.Saved
	p.All = counts
	if p.Filtered() {
		if p.All, err = s.tabCounts(ctx, userID, store.NotifFilter{}); err != nil {
			return NotificationPage{}, err
		}
	}
	switch f.State {
	case store.NotifFilterUnread:
		p.Total = p.UnreadCount
	case store.NotifFilterRead:
		p.Total = p.ReadCount
	case store.NotifFilterSaved:
		p.Total = p.SavedCount
	default:
		p.Total = p.InboxCount
	}
	p.TotalPages = max(1, (p.Total+NotificationsPerPage-1)/NotificationsPerPage)
	p.Page = min(max(page, 1), p.TotalPages)
	if p.Items, err = s.notifs.ListThreadPage(ctx, userID, f, NotificationsPerPage, (p.Page-1)*NotificationsPerPage); err != nil {
		return NotificationPage{}, err
	}
	if p.Repos, err = s.notifs.Repos(ctx, userID, MaxInboxRepos); err != nil {
		return NotificationPage{}, err
	}
	return p, nil
}

// tabCounts counts userID's inbox rows under each state tab for f's reason, repository and text.
func (s *NotificationService) tabCounts(ctx context.Context, userID int64, f store.NotifFilter) (NotifTabCounts, error) {
	var c NotifTabCounts
	for state, n := range map[string]*int{store.NotifFilterInbox: &c.Inbox, store.NotifFilterUnread: &c.Unread, store.NotifFilterRead: &c.Read, store.NotifFilterSaved: &c.Saved} {
		f.State = state
		var err error
		if *n, err = s.notifs.CountThreads(ctx, userID, f); err != nil {
			return NotifTabCounts{}, err
		}
	}
	return c, nil
}

// MarkDone marks userID's notifications among ids read, each with the older notifications on its
// thread: the inbox row it stands for. Ids that aren't userID's are ignored.
func (s *NotificationService) MarkDone(ctx context.Context, userID int64, ids []int64) error {
	return inChunks(ids, func(c []int64) error { return s.notifs.MarkDone(ctx, userID, c) })
}

// MarkUnread marks userID's notifications among ids unread. Ids that aren't userID's are ignored.
func (s *NotificationService) MarkUnread(ctx context.Context, userID int64, ids []int64) error {
	return inChunks(ids, func(c []int64) error { return s.notifs.MarkUnread(ctx, userID, c) })
}

// SaveThreads stars the thread behind each of userID's notifications among ids, so the read-notification sweep keeps it.
// Ids that aren't userID's, and rows with no thread, are ignored.
func (s *NotificationService) SaveThreads(ctx context.Context, userID int64, ids []int64) error {
	return inChunks(ids, func(c []int64) error { return s.notifs.SaveThreads(ctx, userID, c) })
}

// UnsaveThreads removes the star SaveThreads set.
func (s *NotificationService) UnsaveThreads(ctx context.Context, userID int64, ids []int64) error {
	return inChunks(ids, func(c []int64) error { return s.notifs.UnsaveThreads(ctx, userID, c) })
}

// MuteThreads mutes each thread behind userID's notifications among ids and marks all of those
// threads' unread notifications read. Ids that aren't userID's, and rows with no thread, are ignored.
// The repo watch is untouched.
func (s *NotificationService) MuteThreads(ctx context.Context, userID int64, ids []int64) error {
	if s.threads == nil {
		return errors.New("mute threads: thread subscriptions not configured")
	}
	return inChunks(ids, func(c []int64) error {
		threads, err := s.notifs.ThreadsOf(ctx, userID, c)
		if err != nil {
			return err
		}
		for _, t := range threads {
			if err := s.threads.Set(ctx, userID, t.RepoID, t.Kind, t.Number, model.ThreadStateMuted); err != nil {
				return err
			}
		}
		return s.notifs.MarkThreadsRead(ctx, userID, c)
	})
}

func (s *NotificationService) ListUnreadForDigest(ctx context.Context, u *model.User, mode string) ([]model.Notification, error) {
	notifs, err := s.notifs.ListUnreadReadable(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(notifs, func(n model.Notification) bool { return !wantsEmail(u, n.Type, mode) }), nil
}

func (s *NotificationService) CountUnread(ctx context.Context, userID int64) (int, error) {
	return s.notifs.CountUnread(ctx, userID)
}

func (s *NotificationService) MarkRead(ctx context.Context, id, userID int64) error {
	return s.notifs.MarkRead(ctx, id, userID)
}

func (s *NotificationService) MarkAllRead(ctx context.Context, userID int64) error {
	return s.notifs.MarkAllRead(ctx, userID)
}

func (s *NotificationService) NotifyIssueComment(ctx context.Context, repo model.Repository, issue model.Issue, actorID int64, actorName string) {
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifIssueComment,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(issue.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/issues/%d", repo.OwnerName, repo.Name, issue.Number),
		SubjectTitle: issue.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindIssue, issue.AuthorID, true)
}

func (s *NotificationService) NotifyPRComment(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string) {
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifPRComment,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(pr.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number),
		SubjectTitle: pr.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindPull, pr.AuthorID, true)
}

func (s *NotificationService) NotifyIssueStateChange(ctx context.Context, repo model.Repository, issue model.Issue, actorID int64, actorName string) {
	notifType := model.NotifIssueClosed
	if issue.State == model.IssueStateOpen {
		notifType = model.NotifIssueReopened
	}
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         notifType,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(issue.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/issues/%d", repo.OwnerName, repo.Name, issue.Number),
		SubjectTitle: issue.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindIssue, issue.AuthorID, true)
}

func (s *NotificationService) NotifyPRReview(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string) {
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifPRReview,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(pr.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number),
		SubjectTitle: pr.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindPull, pr.AuthorID, true)
}

// NotifyMention fires a mention notification for mentionedUserID and
// subscribes them to the thread. It ignores a mute: a mention is addressed to
// the user. Silent if actorID == mentionedUserID.
func (s *NotificationService) NotifyMention(ctx context.Context, repo model.Repository, actorID int64, actorName string, mentionedUserID int64, kind string, subjectNumber int, subjectURL, subjectTitle string) {
	if actorID == mentionedUserID {
		return
	}
	n := &model.Notification{
		UserID:       mentionedUserID,
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifMention,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(subjectNumber),
		SubjectURL:   subjectURL,
		SubjectTitle: subjectTitle,
		SubjectKind:  kind,
	}
	if !s.create(ctx, &repo, n) {
		return
	}
	if s.threads != nil {
		if err := s.threads.SubscribeOnMention(ctx, mentionedUserID, repo.ID, kind, int64(subjectNumber)); err != nil {
			slog.Error("NotifyMention: failed to subscribe", "user_id", mentionedUserID, "repo_id", repo.ID, "error", err)
		}
	}
	s.sendEmailAsync(*n)
}

func (s *NotificationService) NotifyPRStateChange(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string) {
	// There is no reopened type for pull requests; telling subscribers "closed" on a reopen would be wrong.
	if pr.State == model.PRStateOpen {
		return
	}
	notifType := model.NotifPRClosed
	if pr.State == model.PRStateMerged {
		notifType = model.NotifPRMerged
	}
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         notifType,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(pr.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number),
		SubjectTitle: pr.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindPull, pr.AuthorID, true)
}

// NotifyRepoTransfer tells t's recipient that a repository awaits their answer.
// It skips create's read check: the recipient can't read a private repo until
// they accept it.
func (s *NotificationService) NotifyRepoTransfer(ctx context.Context, t model.RepoTransfer) {
	n := &model.Notification{
		UserID:     t.RecipientID,
		ActorID:    t.RequesterID,
		ActorName:  t.RequesterName,
		Type:       model.NotifRepoTransfer,
		RepoID:     t.RepoID,
		RepoName:   t.RepoName,
		OwnerName:  t.OwnerName,
		SubjectID:  t.ID,
		SubjectURL: "/repos/transfers",
	}
	if err := s.notifs.Create(ctx, n); err != nil {
		slog.Error("NotifyRepoTransfer: failed to create notification", "user_id", n.UserID, "repo_id", n.RepoID, "error", err)
	} else {
		s.sendEmailAsync(*n)
	}
}

// NotifyDiscussionReply tells the discussion's author and subscribers. Watchers
// are not told: discussion replies never reached them.
func (s *NotificationService) NotifyDiscussionReply(ctx context.Context, repo model.Repository, discussion model.Discussion, actorID int64, actorName string) {
	n := &model.Notification{
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifDiscussionReply,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(discussion.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/discussions/%d", repo.OwnerName, repo.Name, discussion.Number),
		SubjectTitle: discussion.Title,
	}
	s.notifyThread(ctx, &repo, n, model.ThreadKindDiscussion, discussion.AuthorID, false)
}

// notifyAddressed sends n to n.UserID alone, unless they are the actor. A review request or an assignment is
// addressed to the user, like a mention, so it ignores a mute on the thread.
func (s *NotificationService) notifyAddressed(ctx context.Context, repo *model.Repository, n *model.Notification) {
	if n.UserID == n.ActorID {
		return
	}
	if s.create(ctx, repo, n) {
		s.sendEmailAsync(*n)
	}
}

// NotifyReviewRequested tells reviewerID that the actor asked for their review on pr.
func (s *NotificationService) NotifyReviewRequested(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string, reviewerID int64) {
	s.notifyAddressed(ctx, &repo, &model.Notification{
		UserID:       reviewerID,
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifReviewRequested,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(pr.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number),
		SubjectTitle: pr.Title,
		SubjectKind:  model.ThreadKindPull,
	})
}

// NotifyAutoMergeDisabled tells armerID that the actor's settings change turned off the auto-merge they armed on pr.
func (s *NotificationService) NotifyAutoMergeDisabled(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string, armerID int64) {
	s.notifyAddressed(ctx, &repo, &model.Notification{
		UserID:       armerID,
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifAutoMergeDisabled,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(pr.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number),
		SubjectTitle: pr.Title,
		SubjectKind:  model.ThreadKindPull,
	})
}

// NotifyAssigned tells assigneeID that the actor assigned them to an issue or pull request; kind is
// model.ThreadKindIssue or ThreadKindPull.
func (s *NotificationService) NotifyAssigned(ctx context.Context, repo model.Repository, kind string, number int, title string, actorID int64, actorName string, assigneeID int64) {
	segment := "issues"
	if kind == model.ThreadKindPull {
		segment = "pulls"
	}
	s.notifyAddressed(ctx, &repo, &model.Notification{
		UserID:       assigneeID,
		ActorID:      actorID,
		ActorName:    actorName,
		Type:         model.NotifAssigned,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(number),
		SubjectURL:   fmt.Sprintf("/%s/%s/%s/%d", repo.OwnerName, repo.Name, segment, number),
		SubjectTitle: title,
		SubjectKind:  kind,
	})
}

// NotifyFollowed tells followeeID that the follower started following them. It names a person, not a repository or a
// thread, so it skips the read check and can't be unsubscribed from.
func (s *NotificationService) NotifyFollowed(ctx context.Context, followeeID, followerID int64, followerName string) {
	if followeeID == followerID {
		return
	}
	n := model.Notification{
		UserID:     followeeID,
		ActorID:    followerID,
		ActorName:  followerName,
		Type:       model.NotifFollowed,
		SubjectID:  followerID,
		SubjectURL: "/" + followerName,
	}
	if err := s.notifs.Create(ctx, &n); err != nil {
		slog.Error("NotifyFollowed: failed to create notification", "user_id", followeeID, "error", err)
		return
	}
	s.sendEmailAsync(n)
}
