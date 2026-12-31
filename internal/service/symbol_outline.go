package service

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	outlineWaitingMax = 8
	outlineTimeout    = 10 * time.Second
)

var ErrOutlineBusy = errors.New("too many outlines are waiting")

type outlineTurns struct {
	turn  *semaphore.Weighted
	asked atomic.Int32
}

func (t *outlineTurns) take(ctx context.Context) (done func(), err error) {
	if t.asked.Add(1) > outlineWaitingMax+1 {
		t.asked.Add(-1)
		return nil, ErrOutlineBusy
	}
	if err := t.turn.Acquire(ctx, 1); err != nil {
		t.asked.Add(-1)
		return nil, err
	}
	return func() {
		t.turn.Release(1)
		t.asked.Add(-1)
	}, nil
}

func (s *SymbolService) Outline(ctx context.Context, v RefView, sha, filePath, person string) (*symbols.Outline, error) {
	repo, commit, err := s.commit(ctx, v, sha)
	if err != nil {
		return nil, err
	}
	hash, err := symbolFile(repo, commit, filePath)
	if err != nil {
		return nil, err
	}

	limited, cancel := context.WithTimeout(ctx, outlineTimeout)
	defer cancel()
	outline, err := func() (*symbols.Outline, error) {
		metered, leave, err := s.parseTurn(limited, symbolOutlines, person)
		if err != nil {
			return nil, err
		}
		defer leave()
		done, err := s.outlines.take(limited)
		if err != nil {
			return nil, err
		}
		defer done()
		content, err := readSymbolBlob(repo, hash)
		if errors.Is(err, errSymbolSkip) {
			return nil, symbols.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
		return symbols.OutlineOf(metered, filePath, content)
	}()
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		return nil, ErrOutlineBusy
	}
	return outline, err
}
