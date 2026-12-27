package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type EventStore struct{ db *sql.DB }

func NewEventStore(db *sql.DB) *EventStore { return &EventStore{db: db} }

// pullOf returns the number of the pull request that an event is about, or nil.
func pullOf(e *model.Event) *int {
	var about struct {
		Number *int
		Kind   string
	}
	if json.Unmarshal(e.Payload, &about) != nil {
		return nil
	}
	switch e.EventType {
	case model.EventPROpened, model.EventPRMerged, model.EventPRClosed:
		return about.Number
	case model.EventComment:
		if about.Kind == "pull" {
			return about.Number
		}
	}
	return nil
}

// Record drops an event about a private pull request and leaves e.ID at 0: the feed has one text for all its readers.
func (s *EventStore) Record(ctx context.Context, e *model.Event) error {
	var repoID *int64
	if e.RepoID != nil {
		repoID = e.RepoID
	}
	payload := e.Payload
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO events (actor_id, actor_name, repo_id, repo_name, owner_name, event_type, payload)
		 SELECT $1::bigint, $2, $3::bigint, $4, $5, $6, $7::jsonb
		 WHERE NOT EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = $3::bigint AND p.number = $8::int
		                     AND (p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL))
		 RETURNING id`,
		e.ActorID, e.ActorName, repoID, e.RepoName, e.OwnerName, e.EventType, payload, pullOf(e),
	).Scan(&e.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("event record: %w", err)
	}
	return nil
}

// issueInvolvementEvents and pullInvolvementEvents restrict results to repositories the user can read, so the
// personalised feed never surfaces private-repo activity, including raw comment-body snippets, to users without access.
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
		`SELECT e.id, e.actor_id, e.actor_name, e.repo_id, e.repo_name, e.owner_name, e.event_type, e.payload, e.created_at
		 FROM events e
		 WHERE e.repo_id IN (
		     SELECT w.repo_id FROM watches w
		     JOIN repositories wr ON wr.id = w.repo_id
		     WHERE w.user_id = $1 AND w.level != 'ignoring'
		       AND `+readableBy("wr", "$1")+`
		     UNION
		     SELECT r.id FROM repositories r WHERE `+ownedBy("r", "$1")+`
		 )
		 OR e.id IN (`+issueInvolvementEvents+`)
		 OR e.id IN (`+pullInvolvementEvents+`)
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
		`SELECT id, actor_id, actor_name, repo_id, repo_name, owner_name, event_type, payload, created_at
		 FROM events WHERE repo_id = $1
		 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
		repoID, pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("event list by repo: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

type PushedBranch struct {
	OwnerName, RepoName, DefaultBranch, Branch string
	PushedAt                                   time.Time
}

// ListUnproposedPushes returns the branches the user pushed since then, newest first, that no pull request in any state
// has as its head. A branch may no longer exist: only the repository on disk knows.
func (s *EventStore) ListUnproposedPushes(ctx context.Context, userID int64, since time.Time, limit int) ([]PushedBranch, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.owner_name, r.name, r.default_branch, e.payload->>'branch' AS branch, MAX(e.created_at) AS pushed_at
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
		if err := rows.Scan(&b.OwnerName, &b.RepoName, &b.DefaultBranch, &b.Branch, &b.PushedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Private-repo events are excluded so this is safe to call from public profile pages.
func (s *EventStore) ListByActor(ctx context.Context, actorID int64, page, pageSize int) ([]model.Event, error) {
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.actor_id, e.actor_name, e.repo_id, e.repo_name, e.owner_name, e.event_type, e.payload, e.created_at
		 FROM events e
		 LEFT JOIN repositories r ON r.id = e.repo_id
		 WHERE e.actor_id = $1
		   AND (r.id IS NULL OR r.private = false)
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
		`SELECT e.id, e.actor_id, e.actor_name, e.repo_id, e.repo_name, e.owner_name, e.event_type, e.payload, e.created_at
		 FROM events e
		 WHERE e.repo_id IN (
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
		`SELECT id, actor_id, actor_name, repo_id, repo_name, owner_name, event_type, payload, created_at
		 FROM events WHERE actor_id = $1
		 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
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
		    WHERE e.repo_id IN (
		        SELECT w.repo_id FROM watches w
		        JOIN repositories wr ON wr.id = w.repo_id
		        WHERE w.user_id = $1 AND w.level != 'ignoring'
		          AND `+readableBy("wr", "$1")+`
		        UNION
		        SELECT r.id FROM repositories r WHERE `+ownedBy("r", "$1")+`
		    )
		    OR e.id IN (`+issueInvolvementEvents+`)
		    OR e.id IN (`+pullInvolvementEvents+`)),
		   (SELECT COUNT(*) FROM events WHERE actor_id = $1),
		   (SELECT COUNT(*) FROM events e
		    WHERE e.repo_id IN (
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
		if err := rows.Scan(&e.ID, &e.ActorID, &e.ActorName, &repoID, &e.RepoName, &e.OwnerName, &e.EventType, &e.Payload, &e.CreatedAt); err != nil {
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
