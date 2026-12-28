package service_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *ciEnv) toldApproved(u ciUser) int {
	e.t.Helper()
	var n int
	e.must(e.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND repo_id = $2 AND type = 'contributor_approved'`, u.id, e.repo.ID).Scan(&n))
	return n
}

func (e *ciEnv) mustApprove(name string) {
	e.t.Helper()
	e.must(e.svcs.Contribution.Approve(testCtx, e.repo, e.owner.id, e.owner.name, name))
}

func TestApprove_TellsWhoGainedSomethingAndOnlyOnce(t *testing.T) {
	e := newCIEnv(t, nil)
	early, gains, writer := e.user(), e.user(), e.user()
	e.exec(`INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer')`, e.repo.ID, writer.id)

	e.setLevels(allLevels(model.ContributionWriters))
	e.mustApprove(early.name)
	levels := model.DefaultContributionLevels()
	levels.PullRequests = model.ContributionApproved
	e.setLevels(levels)
	e.mustApprove("@" + gains.name)
	e.mustApprove(writer.name)

	err := e.svcs.Contribution.Approve(testCtx, e.repo, e.owner.id, e.owner.name, gains.name)
	var problem service.ContributionProblem
	if !errors.As(err, &problem) || !strings.Contains(problem.Error(), "on the list already") {
		t.Errorf("a second approval: %v", err)
	}
	for who, want := range map[ciUser]int{early: 0, gains: 1, writer: 0} {
		if got := e.toldApproved(who); got != want {
			t.Errorf("%s was told %d times, want %d", who.name, got, want)
		}
	}
}

func TestApprove_SaysWhyNot(t *testing.T) {
	e := newCIEnv(t, nil)
	banned, stranger, plain := e.user(), e.user(), e.user()
	e.mustBan(banned)
	e.exec(`UPDATE repositories SET private = true WHERE id = $1`, e.repo.ID)
	e.repo.Private = true
	for name, want := range map[string]string{
		"":                                  "Enter a username",
		"nobody" + testutil.UniqueSuffix(t): "There is no user",
		stranger.name:                       stranger.name,
	} {
		err := e.svcs.Contribution.Approve(testCtx, e.repo, e.owner.id, e.owner.name, name)
		var problem service.ContributionProblem
		if !errors.As(err, &problem) || !strings.Contains(problem.Error(), want) {
			t.Errorf("approving %q: %v", name, err)
		}
	}
	e.exec(`UPDATE repositories SET private = false WHERE id = $1`, e.repo.ID)
	e.repo.Private = false
	if err := e.svcs.Contribution.Approve(testCtx, e.repo, e.owner.id, e.owner.name, banned.name); err == nil || !strings.Contains(err.Error(), "banned") {
		t.Errorf("approving a banned account: %v", err)
	}
	if err := e.svcs.Contribution.Approve(testCtx, e.repo, plain.id, plain.name, stranger.name); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("a reader approving: %v", err)
	}
	if list, err := e.svcs.Contribution.Approved(testCtx, e.repo.ID); err != nil || len(list) != 0 {
		t.Errorf("on the list: %v %v", list, err)
	}
}

func TestContributionSettings_AreAudited(t *testing.T) {
	e := newCIEnv(t, nil)
	u := e.user()
	levels := model.DefaultContributionLevels()
	for range 2 {
		levels.Issues = model.ContributionApproved
		e.must(e.svcs.Contribution.UpdateLevels(testCtx, e.repo, e.owner.id, e.owner.name, levels))
	}
	e.mustApprove(u.name)
	list, err := e.svcs.Contribution.Approved(testCtx, e.repo.ID)
	if err != nil || len(list) != 1 || list[0].Name != u.name || list[0].AddedBy != e.owner.name {
		t.Fatalf("approved: %+v %v", list, err)
	}
	for range 2 {
		e.must(e.svcs.Contribution.RemoveApproved(testCtx, e.repo, e.owner.id, e.owner.name, list[0].ID))
	}
	rows, err := e.db.Query(`SELECT metadata::text FROM audit_log WHERE target_id = $1 AND action = 'contributions.update' ORDER BY id`, e.repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var s string
		e.must(rows.Scan(&s))
		got = append(got, s)
	}
	e.must(rows.Err())
	want := []string{`{"issues": {"new": "approved", "old": "everyone"}}`, `{"added": ["` + u.name + `"]}`, `{"removed": ["` + u.name + `"]}`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audited\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
