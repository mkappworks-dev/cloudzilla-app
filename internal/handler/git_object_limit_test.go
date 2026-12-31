package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestGitReceivePack_AFileOverTheObjectLimitIsRefusedWithTheReason(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	h := newAPIRouterWithGit(t, db, config.GitConfig{ReposRoot: reposRoot, MaxObjectBytes: 1 << 20}, config.QuotaConfig{})
	r := seedRaceRepo(t, db, reposRoot)
	for size, refused := range map[int]bool{1 << 20: false, 1<<20 + 1: true} {
		client := testutil.NewPushClient(t, r.git)
		tip := client.Commit(r.mainTip, map[string]string{"big": strings.Repeat("0", size)}, "big")
		rr := postPack(t, h, r, true, client.Pack(), &packp.Command{Name: topicRef, New: tip})
		if rr.Code != http.StatusOK {
			t.Fatalf("%d bytes: %d %q", size, rr.Code, rr.Body.String())
		}
		if got := strings.Contains(rr.Body.String(), "unpack a file is larger than this server's limit of 1 MiB; remove it from the commits or use Git LFS\n"); got != refused {
			t.Errorf("%d bytes: %q", size, rr.Body.String())
		}
		if _, err := r.git.CommitObject(tip); (err != nil) != refused {
			t.Errorf("%d bytes: commit read: %v", size, err)
		}
	}
}
