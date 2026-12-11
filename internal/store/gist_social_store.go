package store

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *GistStore) Star(ctx context.Context, gistID string, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gist_stars (gist_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, gistID, userID)
	if err != nil {
		return fmt.Errorf("gist star: %w", err)
	}
	return nil
}

func (s *GistStore) Unstar(ctx context.Context, gistID string, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM gist_stars WHERE gist_id = $1 AND user_id = $2`, gistID, userID)
	if err != nil {
		return fmt.Errorf("gist unstar: %w", err)
	}
	return nil
}

// Social returns the star and fork counts of a gist and whether viewerID (0 for none) has starred it.
func (s *GistStore) Social(ctx context.Context, gistID string, viewerID int64) (model.GistSocial, error) {
	var out model.GistSocial
	err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM gist_stars WHERE gist_id = $1),
		       (SELECT COUNT(*) FROM gists WHERE forked_from_id = $1 AND public),
		       EXISTS (SELECT 1 FROM gist_stars WHERE gist_id = $1 AND user_id = $2)`,
		gistID, viewerID,
	).Scan(&out.Stars, &out.Forks, &out.Starred)
	if err != nil {
		return out, fmt.Errorf("gist social: %w", err)
	}
	return out, nil
}

func (s *GistStore) CreateComment(ctx context.Context, c *model.GistComment) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO gist_comments (gist_id, author_id, body) VALUES ($1, $2, $3) RETURNING id, created_at`,
		c.GistID, c.AuthorID, c.Body,
	).Scan(&c.ID, &c.CreatedAt)
	if err != nil {
		return fmt.Errorf("gist comment create: %w", err)
	}
	return nil
}

// ListComments joins users so a renamed author shows under the current name.
func (s *GistStore) ListComments(ctx context.Context, gistID string) ([]model.GistComment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.gist_id, c.author_id, u.username, c.body, c.created_at
		FROM gist_comments c JOIN users u ON u.id = c.author_id
		WHERE c.gist_id = $1 ORDER BY c.id`, gistID)
	if err != nil {
		return nil, fmt.Errorf("gist comments list: %w", err)
	}
	defer rows.Close()
	var out []model.GistComment
	for rows.Next() {
		var c model.GistComment
		if err := rows.Scan(&c.ID, &c.GistID, &c.AuthorID, &c.AuthorName, &c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
