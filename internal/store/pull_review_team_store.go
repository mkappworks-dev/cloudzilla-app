package store

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// memberReviewed holds for a pull request (pull_id) and a team (team_id) when any member has submitted a review.
const memberReviewed = `EXISTS (SELECT 1 FROM pull_reviews r JOIN team_members m ON m.user_id = r.author_id
	WHERE r.pull_id = %[1]s.pull_id AND m.team_id = %[1]s.team_id AND r.state <> 'requested')`

// RequestTeam reports whether a request was stored; a team already requested is left as is.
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

// RemoveTeamRequest reports whether a request was there to remove.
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
		`SELECT t.id, t.slug, t.name, `+fmt.Sprintf(memberReviewed, "rt")+`, rt.created_at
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

// awaitingTeamRequests selects the team requests that wait on userID ($1): a team they belong to, no member has
// reviewed yet, and they aren't the pull's author, who is never asked to review their own pull request.
const awaitingTeamRequests = ` FROM pull_review_requested_teams rt
	JOIN team_members tm ON tm.team_id = rt.team_id JOIN pull_requests p ON p.id = rt.pull_id
	WHERE tm.user_id = $1 AND p.author_id <> $1 AND NOT ` + `EXISTS (SELECT 1 FROM pull_reviews r JOIN team_members m ON m.user_id = r.author_id
	WHERE r.pull_id = rt.pull_id AND m.team_id = rt.team_id AND r.state <> 'requested')`
