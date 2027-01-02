package service_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *privateRefs) lookAtQueue() {
	p.t.Helper()
	p.svcs.MergeQueue.Wake(p.repo.ID)
	testutil.WaitForBackground(p.t)
}

// secretPull is a pull request from the private branch, whose checks have passed.
func (p *privateRefs) secretPull() *model.PullRequest {
	p.t.Helper()
	p.commit(p.repo, "main", map[string]string{queuePath: queueWorkflow})
	p.requireQueue()
	p.passed(p.commit(p.repo, "secret", map[string]string{"secret.txt": "s"}).String())
	return p.openPull("secret")
}

func (p *privateRefs) lastQueueEvent(pr *model.PullRequest) *model.PullEvent {
	p.t.Helper()
	evs, err := p.svcs.PullEvent.ListByPull(testCtx, pr.ID)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, e := range slices.Backward(evs) {
		if e.Type == model.PullEventQueued || e.Type == model.PullEventUnqueued {
			return &e
		}
	}
	return nil
}

func TestMergeQueue_NobodyIsTestedOnCommitsThatTheirReadersCantSee(t *testing.T) {
	p := newPrivateRefs(t)
	secret := p.secretPull()
	before, behind := p.ownPull("before"), p.ownPull("behind")
	p.commit(p.repo, "main", map[string]string{"later.txt": "later"})

	first := p.enqueue(before)
	hidden := p.enqueue(secret)
	if hidden.State != model.MergeQueueTesting || hidden.BaseSHA != first.CommitSHA {
		t.Errorf("the private one behind a visible one = %+v", hidden)
	}
	if last := p.enqueue(behind); last.State != model.MergeQueueWaiting || last.Note != model.MergeQueueNotePrivate || p.queueRunOf(behind) != nil {
		t.Errorf("the visible one behind a private one = %+v", last)
	}

	run := p.queueRunOf(secret)
	reader := p.role(p.repo, model.RoleWriter)
	v := p.view(testCtx, &reader.id)
	if v.SeesRun(run) {
		t.Error("an uninvited writer sees the Run of the private one")
	}
	p.wantCommit("an uninvited writer", v, plumbing.NewHash(hidden.CommitSHA), false)
	for who, sees := range map[*int64]bool{&reader.id: false, &p.owner.id: true, nil: false} {
		line, err := p.svcs.MergeQueue.Line(testCtx, p.view(testCtx, who), p.repo, "main")
		if err != nil || len(line.Places) != 3 {
			t.Fatalf("line = %+v, %v", line, err)
		}
		if got := line.Places[1].Entry != nil || line.Places[1].Pulls != nil; got != sees {
			t.Errorf("shows the private one = %v, want %v", got, sees)
		}
		if line.Places[0].Entry == nil || line.Places[2].Entry == nil {
			t.Error("a visible one is hidden")
		}
	}

	p.finish(*p.queueRunOf(before), "test", model.CIStatusSuccess)
	testutil.WaitForBackground(t)
	p.finish(*run, "test", model.CIStatusSuccess)
	testutil.WaitForBackground(t)
	if p.queueRunOf(behind) == nil {
		t.Error("the visible one isn't tested after the private one has merged")
	}
}

func TestMergeQueue_MakePrivateTakesTheBranchOut(t *testing.T) {
	p := newPrivateRefs(t)
	p.commit(p.repo, "main", map[string]string{queuePath: queueWorkflow})
	p.requireQueue()
	one, two := p.ownPull("one"), p.ownPull("two")
	p.commit(p.repo, "main", map[string]string{"later.txt": "later"})
	p.enqueue(one)
	old := p.enqueue(two)

	if _, err := p.svcs.InviteList.MakePrivate(testCtx, p.view(testCtx, &p.owner.id), p.repo, p.owner.id, "one"); err != nil {
		t.Fatal(err)
	}
	testutil.WaitForBackground(t)
	if p.entryOf(one) != nil {
		t.Error("the private one is still queued")
	}
	if ev := p.lastQueueEvent(one); ev == nil || ev.Type != model.PullEventUnqueued || ev.Detail != "" || ev.ActorName != p.owner.name {
		t.Errorf("event = %+v, want one that names the owner and gives no reason", ev)
	}
	if now := p.entryOf(two); now == nil || now.CommitSHA == old.CommitSHA || now.BaseSHA == old.BaseSHA {
		t.Errorf("the one behind it is still tested on top of it: %+v", now)
	}
}

