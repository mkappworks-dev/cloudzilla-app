package ssh

import (
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReceivePack_AFileOverTheObjectLimitIsRefusedWithTheReason(t *testing.T) {
	r := seedPushRepoWith(t, config.QuotaConfig{}, 1<<20)
	client := testutil.NewPushClient(t, r.git)
	tip := client.Commit(r.mainTip, map[string]string{"big": strings.Repeat("0", 1<<20+1)}, "big")

	got := r.receivePackOf(t, client.Pack(), &packp.Command{Name: mainRef, Old: r.mainTip, New: tip})

	if got.status == 0 || !strings.Contains(got.stderr, "a file is larger than this server's limit of 1 MiB; remove it from the commits or use Git LFS") {
		t.Errorf("exit %d, stderr %q", got.status, got.stderr)
	}
	assertRef(t, r, mainRef, r.mainTip)
}
