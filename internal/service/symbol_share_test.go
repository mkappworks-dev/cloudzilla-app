package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func wantLimit(t *testing.T, what string, err error, after time.Duration) {
	t.Helper()
	var limit *SymbolLimitError
	if !errors.As(err, &limit) || limit.RetryAfter != after {
		t.Errorf("%s: %v, want a limit for %s", what, err, after)
	}
}

func TestSymbolShares_Turns(t *testing.T) {
	s := newSymbolShares()
	take := func(ctx context.Context, work symbolWork, person string) func() {
		t.Helper()
		done, err := s.turn(ctx, work, person)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	first := take(context.Background(), symbolLookups, "a")
	ctx, leave := context.WithCancel(context.Background())
	left := make(chan error, symbolOwnWaiting)
	for range symbolOwnWaiting {
		go func() {
			_, err := s.turn(ctx, symbolLookups, "a")
			left <- err
		}()
	}
	asked := func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		if t := s.turns[symbolTurnKey{symbolLookups, "a"}]; t != nil {
			return t.asked
		}
		return 0
	}
	for deadline := time.Now().Add(5 * time.Second); asked() != symbolOwnWaiting+1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d asked", asked())
		}
	}
	_, err := s.turn(context.Background(), symbolLookups, "a")
	wantLimit(t, "one more than may wait", err, symbolTurnRetry)
	take(context.Background(), symbolLookups, "b")()
	take(context.Background(), symbolOutlines, "a")()
	take(context.Background(), symbolFolders, "a")()

	leave()
	for range symbolOwnWaiting {
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Errorf("a request that was given up: %v", err)
		}
	}
	first()
	if len(s.turns) != 0 {
		t.Errorf("%d turns are kept after everybody left", len(s.turns))
	}
}

func TestSymbolShares_WaitingEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSymbolShares()
		done, err := s.turn(t.Context(), symbolLookups, "a")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.turn(t.Context(), symbolLookups, "a")
		wantLimit(t, "a turn that doesn't come", err, symbolTurnRetry)
		done()
		if len(s.turns) != 0 {
			t.Error("a turn is kept")
		}
	})
}

func TestSymbolBuilds_PersonWithNothingRunningGoesFirst(t *testing.T) {
	build := func(repo int64, person string) *symbolBuild {
		return &symbolBuild{key: symbolCommit{repoID: repo}, person: person}
	}
	running := build(1, "a")
	running.cancel = func() {}
	s := &SymbolService{running: map[int64]bool{1: true}, builds: map[symbolCommit]*symbolBuild{running.key: running}}
	s.waiting = []*symbolBuild{build(1, "b"), build(2, "a"), build(3, "a"), build(4, "b")}
	if i := s.nextWaiting(); i != 3 {
		t.Errorf("got %d, want the other person's", i)
	}
	s.waiting = s.waiting[:3]
	if i := s.nextWaiting(); i != 1 {
		t.Errorf("got %d, want the first whose repository is free", i)
	}
	s.waiting = s.waiting[:1]
	if i := s.nextWaiting(); i != -1 {
		t.Errorf("got %d, want none", i)
	}
}

func TestSymbolShares_ParsingTime(t *testing.T) {
	s, now := newSymbolShares(), time.Now()
	s.spend("a", symbolParseShare-time.Millisecond, now)
	if err := s.check("a", now.Add(time.Second)); err != nil {
		t.Errorf("below the share: %v", err)
	}
	s.spend("a", time.Millisecond, now.Add(10*time.Second))
	wantLimit(t, "at the share", s.check("a", now.Add(20*time.Second)), 40*time.Second)
	if err := s.check("b", now.Add(20*time.Second)); err != nil {
		t.Errorf("somebody else: %v", err)
	}
	if err := s.check("a", now.Add(symbolShareWindow)); err != nil {
		t.Errorf("a minute later: %v", err)
	}
	s.spend("b", time.Second, now.Add(symbolShareWindow))
	if _, kept := s.spending["a"]; kept {
		t.Error("an old window is kept")
	}
}

func (s *SymbolService) UseUpParsing(person string) {
	s.shares.spend(person, symbolParseShare, s.now())
}
