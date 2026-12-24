package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type SeedStore struct{ db *sql.DB }

func NewSeedStore(db *sql.DB) *SeedStore { return &SeedStore{db: db} }

// SpreadTimes moves seeded rows into the two weeks before now. The services stamp everything with the current time, which
// leaves every "waiting since" and day group identical. Events keep their order within a repository.
func (s *SeedStore) SpreadTimes(ctx context.Context, now time.Time) error {
	const hoursAgo = `$1::timestamptz - make_interval(hours => (%s)::int)`
	waiting := fmt.Sprintf(hoursAgo, `(%s * 37) %% 144`)
	for _, q := range []string{
		`UPDATE events e SET created_at = $1::timestamptz - make_interval(hours => (COALESCE(o.repo_id, 0) % 30)::int)
			   - 12 * INTERVAL '1 day' * power(o.place::float / o.total, 2)
			 FROM (SELECT id, repo_id, row_number() OVER (PARTITION BY repo_id ORDER BY id DESC) - 1 AS place,
			              count(*) OVER (PARTITION BY repo_id) AS total FROM events) o
			 WHERE o.id = e.id`,
		`UPDATE issue_assignees SET created_at = ` + fmt.Sprintf(waiting, "issue_id"),
		`UPDATE pull_assignees SET created_at = ` + fmt.Sprintf(waiting, "pull_id"),
		`UPDATE comments SET created_at = ` + fmt.Sprintf(waiting, "id") + ` WHERE id IN (SELECT comment_id FROM mentions)`,
		`UPDATE pull_reviews SET created_at = ` + fmt.Sprintf(waiting, "pull_id") + ` WHERE state = 'requested'`,
		`UPDATE repositories SET updated_at = ` + fmt.Sprintf(waiting, "id"),
		`UPDATE issues SET updated_at = ` + fmt.Sprintf(waiting, "id") + `, created_at = ` + fmt.Sprintf(waiting, "id") + ` - INTERVAL '6 days' WHERE state = 'open'`,
		`UPDATE pull_requests SET updated_at = ` + fmt.Sprintf(waiting, "id") + `, created_at = ` + fmt.Sprintf(waiting, "id") + ` - INTERVAL '6 days' WHERE state = 'open'`,
	} {
		if _, err := s.db.ExecContext(ctx, q, now); err != nil {
			return fmt.Errorf("seed spread times: %w", err)
		}
	}
	return nil
}
