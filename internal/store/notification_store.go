package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const notificationCols = `id, user_id, actor_id, actor_name, type, COALESCE(repo_id, 0), repo_name, owner_name, subject_id, subject_url, subject_title, COALESCE(subject_kind, ''), read, created_at`

const (
	NotifFilterInbox  = "inbox"
	NotifFilterUnread = "unread"
	NotifFilterRead   = "read"
	NotifFilterSaved  = "saved"
)

// DECISION(filter-sql): always a fixed SQL fragment, never one built from input, which would allow SQL injection.
// Remove only if the queries that use it stop concatenating it.
func filterClause(filter string) string {
	switch filter {
	case NotifFilterUnread:
		return " AND read = FALSE"
	case NotifFilterRead:
		return " AND read = TRUE"
	case NotifFilterSaved:
		return " AND " + savedThread("n")
	}
	return ""
}

const (
	NotifReasonMention         = "mention"
	NotifReasonReviewRequested = "review_requested"
	NotifReasonAssigned        = "assigned"
	NotifReasonSubscribed      = "subscribed"
)

// Mention is a property of the notification; the others are the user's standing on the thread now, not when the
// notification was sent.
// DECISION(reason-sql): always a fixed SQL fragment, never one built from input, which would allow SQL injection.
// Remove only if the queries that use it stop concatenating it.
func reasonClause(reason string) string {
	switch reason {
	case NotifReasonMention:
		return ` AND n.type = 'mention'`
	case NotifReasonReviewRequested:
		return ` AND n.subject_kind = 'pull' AND EXISTS (SELECT 1 FROM pull_requests p
		   JOIN pull_reviews rv ON rv.pull_id = p.id AND rv.author_id = n.user_id AND rv.state = 'requested'
		   WHERE p.repo_id = n.repo_id AND p.number = n.subject_id)`
	case NotifReasonAssigned:
		return ` AND (n.subject_kind = 'issue' AND EXISTS (SELECT 1 FROM issues i
		   JOIN issue_assignees a ON a.issue_id = i.id AND a.user_id = n.user_id
		   WHERE i.repo_id = n.repo_id AND i.number = n.subject_id)
		 OR n.subject_kind = 'pull' AND EXISTS (SELECT 1 FROM pull_requests p
		   JOIN pull_assignees a ON a.pull_id = p.id AND a.user_id = n.user_id
		   WHERE p.repo_id = n.repo_id AND p.number = n.subject_id))`
	case NotifReasonSubscribed:
		return ` AND EXISTS (SELECT 1 FROM thread_subscriptions ts
		   WHERE ts.user_id = n.user_id AND ts.repo_id = n.repo_id AND ts.kind = n.subject_kind
		     AND ts.number = n.subject_id AND ts.state = 'subscribed')`
	}
	return ""
}

// DECISION(notification-access): checked on every read, not only when a notification is created, since a role or an
// invite can be lost and an issue or a branch made private later. Remove only if losing access deletes the
// notifications.
func subjectVisible(n, u string) string {
	return `NOT EXISTS (SELECT 1 FROM issues si WHERE ` + n + `.subject_kind = 'issue' AND si.repo_id = ` + n + `.repo_id
		AND si.number = ` + n + `.subject_id AND NOT ` + issueVisibleTo("si", u) + `)
	AND NOT EXISTS (SELECT 1 FROM pull_requests sp WHERE ` + n + `.subject_kind = 'pull' AND sp.repo_id = ` + n + `.repo_id
		AND sp.number = ` + n + `.subject_id AND NOT ` + pullVisibleTo("sp", u) + `)
	AND NOT EXISTS (SELECT 1 FROM workflow_runs sr WHERE ` + n + `.type IN ('run_failed', 'deployment_review') AND sr.repo_id = ` + n + `.repo_id
		AND sr.number = ` + n + `.subject_id AND NOT ` + runVisibleTo("sr", u) + `)
	AND (` + n + `.type <> 'branch_invite' OR ` + onInviteList(n+".subject_id", u) + `)`
}

