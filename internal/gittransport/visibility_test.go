package gittransport_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const hiddenText = "hidden text that is longer than a hash\n"

// limitedRepo has main, which the client sees, and a hidden commit on top of it that no ref the client sees holds.
type limitedRepo struct {
	t                    *testing.T
	repo                 *gogit.Repository
	client               *testutil.PushClient
	old, main, hidden    plumbing.Hash
	hiddenTree, hiddenIn plumbing.Hash
	hiddenBlob           plumbing.Hash
	oldBlob              plumbing.Hash
	seen                 map[plumbing.Hash]bool
}

func newLimitedRepo(t *testing.T) *limitedRepo {
	t.Helper()
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	r := &limitedRepo{t: t, repo: repo}
	server := testutil.NewPushClient(t, repo)
	r.old = server.Commit(plumbing.ZeroHash, map[string]string{"a.txt": "first version\n", "dir/b.txt": "b\n"}, "old")
	r.main = server.Commit(r.old, map[string]string{"a.txt": "second version\n"}, "main")
	r.hidden = server.Commit(r.main, map[string]string{"secret/plan.txt": hiddenText}, "hidden")
	r.oldBlob, r.hiddenBlob = server.Blob("first version\n"), server.Blob(hiddenText)
	st := repo.Storer
	if err := packfile.UpdateObjectStorage(gittransport.WrapForReceive(st), bytes.NewReader(server.Pack())); err != nil {
		t.Fatal(err)
	}
	c, err := repo.CommitObject(r.hidden)
	if err != nil {
		t.Fatal(err)
	}
	r.hiddenTree = c.TreeHash
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tree.Entries {
		if e.Name == "secret" {
			r.hiddenIn = e.Hash
		}
	}
	if err := st.SetReference(plumbing.NewHashReference("refs/heads/main", r.main)); err != nil {
		t.Fatal(err)
	}
	r.seen = map[plumbing.Hash]bool{r.old: true, r.main: true}
	r.client = testutil.NewPushClient(t, repo)
	return r
}

func (r *limitedRepo) hooks() gittransport.Hooks {
	return gittransport.Hooks{SeesCommit: func(h plumbing.Hash) (bool, error) { return r.seen[h], nil }}
}

