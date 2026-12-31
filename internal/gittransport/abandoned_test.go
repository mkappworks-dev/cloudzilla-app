package gittransport

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
)

func TestMove_TellsOfAPanic(t *testing.T) {
	settled, abandoned := 0, 0
	// Any use of the missing storer panics.
	c := &casStorer{old: map[plumbing.ReferenceName]plumbing.Hash{}, hooks: Hooks{
		Settled:   func(*packp.Command, bool) { settled++ },
		Abandoned: func(*packp.Command) { abandoned++ },
	}}
	defer func() {
		if recover() == nil || settled != 0 || abandoned != 1 {
			t.Errorf("settled %d times and abandoned %d, want only abandoned", settled, abandoned)
		}
	}()
	_ = c.RemoveReference("refs/heads/x")
}