// A transfer still offered to the user stays visible, since they can't read its repository until they accept.
func repoVisible(n, u string) string {
	return `(` + n + `.repo_id IS NULL
		OR EXISTS (SELECT 1 FROM repositories nr WHERE nr.id = ` + n + `.repo_id AND ` + readableBy("nr", u) + `)
		OR ` + n + `.type = 'repo_transfer' AND EXISTS (SELECT 1 FROM repo_transfers nt
			WHERE nt.id = ` + n + `.subject_id AND nt.recipient_id = ` + u + ` AND nt.expires_at > NOW()))`
}

// inboxVisible is the rule every inbox read, count and action shares, so they agree. A hidden row is kept as it was
// and comes back with the access. A revoked token is the user's own, so losing the repository it leaked in must not
// hide that it stopped working.
func inboxVisible(n, u string) string {
	return `(` + subjectVisible(n, u) + ` AND (` + n + `.type = 'token_revoked' OR ` + repoVisible(n, u) + `))`
}

type NotificationStore struct{ db *sql.DB }

func NewNotificationStore(db *sql.DB) *NotificationStore { return &NotificationStore{db: db} }

var ErrNoInbox = errors.New("nobody to notify, or the item was deleted")

func (s *NotificationStore) Create(ctx context.Context, n *model.Notification) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO notifications (user_id, actor_id, actor_name, type, repo_id, repo_name, owner_name, subject_id, subject_url, subject_title, subject_kind)
		 SELECT $1::bigint, $2::bigint, $3, $4, NULLIF($5::bigint, 0), $6, $7, $8::bigint, $9, $10, NULLIF($11, '')
		 WHERE $1::bigint <> actions_bot_user_id() AND `+notDeleted("$5::bigint", "$11::text", "$8::bigint", "$1::bigint", "$2::bigint")+` RETURNING id`,
		n.UserID, n.ActorID, n.ActorName, string(n.Type), n.RepoID, n.RepoName, n.OwnerName, n.SubjectID, n.SubjectURL, n.SubjectTitle, n.SubjectKind,
	).Scan(&n.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoInbox
	}
	if err != nil {
		return fmt.Errorf("notification create: %w", err)
	}
	return nil
}

// Renew puts the notification that the user got about the same thing within the window back at the top of the inbox,
// unread, and says whether there was one. Each offer of a transfer has its own ID, so the repository names the thing there.
func (s *NotificationStore) Renew(ctx context.Context, n *model.Notification, window time.Duration) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET read = FALSE, created_at = NOW(), actor_id = $2::bigint, actor_name = $3, subject_id = $6::bigint, subject_url = $8, subject_title = $9
		 WHERE id = (SELECT id FROM notifications WHERE user_id = $1::bigint AND type = $4 AND repo_id IS NOT DISTINCT FROM NULLIF($5::bigint, 0)
		             AND (subject_id = $6::bigint OR type = 'repo_transfer')
		             AND subject_kind IS NOT DISTINCT FROM NULLIF($7::text, '') AND created_at > NOW() - make_interval(secs => $10) ORDER BY created_at DESC, id DESC LIMIT 1)
		   AND `+notDeleted("$5::bigint", "$7::text", "$6::bigint", "$1::bigint", "$2::bigint"),
		n.UserID, n.ActorID, n.ActorName, string(n.Type), n.RepoID, n.SubjectID, n.SubjectKind, n.SubjectURL, n.SubjectTitle, window.Seconds())
	if err != nil {
		return false, fmt.Errorf("notification renew: %w", err)
	}
	rows, err := res.RowsAffected()
	return rows > 0, err
}

func (s *NotificationStore) ListByUser(ctx context.Context, userID int64) ([]model.Notification, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+notificationCols+`
		 FROM notifications n WHERE user_id = $1 AND `+inboxVisible("n", "$1")+` ORDER BY created_at DESC LIMIT 50`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("notification list by user: %w", err)
	}
	defer rows.Close()
	var notifs []model.Notification
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.ActorID, &n.ActorName, &n.Type, &n.RepoID, &n.RepoName, &n.OwnerName, &n.SubjectID, &n.SubjectURL, &n.SubjectTitle, &n.SubjectKind, &n.Read, &n.CreatedAt); err != nil {
			return nil, err
		}
		notifs = append(notifs, n)
	}
	return notifs, rows.Err()
}

