package view

import (
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestFoldBlockedEvents(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	blocked := func(actor, ref string, min int) SecretEventView {
		return SecretEventView{Kind: model.SecretEventBlocked, Actor: actor, Ref: ref, When: t0.Add(time.Duration(min) * time.Minute)}
	}
	t.Run("run split by another event", func(t *testing.T) {
		got := FoldBlockedEvents([]SecretEventView{
			blocked("ann", "main", 1), blocked("ann", "main", 2), blocked("ann", "main", 3),
			{Kind: model.SecretEventReopened, Actor: "ann", When: t0.Add(4 * time.Minute)},
			blocked("ann", "main", 5), blocked("bob", "main", 6), blocked("bob", "dev", 7),
		})
		if len(got) != 5 {
			t.Fatalf("len = %d, want 5: %+v", len(got), got)
		}
		if got[0].Count != 3 || !got[0].When.Equal(t0.Add(3*time.Minute)) {
			t.Errorf("first run = %+v, want count 3 at minute 3", got[0])
		}
		if got[2].Count != 1 || got[3].Count != 1 || got[4].Count != 1 {
			t.Errorf("later runs should each be one: %+v", got[2:])
		}
	})
	t.Run("run of one", func(t *testing.T) {
		got := FoldBlockedEvents([]SecretEventView{blocked("ann", "main", 1)})
		if len(got) != 1 || got[0].Count != 1 {
			t.Fatalf("got %+v, want one event with count 1", got)
		}
	})
}
