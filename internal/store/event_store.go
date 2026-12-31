package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type EventStore struct{ db *sql.DB }

func NewEventStore(db *sql.DB) *EventStore { return &EventStore{db: db} }

// subjectOf returns the number of the issue or of the pull request that an event is about, or nil for both.
func subjectOf(e *model.Event) (issue, pull *int) {
	var about struct {
		Number *int
		Kind   string
	}
	if json.Unmarshal(e.Payload, &about) != nil {
		return nil, nil
	}
	switch e.EventType {
	case model.EventIssueOpened, model.EventIssueClosed:
		return about.Number, nil
	case model.EventPROpened, model.EventPRMerged, model.EventPRClosed:
		return nil, about.Number
	case model.EventComment:
		if about.Kind == "pull" {
			return nil, about.Number
		}
		return about.Number, nil
	}
	return nil, nil
}

// Record drops an event about a private pull request, a push to a branch that is private or was since
// e.CreatedAt, or about an item or comment deleted since, and leaves e.ID at 0.
func (s *EventStore) Record(ctx context.Context, e *model.Event) error {
	payload := e.Payload
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	issue, pull := subjectOf(e)
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO events (actor_id, actor_name, repo_id, repo_name, owner_name, event_type, payload, issue_id, comment_id, pull_id)
		 SELECT $1::bigint, $2, $3::bigint, $4, $5, $6::text, $7::jsonb,
		        (SELECT i.id FROM issues i WHERE i.repo_id = $3::bigint AND i.number = $9::int), $10::bigint,
		        (SELECT p.id FROM pull_requests p WHERE p.repo_id = $3::bigint AND p.number = $8::int)
		 WHERE NOT EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = $3::bigint AND p.number = $8::int
		                     AND (p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL))
		   AND ($6 <> 'push' OR NOT EXISTS (SELECT 1 FROM private_branches b WHERE b.repo_id = $3::bigint
		                     AND b.name = $7::jsonb->>'branch' AND (b.deleted_at IS NULL OR b.deleted_at > COALESCE($11::timestamptz, NOW()))))
		   AND ($9::int IS NULL OR EXISTS (SELECT 1 FROM issues i WHERE i.repo_id = $3::bigint AND i.number = $9::int))
		   AND ($8::int IS NULL OR EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = $3::bigint AND p.number = $8::int))
		 RETURNING id`,
		e.ActorID, e.ActorName, e.RepoID, e.RepoName, e.OwnerName, e.EventType, payload, pull, issue, e.CommentID, sql.NullTime{Time: e.CreatedAt, Valid: !e.CreatedAt.IsZero()},
	).Scan(&e.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && slices.Contains([]string{"events_comment_id_fkey", "events_issue_id_fkey", "events_pull_id_fkey"}, pgErr.ConstraintName) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("event record: %w", err)
	}
	return nil
}

// Comment text and titles are read from their source, so that an edit reaches the feed. Comment text isn't stored at all.
const eventCols = `e.id, e.actor_id, e.actor_name, e.repo_id, e.repo_name, e.owner_name, e.event_type, e.comment_id,
	CASE WHEN e.event_type IN ('issue_opened', 'issue_closed')
	     THEN e.payload || COALESCE((SELECT jsonb_build_object('title', ti.title) FROM issues ti WHERE ti.id = e.issue_id), '{}')
	     WHEN e.event_type IN ('pr_opened', 'pr_merged', 'pr_closed')
	     THEN e.payload || COALESCE((SELECT jsonb_build_object('title', tp.title) FROM pull_requests tp WHERE tp.id = e.pull_id), '{}')
	     WHEN e.comment_id IS NULL THEN e.payload
	     ELSE e.payload || jsonb_build_object('body', (
	         SELECT CASE WHEN char_length(t.body) > 280 THEN left(t.body, 280) || '…' ELSE t.body END
	         FROM (SELECT btrim(ec.body, E' \t\r\n') AS body FROM comments ec WHERE ec.id = e.comment_id) t))
	END, e.created_at`

// eventShown is the rule every list and count of events shares: the user ID in placeholder u may read the repository of
// event e and see its issue or pull request, and neither the repository nor the comment is deleted. An event whose issue,
// pull request or comment is unknown stays hidden.
func eventShown(e, u string) string {
	return `((` + e + `.repo_id IS NULL
		     OR EXISTS (SELECT 1 FROM repositories er WHERE er.id = ` + e + `.repo_id AND er.deleted_at IS NULL AND ` + readableBy("er", u) + `))
		AND CASE
		    WHEN ` + e + `.event_type IN ('issue_opened', 'issue_closed') THEN
		        EXISTS (SELECT 1 FROM issues ei WHERE ei.id = ` + e + `.issue_id AND ` + issueVisibleTo("ei", u) + `)
		    WHEN ` + e + `.event_type IN ('pr_opened', 'pr_merged', 'pr_closed') THEN
		        EXISTS (SELECT 1 FROM pull_requests ep WHERE ep.id = ` + e + `.pull_id AND ` + pullVisibleTo("ep", u) + `)
		    WHEN ` + e + `.event_type = 'comment' THEN
		        EXISTS (SELECT 1 FROM comments ec WHERE ec.id = ` + e + `.comment_id AND ec.deleted_at IS NULL
		                  AND (EXISTS (SELECT 1 FROM issues ei WHERE ei.id = ec.issue_id AND ` + issueVisibleTo("ei", u) + `)
		                       OR EXISTS (SELECT 1 FROM pull_requests ep WHERE ep.id = ec.pull_id AND ` + pullVisibleTo("ep", u) + `)))
		    ELSE TRUE END)`
}

// issueInvolvementEvents and pullInvolvementEvents restrict results to repositories the user can read, so the
// personalised feed never surfaces private-repo activity to users without access.
// ListForFeed and FeedCounts share these fragments so their predicates cannot drift apart.
var issueInvolvementEvents = `
    SELECT ie.id FROM events ie
    JOIN issues i ON i.repo_id = ie.repo_id AND i.number = (ie.payload->>'number')::int
    JOIN repositories r ON r.id = ie.repo_id
    WHERE (ie.event_type IN ('issue_opened', 'issue_closed')
           OR (ie.event_type = 'comment' AND ie.payload->>'kind' = 'issue'))
      AND (i.author_id = $1
           OR EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = i.id AND ia.user_id = $1)
           OR EXISTS (SELECT 1 FROM mentions m JOIN comments c ON c.id = m.comment_id
                      WHERE c.issue_id = i.id AND m.user_id = $1))
      AND ` + readableBy("r", "$1")

var pullInvolvementEvents = `
    SELECT pe.id FROM events pe
    JOIN pull_requests p ON p.repo_id = pe.repo_id AND p.number = (pe.payload->>'number')::int
    JOIN repositories r ON r.id = pe.repo_id
    WHERE (pe.event_type IN ('pr_opened', 'pr_merged', 'pr_closed')
           OR (pe.event_type = 'comment' AND pe.payload->>'kind' = 'pull'))
      AND (p.author_id = $1
           OR EXISTS (SELECT 1 FROM pull_assignees pa WHERE pa.pull_id = p.id AND pa.user_id = $1)
           OR EXISTS (SELECT 1 FROM pull_reviews prv WHERE prv.pull_id = p.id AND prv.author_id = $1)
           OR EXISTS (SELECT 1 FROM mentions m JOIN comments c ON c.id = m.comment_id
                      WHERE c.pull_id = p.id AND m.user_id = $1))
      AND ` + readableBy("r", "$1")

func (s *EventStore) ListForFeed(ctx context.Context, userID int64, limit, offset int) ([]model.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventCols+`
		 FROM events e
		 WHERE `+eventShown("e", "$1")+` AND (e.repo_id IN (
		     SELECT w.repo_id FROM watches w
		     JOIN repositories wr ON wr.id = w.repo_id
		     WHERE w.user_id = $1 AND w.level != 'ignoring'
		       AND `+readableBy("wr", "$1")+`
		     UNION
		     SELECT r.id FROM repositories r WHERE `+ownedBy("r", "$1")+`
		 )
		 OR e.id IN (`+issueInvolvementEvents+`)
		 OR e.id IN (`+pullInvolvementEvents+`))
		 ORDER BY e.created_at DESC
		 LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list for feed: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