// Counts threads, the number the inbox shows as Unread, so the header bell and the page it opens agree.
func (s *NotificationStore) CountUnread(ctx context.Context, userID int64) (int, error) {
	return s.CountThreads(ctx, userID, NotifFilter{State: NotifFilterUnread})
}

func (s *NotificationStore) MarkRead(ctx context.Context, id, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications n SET read = TRUE WHERE id = $1 AND user_id = $2 AND `+inboxVisible("n", "$2"),
		id, userID,
	)
	return err
}

// For the digest. Unlike the inbox, it leaves out a revoked token whose repository the user can no longer read.
func (s *NotificationStore) ListUnreadReadable(ctx context.Context, userID int64) ([]model.Notification, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT n.id, n.user_id, n.actor_id, n.actor_name, n.type, COALESCE(n.repo_id, 0), n.repo_name, n.owner_name, n.subject_id, n.subject_url, n.subject_title, COALESCE(n.subject_kind, ''), n.read, n.created_at
		 FROM notifications n
		 WHERE n.user_id = $1 AND n.read = FALSE AND `+subjectVisible("n", "$1")+` AND `+repoVisible("n", "$1")+`
		 ORDER BY n.created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("notification list unread readable: %w", err)
	}
	defer rows.Close()
	var notifs []model.Notification
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.ActorID, &n.ActorName, &n.Type, &n.RepoID, &n.RepoName, &n.OwnerName, &n.SubjectID, &n.SubjectURL, &n.SubjectTitle, &n.SubjectKind, &n.Read, &n.CreatedAt); err != nil {
			return nil, err
		}
		notifs = append(notifs, n)
	}
	return notifs, rows.Err()
}

func (s *NotificationStore) MarkAllRead(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications n SET read = TRUE WHERE user_id = $1 AND read = FALSE AND `+inboxVisible("n", "$1"),
		userID,
	)
	return err
}

func inPlaceholders(start int, ids []int64) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = fmt.Sprintf("$%d", start+i)
		args[i] = id
	}
	return strings.Join(ph, ","), args
}

// Also marks a thread's older notifications: the group its inbox row stood for. A newer one, which arrived after the row
// was shown, stays unread.
func (s *NotificationStore) MarkDone(ctx context.Context, userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := inPlaceholders(2, ids)
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications n SET read = TRUE
		 WHERE n.user_id = $1 AND n.read = FALSE AND `+inboxVisible("n", "$1")+` AND EXISTS (
		   SELECT 1 FROM notifications sel
		   WHERE sel.user_id = $1 AND sel.id IN (`+ph+`) AND (sel.id = n.id
		     OR sel.subject_kind IS NOT NULL AND (n.created_at, n.id) < (sel.created_at, sel.id)
		       AND sel.repo_id = n.repo_id AND sel.subject_kind = n.subject_kind AND sel.subject_id = n.subject_id))`,
		append([]any{userID}, args...)...,
	)
	if err != nil {
		return fmt.Errorf("notification mark done: %w", err)
	}
	return nil
}

func (s *NotificationStore) MarkUnread(ctx context.Context, userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := inPlaceholders(2, ids)
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications n SET read = FALSE WHERE user_id = $1 AND id IN (`+ph+`) AND `+inboxVisible("n", "$1"),
		append([]any{userID}, args...)...,
	)
	if err != nil {
		return fmt.Errorf("notification mark unread: %w", err)
	}
	return nil
}

// One id per group ListThreadPage pages through, newest group first: what "select all" stands for when the
// groups outnumber a page.
func (s *NotificationStore) ThreadHeadIDs(ctx context.Context, userID int64, f NotifFilter) ([]int64, error) {
	inner, args := threadRows(f, userID)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM (
		   SELECT DISTINCT ON (repo_id, subject_kind, subject_id, solo) id, created_at
		   FROM (`+inner+`) t
		   ORDER BY repo_id, subject_kind, subject_id, solo, created_at DESC, id DESC
		 ) g
		 ORDER BY created_at DESC, id DESC`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("notification thread heads: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("notification thread heads: scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type NotificationThread struct {
	RepoID int64
	Kind   string
	Number int64
}

func (s *NotificationStore) ThreadsOf(ctx context.Context, userID int64, ids []int64) ([]NotificationThread, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ph, args := inPlaceholders(2, ids)
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT repo_id, subject_kind, subject_id FROM notifications n
		 WHERE user_id = $1 AND subject_kind IS NOT NULL AND id IN (`+ph+`) AND `+inboxVisible("n", "$1")+`
		 ORDER BY repo_id, subject_kind, subject_id`,
		append([]any{userID}, args...)...,
	)
	if err != nil {
		return nil, fmt.Errorf("notification threads: %w", err)
	}
	defer rows.Close()
	var threads []NotificationThread
	for rows.Next() {
		var t NotificationThread
		if err := rows.Scan(&t.RepoID, &t.Kind, &t.Number); err != nil {
			return nil, fmt.Errorf("notification threads: scan: %w", err)
		}
		threads = append(threads, t)
	}
	return threads, rows.Err()
}