func TestMergeQueue_AnotherAudienceTakesItOut(t *testing.T) {
	p := newPrivateRefs(t)
	p.commit(p.repo, "main", map[string]string{queuePath: queueWorkflow})
	p.requireQueue()
	pr := p.ownPull("one")
	p.commit(p.repo, "main", map[string]string{"later.txt": "later"})
	p.enqueue(pr)

	// As when somebody adds it while the branch is being made private.
	p.makePrivate("one", p.list)
	p.lookAtQueue()
	if p.entryOf(pr) != nil {
		t.Fatal("it is still queued")
	}
	if ev := p.lastQueueEvent(pr); ev.Detail != "other people can see its private commits once it merges: add it again to confirm" {
		t.Errorf("reason = %q", ev.Detail)
	}
}

func TestMergeQueue_TheAnswerGoesWithTheAudience(t *testing.T) {
	p := newPrivateRefs(t)
	pr := p.secretPull()
	if _, err := p.svcs.MergeQueue.Add(testCtx, p.repo, pr, service.QueueAsk{
		Strategy: "squash", Actor: service.CloseActor{UserID: p.owner.id, Username: p.owner.name}, Publish: service.PublishAnswer(false),
	}); err == nil {
		t.Fatal("it joined without an answer")
	}
	p.commit(p.repo, "main", map[string]string{"later.txt": "later"})
	if e := p.enqueue(pr); e == nil || e.PublishTo == nil || *e.PublishTo != 0 {
		t.Fatalf("entry = %+v", e)
	}
	if _, err := p.lists.MakeVisible(testCtx, p.list.ID); err != nil {
		t.Fatal(err)
	}
	p.lookAtQueue()
	if e := p.entryOf(pr); e == nil || e.PublishTo != nil {
		t.Errorf("entry = %+v, want it there without the answer", e)
	}
}