func (s *EventStore) ListByRepo(ctx context.Context, repoID int64, page, pageSize int) ([]model.Event, error) {
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventCols+`
		 FROM events e WHERE e.repo_id = $1 AND `+eventShown("e", "0")+`
		 ORDER BY e.created_at DESC LIMIT $2 OFFSET $3`,
		repoID, pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list by repo: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

type PushedBranch struct {
	RepoID                                     int64
	OwnerName, RepoName, DefaultBranch, Branch string
	PushedAt                                   time.Time
}

// ListUnproposedPushes returns the branches the user pushed since then, newest first, that no pull request in any state
// has as its head. A branch may no longer exist: only the repository on disk knows.
func (s *EventStore) ListUnproposedPushes(ctx context.Context, userID int64, since time.Time, limit int) ([]PushedBranch, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_name, r.name, r.default_branch, e.payload->>'branch' AS branch, MAX(e.created_at) AS pushed_at
		 FROM events e
		 JOIN repositories r ON r.id = e.repo_id
		 WHERE e.actor_id = $1 AND e.event_type = 'push' AND e.created_at >= $2
		   AND r.deleted_at IS NULL AND NOT r.is_archived AND `+readableBy("r", "$1")+`
		   AND COALESCE(e.payload->>'branch', '') NOT IN ('', r.default_branch)
		   AND NOT EXISTS (
		       SELECT 1 FROM pull_requests p
		       WHERE COALESCE(p.head_repo_id, p.repo_id) = r.id AND p.head_branch = e.payload->>'branch')
		 GROUP BY r.id, branch
		 ORDER BY pushed_at DESC
		 LIMIT $3`,
		userID, since, limit)
	if err != nil {
		return nil, fmt.Errorf("event list unproposed pushes: %w", err)
	}
	defer rows.Close()
	var out []PushedBranch
	for rows.Next() {
		var b PushedBranch
		if err := rows.Scan(&b.RepoID, &b.OwnerName, &b.RepoName, &b.DefaultBranch, &b.Branch, &b.PushedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Events of private repos, issues and pull requests are excluded so this is safe to call from public profile pages.
func (s *EventStore) ListByActor(ctx context.Context, actorID int64, page, pageSize int) ([]model.Event, error) {
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventCols+`
		 FROM events e
		 LEFT JOIN repositories r ON r.id = e.repo_id
		 WHERE e.actor_id = $1
		   AND (r.id IS NULL OR r.private = false) AND `+eventShown("e", "0")+`
		 ORDER BY e.created_at DESC LIMIT $2 OFFSET $3`,
		actorID, pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list by actor: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

func (s *EventStore) ListWatching(ctx context.Context, userID int64, limit, offset int) ([]model.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventCols+`
		 FROM events e
		 WHERE `+eventShown("e", "$1")+` AND e.repo_id IN (
		     SELECT w.repo_id FROM watches w
		     JOIN repositories wr ON wr.id = w.repo_id
		     WHERE w.user_id = $1 AND w.level != 'ignoring'
		       AND `+readableBy("wr", "$1")+`
		 )
		 ORDER BY e.created_at DESC
		 LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list watching: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

func (s *EventStore) ListOwnActivity(ctx context.Context, userID int64, limit, offset int) ([]model.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventCols+`
		 FROM events e WHERE e.actor_id = $1 AND `+eventShown("e", "$1")+`
		 ORDER BY e.created_at DESC LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list own activity: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

// The "all" and "watching" predicates mirror ListForFeed and ListWatching respectively.
func (s *EventStore) FeedCounts(ctx context.Context, userID int64) (map[string]int, error) {
	var all, yours, watching int
	err := s.db.QueryRowContext(ctx,
		`SELECT
		   (SELECT COUNT(*) FROM events e
		    WHERE `+eventShown("e", "$1")+` AND (e.repo_id IN (
		        SELECT w.repo_id FROM watches w
		        JOIN repositories wr ON wr.id = w.repo_id
		        WHERE w.user_id = $1 AND w.level != 'ignoring'
		          AND `+readableBy("wr", "$1")+`
		        UNION
		        SELECT r.id FROM repositories r WHERE `+ownedBy("r", "$1")+`
		    )
		    OR e.id IN (`+issueInvolvementEvents+`)
		    OR e.id IN (`+pullInvolvementEvents+`))),
		   (SELECT COUNT(*) FROM events e WHERE e.actor_id = $1 AND `+eventShown("e", "$1")+`),
		   (SELECT COUNT(*) FROM events e
		    WHERE `+eventShown("e", "$1")+` AND e.repo_id IN (
		        SELECT w.repo_id FROM watches w
		        JOIN repositories wr ON wr.id = w.repo_id
		        WHERE w.user_id = $1 AND w.level != 'ignoring'
		          AND `+readableBy("wr", "$1")+`
		    ))`,
		userID,
	).Scan(&all, &yours, &watching)
	if err != nil {
		return nil, fmt.Errorf("event feed counts: %w", err)
	}
	return map[string]int{"all": all, "yours": yours, "watching": watching}, nil
}

func scanEvents(rows *sql.Rows) ([]model.Event, error) {
	var events []model.Event
	for rows.Next() {
		var e model.Event
		var repoID sql.NullInt64
		if err := rows.Scan(&e.ID, &e.ActorID, &e.ActorName, &repoID, &e.RepoName, &e.OwnerName, &e.EventType, &e.CommentID, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		if repoID.Valid {
			v := repoID.Int64
			e.RepoID = &v
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// events.payload is left as recorded.
func renameEventText(ctx context.Context, x dbExec, repoID int64, ownerName, repoName string) error {
	if _, err := x.ExecContext(ctx,
		`UPDATE events SET owner_name = $2, repo_name = $3
		 WHERE repo_id = $1 AND (owner_name <> $2 OR repo_name <> $3)`,
		repoID, ownerName, repoName,
	); err != nil {
		return fmt.Errorf("rename event text: %w", err)
	}
	return nil
}
