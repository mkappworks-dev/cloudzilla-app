package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/sync/semaphore"
)

func TestOutlineTurns(t *testing.T) {
	turns := outlineTurns{turn: semaphore.NewWeighted(1)}
	done, err := turns.take(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithCancel(context.Background())
	left := make(chan error, outlineWaitingMax)
	for range outlineWaitingMax {
		go func() {
			_, err := turns.take(ctx)
			left <- err
		}()
	}
	for deadline := time.Now().Add(5 * time.Second); turns.asked.Load() != outlineWaitingMax+1; {
		if time.Now().After(deadline) {
			t.Fatalf("%d asked", turns.asked.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := turns.take(context.Background()); !errors.Is(err, ErrOutlineBusy) {
		t.Errorf("one more than may wait: %v", err)
	}
	leave()
	for range outlineWaitingMax {
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Errorf("somebody who left: %v", err)
		}
	}
	if n := turns.asked.Load(); n != 1 {
		t.Errorf("%d places are taken after everybody left", n)
	}
	done()
	if done, err = turns.take(context.Background()); err != nil {
		t.Fatal(err)
	}
	done()
}