func (r *limitedRepo) push(pack []byte, to plumbing.Hash) (string, error) {
	r.t.Helper()
	ep, err := transport.NewEndpoint("/")
	if err != nil {
		r.t.Fatal(err)
	}
	sess, err := gittransport.NewServer(r.repo.Storer, r.hooks()).NewReceivePackSession(ep, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	req := packp.NewReferenceUpdateRequest()
	req.Commands = []*packp.Command{{Name: "refs/heads/mine", New: to}}
	req.Packfile = io.NopCloser(bytes.NewReader(pack))
	status, err := sess.ReceivePack(context.Background(), req)
	if err != nil {
		return "", err
	}
	return status.CommandStatuses[0].Status, nil
}

func TestLimitedPush_NamingAHiddenObjectLooksLikeAMissingOne(t *testing.T) {
	absent := plumbing.NewHash("1234567890abcdef1234567890abcdef12345678")
	file := func(h plumbing.Hash) object.TreeEntry {
		return object.TreeEntry{Name: "x", Mode: filemode.Regular, Hash: h}
	}
	dir := func(h plumbing.Hash) object.TreeEntry {
		return object.TreeEntry{Name: "x", Mode: filemode.Dir, Hash: h}
	}
	for _, tc := range []struct {
		name string
		tip  func(r *limitedRepo) plumbing.Hash
	}{
		{"the hidden commit itself", func(r *limitedRepo) plumbing.Hash { return r.hidden }},
		{"an absent commit", func(*limitedRepo) plumbing.Hash { return absent }},
		{"a commit on the hidden one", func(r *limitedRepo) plumbing.Hash {
			return r.client.Commit(r.hidden, map[string]string{"mine.txt": "mine\n"}, "mine")
		}},
		{"a hidden root tree", func(r *limitedRepo) plumbing.Hash { return r.client.CommitTree(r.main, r.hiddenTree, "mine") }},
		{"a hidden folder", func(r *limitedRepo) plumbing.Hash {
			return r.client.CommitTree(r.main, r.client.Tree(dir(r.hiddenIn)), "mine")
		}},
		{"a hidden file", func(r *limitedRepo) plumbing.Hash {
			return r.client.CommitTree(r.main, r.client.Tree(file(r.hiddenBlob)), "mine")
		}},
		{"an absent file", func(r *limitedRepo) plumbing.Hash {
			return r.client.CommitTree(r.main, r.client.Tree(file(absent)), "mine")
		}},
		{"a tag of the hidden commit", func(r *limitedRepo) plumbing.Hash { return r.client.Tag(r.hidden, "v1") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newLimitedRepo(t)
			tip := tc.tip(r)
			got, err := r.push(r.client.Pack(), tip)
			want := gittransport.ErrMissingObjects.Error()
			if strings.HasPrefix(tc.name, "a tag") {
				want = gittransport.ErrNonCommitBranch.Error()
			}
			if err != nil || got != want {
				t.Errorf("status %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestLimitedPush_AcceptsWhatTheClientSeesOrSends(t *testing.T) {
	for _, tc := range []struct {
		name string
		tip  func(r *limitedRepo) plumbing.Hash
	}{
		{"a commit it sees", func(r *limitedRepo) plumbing.Hash { return r.old }},
		{"new work", func(r *limitedRepo) plumbing.Hash {
			return r.client.Commit(r.main, map[string]string{"dir/c.txt": "c\n"}, "mine")
		}},
		{"an old version of a file, left out of the pack", func(r *limitedRepo) plumbing.Hash {
			return r.client.CommitTree(r.main, r.client.Tree(object.TreeEntry{Name: "moved", Mode: filemode.Regular, Hash: r.oldBlob}), "mine")
		}},
		{"a commit only a pull request shows", func(r *limitedRepo) plumbing.Hash {
			r.seen[r.hidden] = true
			return r.client.Commit(r.hidden, map[string]string{"mine.txt": "mine\n"}, "mine")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newLimitedRepo(t)
			tip := tc.tip(r)
			if got, err := r.push(r.client.Pack(), tip); err != nil || got != "ok" {
				t.Errorf("status %q, %v", got, err)
			}
		})
	}
}

func TestLimitedPush_HiddenDeltaBase(t *testing.T) {
	r := newLimitedRepo(t)
	target := []byte("stolen\n")
	absent := plumbing.NewHash("1234567890abcdef1234567890abcdef12345678")
	_, hiddenErr := r.push(buildThinRefDeltaPack(t, r.hiddenBlob, len(hiddenText), target), r.main)
	_, absentErr := r.push(buildThinRefDeltaPack(t, absent, len(hiddenText), target), r.main)
	if hiddenErr == nil || absentErr == nil || strings.ReplaceAll(hiddenErr.Error(), r.hiddenBlob.String(), "") != strings.ReplaceAll(absentErr.Error(), absent.String(), "") {
		t.Errorf("hidden base: %v, absent base: %v", hiddenErr, absentErr)
	}
	if _, err := r.push(buildThinRefDeltaPack(t, r.oldBlob, len("first version\n"), target), r.main); err != nil {
		t.Errorf("a base from visible history: %v", err)
	}
}

func TestLimitedFetch_Wants(t *testing.T) {
	r := newLimitedRepo(t)
	fetch := func(want plumbing.Hash) error {
		ep, err := transport.NewEndpoint("/")
		if err != nil {
			t.Fatal(err)
		}
		sess, err := gittransport.NewServer(r.repo.Storer, r.hooks()).NewUploadPackSession(ep, nil)
		if err != nil {
			t.Fatal(err)
		}
		req := packp.NewUploadPackRequest()
		req.Wants = []plumbing.Hash{want}
		_, err = sess.UploadPack(context.Background(), req)
		return err
	}
	for name, h := range map[string]plumbing.Hash{
		"absent": plumbing.NewHash("1234567890abcdef1234567890abcdef12345678"),
		"commit": r.hidden, "tree": r.hiddenTree, "folder": r.hiddenIn, "blob": r.hiddenBlob,
	} {
		if err := fetch(h); !errors.Is(err, plumbing.ErrObjectNotFound) || err.Error() != plumbing.ErrObjectNotFound.Error() {
			t.Errorf("want of a hidden %s: %v", name, err)
		}
	}
	if err := fetch(r.main); err != nil {
		t.Errorf("want of main: %v", err)
	}
}

func TestWriteStatus(t *testing.T) {
	status := packp.NewReportStatus()
	status.UnpackStatus = "ok"
	status.CommandStatuses = []*packp.CommandStatus{{ReferenceName: "refs/heads/x", Status: "ok"}}
	caps := capability.NewList()
	_ = caps.Set(capability.ReportStatus)

	var plain bytes.Buffer
	if err := gittransport.WriteStatus(&plain, caps, status, []string{"hello"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "hello") {
		t.Error("a client without a side band got the message inside its status")
	}

	_ = caps.Set(capability.Sideband64k)
	var muxed, messages bytes.Buffer
	if err := gittransport.WriteStatus(&muxed, caps, status, []string{"hello"}); err != nil {
		t.Fatal(err)
	}
	demux := sideband.NewDemuxer(sideband.Sideband64k, &muxed)
	demux.Progress = &messages
	got, err := io.ReadAll(demux)
	if err != nil || string(got) != plain.String() || messages.String() != "hello\n" {
		t.Errorf("status %q, messages %q, %v", got, messages.String(), err)
	}
}
