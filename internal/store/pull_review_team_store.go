package store

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var memberReviewed = `EXISTS (SELECT 1 FROM pull_reviews r JOIN team_members m ON m.user_id = r.author_id
	WHERE r.pull_id = rt.pull_id AND m.team_id = rt.team_id AND r.state <> 'requested' AND ` + reviewCounts("r") + `)`

func (s *PullReviewStore) RequestTeam(ctx context.Context, pullID, teamID, requestedBy int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO pull_review_requested_teams (pull_id, team_id, requested_by) VALUES ($1, $2, $3)
		 ON CONFLICT DO NOTHING`, pullID, teamID, nullID(requestedBy))
	if err != nil {
		return false, fmt.Errorf("request team review: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *PullReviewStore) RemoveTeamRequest(ctx context.Context, pullID, teamID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM pull_review_requested_teams WHERE pull_id = $1 AND team_id = $2`, pullID, teamID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *PullReviewStore) ListTeamRequests(ctx context.Context, pullID int64) ([]model.PullTeamReview, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.slug, t.name, `+memberReviewed+`, rt.created_at
		   FROM pull_review_requested_teams rt JOIN teams t ON t.id = rt.team_id
		  WHERE rt.pull_id = $1 ORDER BY rt.created_at ASC, t.name ASC`, pullID)
	if err != nil {
		return nil, fmt.Errorf("list team review requests: %w", err)
	}
	defer rows.Close()
	var out []model.PullTeamReview
	for rows.Next() {
		var t model.PullTeamReview
		if err := rows.Scan(&t.TeamID, &t.Slug, &t.Name, &t.Reviewed, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// A pull's author is never asked to review their own pull request, so their teams' requests don't wait on them.
var awaitingTeamRequests = ` FROM pull_review_requested_teams rt
	JOIN team_members tm ON tm.team_id = rt.team_id JOIN pull_requests p ON p.id = rt.pull_id
	WHERE tm.user_id = $1 AND NOT ` + isPullAuthor("p", "$1") + ` AND NOT ` + memberReviewed

var awaitingUserRequests = ` FROM pull_reviews rv JOIN pull_requests p ON p.id = rv.pull_id
	WHERE rv.author_id = $1 AND rv.state = 'requested' AND NOT ` + isPullAuthor("p", "$1")
