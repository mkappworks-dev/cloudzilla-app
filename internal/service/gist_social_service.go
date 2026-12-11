package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const maxGistCommentSize = 64 * 1024

var (
	ErrGistForkOwn      = errors.New("you cannot fork your own gist")
	ErrGistCommentEmpty = errors.New("body required")
	ErrGistCommentLong  = errors.New("comment is too long")
)

// GetReadable is Get for viewerID (0 for signed out). A private gist someone else owns reads as missing,
// so its existence doesn't leak.
func (s *GistService) GetReadable(ctx context.Context, id string, viewerID int64) (*model.Gist, []model.GistFile, error) {
	g, files, err := s.gists.Get(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrGistNotFound
		}
		return nil, nil, err
	}
	if !g.Public && g.OwnerID != viewerID {
		return nil, nil, ErrGistNotFound
	}
	return g, files, nil
}

func (s *GistService) SetStar(ctx context.Context, id string, userID int64, starred bool) (model.GistSocial, error) {
	if _, _, err := s.GetReadable(ctx, id, userID); err != nil {
		return model.GistSocial{}, err
	}
	set := s.gists.Unstar
	if starred {
		set = s.gists.Star
	}
	if err := set(ctx, id, userID); err != nil {
		return model.GistSocial{}, err
	}
	return s.gists.Social(ctx, id, userID)
}

func (s *GistService) Social(ctx context.Context, id string, viewerID int64) (model.GistSocial, error) {
	return s.gists.Social(ctx, id, viewerID)
}

func (s *GistService) Fork(ctx context.Context, id string, userID int64, username string) (*model.Gist, error) {
	src, files, err := s.GetReadable(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if src.OwnerID == userID {
		return nil, ErrGistForkOwn
	}
	newID, err := generateGistID()
	if err != nil {
		return nil, fmt.Errorf("gist id generation: %w", err)
	}
	fork := &model.Gist{
		ID:           newID,
		OwnerID:      userID,
		OwnerName:    username,
		Description:  src.Description,
		Public:       src.Public,
		ForkedFromID: &src.ID,
	}
	if err := s.gists.Create(ctx, fork, files); err != nil {
		return nil, fmt.Errorf("gist fork: %w", err)
	}
	return fork, nil
}

func (s *GistService) Comment(ctx context.Context, id string, userID int64, username, body string) (*model.GistComment, error) {
	if _, _, err := s.GetReadable(ctx, id, userID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(body) == "" {
		return nil, ErrGistCommentEmpty
	}
	if len(body) > maxGistCommentSize {
		return nil, ErrGistCommentLong
	}
	c := &model.GistComment{GistID: id, AuthorID: userID, AuthorName: username, Body: body}
	if err := s.gists.CreateComment(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListComments does no access check: callers pass an id they already got from GetReadable.
func (s *GistService) ListComments(ctx context.Context, id string) ([]model.GistComment, error) {
	return s.gists.ListComments(ctx, id)
}
