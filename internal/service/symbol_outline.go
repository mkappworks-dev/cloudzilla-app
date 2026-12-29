package service

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/go-git/go-git/v5/plumbing/object"
	"golang.org/x/sync/semaphore"

	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	outlineWaitingMax = 8
	outlineTimeout    = 10 * time.Second // the server gives up on a response after 15
)

var ErrOutlineBusy = errors.New("too many outlines are waiting")

// Outlines take turns before the parser's own slots, so a lookup waits for one of them at most.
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

func (s *SymbolService) Outline(ctx context.Context, v RefView, sha, filePath string) (*symbols.Outline, error) {
	repo, commit, err := s.commit(ctx, v, sha)
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	entry, err := tree.FindEntry(filePath)
	if err != nil {
		return nil, object.ErrFileNotFound
	}
	if _, ok := symbolEntry(entry); !ok {
		return nil, symbols.ErrUnsupported
	}
	// commit.File would read all of a file, however large, to say its size.
	size, err := repo.Storer.EncodedObjectSize(entry.Hash)
	if err != nil {
		return nil, err
	}
	if size > symbols.MaxBytes {
		return nil, symbols.ErrTooLarge
	}

	limited, cancel := context.WithTimeout(ctx, outlineTimeout)
	defer cancel()
	outline, err := func() (*symbols.Outline, error) {
		done, err := s.outlines.take(limited)
		if err != nil {
			return nil, err
		}
		defer done()
		content, err := readSymbolBlob(repo, entry.Hash)
		if errors.Is(err, errSymbolSkip) {
			return nil, symbols.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
		return symbols.OutlineOf(limited, filePath, content)
	}()
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		return nil, ErrOutlineBusy
	}
	return outline, err
}