func TestMergeQueue_AVisibleStackMemberDoesNotTellOfAPrivateOne(t *testing.T) {
	p := newPrivateRefs(t)
	p.commit(p.repo, "main", map[string]string{queuePath: queueWorkflow})
	p.requireQueue()
	bottom := p.ownPull("bottom")
	if err := p.svcs.Code.CreateBranch(testCtx, service.FullView(p.repo), "top", "bottom"); err != nil {
		t.Fatal(err)
	}
	p.passed(p.commit(p.repo, "top", map[string]string{"top.txt": "t"}).String())
	top, err := p.svcs.Pull.Create(testCtx, p.repo.OwnerName, p.repo.Name, p.owner.id, "top", "", "top", "bottom", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.makePrivate("top", p.list)
	p.commit(p.repo, "main", map[string]string{"later.txt": "later"})
	if e := p.enqueue(top); e == nil || len(e.Pulls) != 2 {
		t.Fatalf("entry = %+v", e)
	}
	p.finish(*p.queueRunOf(top), "test", model.CIStatusFailure)
	testutil.WaitForBackground(t)
	if got := p.lastQueueEvent(top).Detail; got != "ci/test failed" {
		t.Errorf("the private one says %q", got)
	}
	if got := p.lastQueueEvent(bottom).Detail; got != "a pull request above it can't merge" {
		t.Errorf("the visible one says %q", got)
	}
}

// stackOn is a Stack of visible pull requests on branch, Bottom first, whose checks have passed.
func (p *privateRefs) stackOn(branch string, heads ...string) []*model.PullRequest {
	p.t.Helper()
	p.commit(p.repo, "main", map[string]string{queuePath: queueWorkflow})
	p.exec(`INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, $2, '{ci/test}', TRUE)`, p.repo.ID, branch)
	if err := p.svcs.Code.CreateBranch(testCtx, service.FullView(p.repo), branch, "main"); err != nil {
		p.t.Fatal(err)
	}
	var out []*model.PullRequest
	base := branch
	for _, head := range heads {
		if err := p.svcs.Code.CreateBranch(testCtx, service.FullView(p.repo), head, base); err != nil {
			p.t.Fatal(err)
		}
		p.passed(p.commit(p.repo, head, map[string]string{head + ".txt": head}).String())
		pr, err := p.svcs.Pull.Create(testCtx, p.repo.OwnerName, p.repo.Name, p.owner.id, head, "", head, base, false, nil)
		if err != nil {
			p.t.Fatal(err)
		}
		out, base = append(out, pr), head
	}
	p.commit(p.repo, branch, map[string]string{"later.txt": "later"})
	return out
}

func TestMergeQueue_AStackNeedsReadersOfAllThatIsBelow(t *testing.T) {
	for _, hidden := range []string{"release", "one"} {
		t.Run(hidden, func(t *testing.T) {
			p := newPrivateRefs(t)
			pulls := p.stackOn("release", "one", "two", "three")
			top := pulls[2]
			if e := p.enqueue(top); e == nil || e.State != model.MergeQueueTesting || len(e.Pulls) != 3 {
				t.Fatalf("a Stack that everybody sees = %+v", e)
			}
			run := p.queueRunOf(top)

			p.makePrivate(hidden, p.list)
			p.lookAtQueue()
			if p.entryOf(top) != nil {
				t.Error("it is still queued")
			}
			if sha := p.svcs.Code.RefHash(testCtx, service.FullView(p.repo), service.QueueRef(top.Number)); sha != "" {
				t.Errorf("its queue commit %s is still there", sha)
			}
			if now := p.queueRunOf(top); now == nil || now.ID != run.ID || now.Status != model.CIStatusCancelled {
				t.Errorf("its Run = %+v", now)
			}
			if got := p.lastQueueEvent(top).Detail; got != "what it is stacked on can't merge" {
				t.Errorf("the visible one says %q", got)
			}
			if got, want := p.lastQueueEvent(pulls[0]).Detail, fmt.Sprintf("not everybody who can see #%d can see all that it is stacked on", top.Number); got != want {
				t.Errorf("the private one says %q, want %q", got, want)
			}

			fresh, err := p.svcs.Pull.GetByID(testCtx, top.ID)
			if err != nil {
				t.Fatal(err)
			}
			ask := service.QueueAsk{Strategy: "squash", Actor: service.CloseActor{UserID: p.owner.id, Username: p.owner.name}, Publish: service.PublishAnswer(true)}
			var refusal *service.MergeRefusal
			if _, err := p.svcs.MergeQueue.Add(testCtx, p.repo, fresh, ask); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "not everybody") {
				t.Errorf("adding it again = %v", err)
			}
		})
	}
}

func TestMergeQueue_AStackWithTheSameReadersJoins(t *testing.T) {
	p := newPrivateRefs(t)
	pulls := p.stackOn("release", "one", "two", "three")
	for _, b := range []string{"release", "one", "two", "three"} {
		p.makePrivate(b, p.list)
	}
	if e := p.enqueue(pulls[2]); e == nil || e.State != model.MergeQueueTesting {
		t.Errorf("entry = %+v", e)
	}
}

func TestMergeQueue_AWebhookNamesTheBaseOfItsOwnPullRequest(t *testing.T) {
	p := newPrivateRefs(t)
	pulls := p.stackOn("release", "one", "two", "three")
	for _, b := range []string{"release", "three"} {
		p.makePrivate(b, p.list)
	}
	p.exec(`INSERT INTO webhooks (repo_id, url, secret, events) VALUES ($1, 'http://127.0.0.1:9/hook', '', 'pull_request')`, p.repo.ID)
	if e := p.enqueue(pulls[2]); e == nil || len(e.Pulls) != 3 {
		t.Fatalf("entry = %+v", e)
	}
	var payload string
	// It is sent from a goroutine of its own, which WaitForBackground doesn't know.
	for range 100 {
		if p.db.QueryRow(`SELECT d.payload FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
			WHERE w.repo_id = $1 AND d.payload LIKE '%"enqueued"%'`, p.repo.ID).Scan(&payload) == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(payload, `"base_branch":"one"`) || strings.Contains(payload, "release") {
		t.Errorf("payload = %s", payload)
	}
}