func (s *NotificationStore) MarkThreadsRead(ctx context.Context, userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := inPlaceholders(2, ids)
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications n SET read = TRUE
		 WHERE n.user_id = $1 AND n.read = FALSE AND `+inboxVisible("n", "$1")+` AND EXISTS (
		   SELECT 1 FROM notifications sel
		   WHERE sel.user_id = $1 AND sel.id IN (`+ph+`) AND sel.subject_kind IS NOT NULL
		     AND sel.repo_id = n.repo_id AND sel.subject_kind = n.subject_kind AND sel.subject_id = n.subject_id)`,
		append([]any{userID}, args...)...,
	)
	if err != nil {
		return fmt.Errorf("notification mark threads read: %w", err)
	}
	return nil
}

func savedThread(n string) string {
	return `EXISTS (SELECT 1 FROM saved_threads st WHERE st.user_id = ` + n + `.user_id AND st.repo_id = ` + n + `.repo_id
		AND st.kind = ` + n + `.subject_kind AND st.number = ` + n + `.subject_id)`
}

func (s *NotificationStore) SaveThreads(ctx context.Context, userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := inPlaceholders(2, ids)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO saved_threads (user_id, repo_id, kind, number)
		 SELECT DISTINCT user_id, repo_id, subject_kind, subject_id FROM notifications n
		 WHERE user_id = $1 AND subject_kind IS NOT NULL AND id IN (`+ph+`) AND `+inboxVisible("n", "$1")+`
		   AND `+notDeleted("n.repo_id", "n.subject_kind", "n.subject_id", "$1")+`
		 ON CONFLICT DO NOTHING`,
		append([]any{userID}, args...)...)
	if err != nil {
		return fmt.Errorf("notification save threads: %w", err)
	}
	return nil
}

func (s *NotificationStore) UnsaveThreads(ctx context.Context, userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := inPlaceholders(2, ids)
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM saved_threads st USING notifications n
		 WHERE n.user_id = $1 AND n.id IN (`+ph+`) AND st.user_id = n.user_id AND st.repo_id = n.repo_id
		   AND st.kind = n.subject_kind AND st.number = n.subject_id AND `+inboxVisible("n", "$1"),
		append([]any{userID}, args...)...)
	if err != nil {
		return fmt.Errorf("notification unsave threads: %w", err)
	}
	return nil
}

type NotifFilter struct {
	State, Reason, Repo, Text string
}

// solo is the id of a row that names no thread, so it never merges with another.
func threadRows(f NotifFilter, userID int64) (string, []any) {
	args := []any{userID}
	q := `SELECT n.*, CASE WHEN n.subject_kind IS NULL THEN n.id END AS solo
		FROM notifications n WHERE n.user_id = $1 AND ` + inboxVisible("n", "$1") + filterClause(f.State) + reasonClause(f.Reason)
	if f.Repo != "" {
		args = append(args, f.Repo)
		q += ` AND LOWER(n.owner_name || '/' || n.repo_name) = LOWER($` + strconv.Itoa(len(args)) + `)`
	}
	if f.Text != "" {
		args = append(args, "%"+escapeLike(f.Text)+"%")
		p := `$` + strconv.Itoa(len(args))
		q += ` AND (n.subject_title ILIKE ` + p + ` ESCAPE '\' OR (n.owner_name || '/' || n.repo_name) ILIKE ` + p + ` ESCAPE '\'
			OR n.actor_name ILIKE ` + p + ` ESCAPE '\')`
	}
	return q, args
}

