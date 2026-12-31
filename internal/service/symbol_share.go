package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	symbolOwnWaiting  = 10
	symbolOwnBuilds   = 5
	symbolShareWindow = time.Minute
	// Everybody together has symbols.MaxParses minutes in a window, so this is a quarter.
	symbolParseShare = symbolShareWindow * symbols.MaxParses / 4
	symbolTurnWait   = 5 * time.Second
	symbolTurnRetry  = 5 * time.Second
)

type SymbolLimitError struct {
	RetryAfter time.Duration
}

func (e *SymbolLimitError) Error() string {
	return fmt.Sprintf("one person's share of code navigation is used up for %s", e.RetryAfter)
}

type symbolWork int

const (
	symbolLookups symbolWork = iota
	symbolFolders
	symbolOutlines
	symbolNameSearches
)

type symbolTurnKey struct {
	work   symbolWork
	person string
}

type symbolTurn struct {
	taken chan struct{}
	asked int
}

type symbolSpending struct {
	since time.Time
	spent time.Duration
}

type symbolShares struct {
	mu       sync.Mutex
	turns    map[symbolTurnKey]*symbolTurn
	spending map[string]symbolSpending
	swept    time.Time
}

func newSymbolShares() symbolShares {
	return symbolShares{turns: map[symbolTurnKey]*symbolTurn{}, spending: map[string]symbolSpending{}}
}

// A person's requests of one kind wait here for each other, so only one of them at a time stands in a queue that
// everybody shares. Nobody may ask for a turn while holding a parse slot.
func (s *symbolShares) turn(ctx context.Context, work symbolWork, person string) (done func(), err error) {
	key := symbolTurnKey{work, person}
	s.mu.Lock()
	t := s.turns[key]
	if t == nil {
		t = &symbolTurn{taken: make(chan struct{}, 1)}
		s.turns[key] = t
	}
	if t.asked > symbolOwnWaiting {
		s.mu.Unlock()
		return nil, &SymbolLimitError{symbolTurnRetry}
	}
	t.asked++
	s.mu.Unlock()

	leave := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if t.asked--; t.asked == 0 {
			delete(s.turns, key)
		}
	}
	timer := time.NewTimer(symbolTurnWait)
	defer timer.Stop()
	select {
	case t.taken <- struct{}{}:
		return func() {
			<-t.taken
			leave()
		}, nil
	case <-timer.C:
		leave()
		return nil, &SymbolLimitError{symbolTurnRetry}
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

func (s *symbolShares) check(person string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.spending[person]
	if left := symbolShareWindow - now.Sub(p.since); left > 0 && p.spent >= symbolParseShare {
		return &SymbolLimitError{left}
	}
	return nil
}

func (s *symbolShares) spend(person string, d time.Duration, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.swept) >= symbolShareWindow {
		for k, p := range s.spending {
			if now.Sub(p.since) >= symbolShareWindow {
				delete(s.spending, k)
			}
		}
		s.swept = now
	}
	p := s.spending[person]
	if now.Sub(p.since) >= symbolShareWindow {
		p = symbolSpending{since: now}
	}
	p.spent += d
	s.spending[person] = p
}

func (s *SymbolService) parseTurn(ctx context.Context, work symbolWork, person string) (context.Context, func(), error) {
	done, err := s.shares.turn(ctx, work, person)
	if err != nil {
		return nil, nil, err
	}
	if err := s.shares.check(person, s.now()); err != nil {
		done()
		return nil, nil, err
	}
	return symbols.Metered(ctx, func(d time.Duration) { s.shares.spend(person, d, s.now()) }), done, nil
}
