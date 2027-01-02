package service

import (
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
)

func TestPushVet_RefusesServerRefs(t *testing.T) {
	for name, want := range map[plumbing.ReferenceName]error{
		"refs/pull/1/head": ErrPullRefPush, "refs/Pull/1/head": ErrPullRefPush, "refs/queue/1": ErrQueueRefPush, "refs/QUEUE/1": ErrQueueRefPush,
		"refs/pull": ErrPullRefPush, "refs/PULL": ErrPullRefPush, "refs/queue": ErrQueueRefPush, "refs/Queue": ErrQueueRefPush,
	} {
		if err := (&PushVet{}).Check(&packp.Command{Name: name}); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}
}