// Filter and reason pick the notifications before grouping, so a group counts only its matching ones.
func (s *NotificationStore) ListThreadPage(ctx context.Context, userID int64, f NotifFilter, limit, offset int) ([]model.NotificationGroup, error) {
	inner, args := threadRows(f, userID)
	lim, off := "$"+strconv.Itoa(len(args)+1), "$"+strconv.Itoa(len(args)+2)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+notificationCols+`, count, unread, `+savedThread("g")+` AS saved FROM (
		   SELECT DISTINCT ON (repo_id, subject_kind, subject_id, solo) *,
		     COUNT(*) OVER w AS count, COUNT(*) FILTER (WHERE NOT read) OVER w AS unread
		   FROM (`+inner+`) t
		   WINDOW w AS (PARTITION BY repo_id, subject_kind, subject_id, solo)
		   ORDER BY repo_id, subject_kind, subject_id, solo, created_at DESC, id DESC
		 ) g
		 ORDER BY created_at DESC, id DESC LIMIT `+lim+` OFFSET `+off,
		append(args, limit, offset)...,
	)
	if err != nil {
		return nil, fmt.Errorf("notification list thread page: %w", err)
	}
	defer rows.Close()
	var groups []model.NotificationGroup
	for rows.Next() {
		var g model.NotificationGroup
		if err := rows.Scan(&g.ID, &g.UserID, &g.ActorID, &g.ActorName, &g.Type, &g.RepoID, &g.RepoName, &g.OwnerName, &g.SubjectID, &g.SubjectURL, &g.SubjectTitle, &g.SubjectKind, &g.Read, &g.CreatedAt, &g.Count, &g.Unread, &g.Saved); err != nil {
			return nil, fmt.Errorf("notification list thread page: scan: %w", err)
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func (s *NotificationStore) CountThreads(ctx context.Context, userID int64, f NotifFilter) (int, error) {
	var count int
	inner, args := threadRows(f, userID)
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (SELECT DISTINCT repo_id, subject_kind, subject_id, solo FROM (`+inner+`) t) g`,
		args...,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("notification count threads: %w", err)
	}
	return count, nil
}

func renameNotificationText(ctx context.Context, x dbExec, repoID int64, oldOwner, oldName, newOwner, newName string) error {
	if _, err := x.ExecContext(ctx,
		`UPDATE notifications SET owner_name = $2, repo_name = $3,
		        subject_url = CASE WHEN left(subject_url, length($4::text) + 1) = $4::text || '/'
		                           THEN '/' || $2::text || '/' || $3::text || substr(subject_url, length($4::text) + 1)
		                           ELSE subject_url END
		 WHERE repo_id = $1`,
		repoID, newOwner, newName, "/"+oldOwner+"/"+oldName,
	); err != nil {
		return fmt.Errorf("rename notification text: %w", err)
	}
	return nil
}

// There is no read_at, so age is the notification's own.
func (s *NotificationStore) DeleteReadBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM notifications WHERE id IN (
			SELECT n.id FROM notifications n WHERE n.read AND n.created_at < $1 AND NOT `+savedThread("n")+` LIMIT $2)`, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf("delete old read notifications: %w", err)
	}
	return res.RowsAffected()
}

func (s *NotificationStore) Repos(ctx context.Context, userID int64, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT owner_name || '/' || repo_name FROM notifications n WHERE user_id = $1 AND repo_id IS NOT NULL AND `+inboxVisible("n", "$1")+`
		 GROUP BY owner_name, repo_name ORDER BY MAX(created_at) DESC, 1 LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("notification repos: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, fmt.Errorf("notification repos: scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *NotificationStore) SubjectVisible(ctx context.Context, n *model.Notification) (bool, error) {
	var sees bool
	err := s.db.QueryRowContext(ctx,
		`SELECT `+subjectVisible("n", "$1")+` FROM (SELECT $2::bigint AS repo_id, $3::text AS type, $4::text AS subject_kind, $5::bigint AS subject_id) n`,
		n.UserID, n.RepoID, string(n.Type), n.SubjectKind, n.SubjectID,
	).Scan(&sees)
	return sees, err
}
