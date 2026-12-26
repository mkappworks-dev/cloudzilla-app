package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type importedPullEnv struct {
	*rulesEnv
	pr     *model.PullRequest
	head   plumbing.Hash
	author int64
}

func newImportedPullEnv(t *testing.T, rule model.BranchProtection) importedPullEnv {
	t.Helper()
	e := importedPullEnv{rulesEnv: newRulesEnv(t)}
	e.commit(e.signing, "main", "CODEOWNERS", "* @"+e.userName(e.carol)+"\n")
	rule.Pattern = "main"
	e.rule(&rule)
	e.branch("feature", "main")
	e.head = e.commit(e.signing, "feature", "a.go", "a")
	e.pr = e.pull(e.head)
	if err := e.db.QueryRow(`INSERT INTO imported_authors (repo_id, host, account_id, login, offered_to) VALUES ($1, 'h.test', '1', 'octo', $2) RETURNING id`,
		e.repo.ID, e.carol).Scan(&e.author); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE pull_requests SET author_id = ghost_user_id(), imported_author_id = $2 WHERE id = $1`, e.pr.ID, e.author)
	return e
}

func (e importedPullEnv) change(change func(*service.ImportedAuthorService, context.Context, int64, int64) (model.ImportedAuthor, error)) {
	e.t.Helper()
	if _, err := change(e.signing.ImportedAuthor, e.ctx, e.carol, e.author); err != nil {
		e.t.Fatal(err)
	}
}

func (e importedPullEnv) storeVerdict(state model.PRReviewState) {
	e.t.Helper()
	r := &model.PullReview{PullID: e.pr.ID, RepoID: e.repo.ID, AuthorID: e.carol, AuthorName: e.userName(e.carol), State: state, Body: "", CommitSHA: e.head.String()}
	if state == model.PRReviewChangesRequested {
		r.Body = "fix it"
	}
	if _, _, err := store.NewPullReviewStore(e.db).Submit(e.ctx, r); err != nil {
		e.t.Fatal(err)
	}
}

func (e importedPullEnv) verdictsRefused(when string) {
	e.t.Helper()
	for _, state := range []string{"approved", "changes_requested"} {
		if _, err := e.signing.PullReview.SubmitReview(e.ctx, e.org, "app", 1, e.carol, "carol", state, "why", ""); !errors.Is(err, service.ErrOwnPullVerdict) {
			e.t.Errorf("%s: %s = %v, want ErrOwnPullVerdict", when, state, err)
		}
	}
}

func TestImportedPull_ItsAuthorGivesNoVerdict(t *testing.T) {
	e := newImportedPullEnv(t, model.BranchProtection{})
	e.verdictsRefused("offered")
	e.change((*service.ImportedAuthorService).Claim)
	e.verdictsRefused("claimed")
	e.change((*service.ImportedAuthorService).Undo)
	e.verdictsRefused("undone")
	e.change((*service.ImportedAuthorService).Dismiss)
	e.verdictsRefused("dismissed")

	if _, err := e.signing.PullReview.SubmitReview(e.ctx, e.org, "app", 1, e.carol, "carol", "commented", "a note", ""); err != nil {
		t.Errorf("comment: %v", err)
	}
	e.approve(e.alice)
}

func TestImportedPull_ItsAuthorsVerdictsNeverCount(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule model.BranchProtection
		want error
	}{
		{"required reviews", model.BranchProtection{RequireReviewCount: 1}, service.ErrInsufficientReviews},
		{"code owner", model.BranchProtection{RequireCodeOwnerReview: true}, service.ErrCodeOwnerReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newImportedPullEnv(t, tc.rule)
			refused := func(when string) {
				t.Helper()
				if err := e.checkMerge(e.pr, e.head, e.writer, "ff"); !errors.Is(err, tc.want) {
					t.Errorf("%s: CheckMerge = %v, want %v", when, err, tc.want)
				}
				if _, approved, stale, err := e.signing.PullReview.Counts(e.ctx, e.pr.ID, ""); err != nil || approved+stale != 0 {
					t.Errorf("%s: %d approvals, %d stale, %v", when, approved, stale, err)
				}
				if states, err := e.signing.Pull.ReviewStatesByIDs(e.ctx, []int64{e.pr.ID}); err != nil || states[e.pr.ID] == "approved" {
					t.Errorf("%s: list state %q, %v", when, states[e.pr.ID], err)
				}
			}
			e.storeVerdict(model.PRReviewApproved)
			refused("offered")
			e.change((*service.ImportedAuthorService).Claim)
			refused("claimed")
			e.storeVerdict(model.PRReviewApproved)
			refused("approved after the claim")
			e.change((*service.ImportedAuthorService).Undo)
			refused("undone")
			e.change((*service.ImportedAuthorService).Dismiss)
			refused("dismissed")
		})
	}
}

func TestImportedPull_ItsAuthorsRequestForChangesBlocksNothing(t *testing.T) {
	e := newImportedPullEnv(t, model.BranchProtection{})
	e.storeVerdict(model.PRReviewChangesRequested)
	if ok, reason, err := e.signing.PullReview.CanMerge(e.ctx, e.pr.ID); err != nil || !ok {
		t.Errorf("CanMerge = %v, %q, %v", ok, reason, err)
	}
	if by, err := e.signing.PullReview.ChangesRequestedBy(e.ctx, e.pr.ID); err != nil || len(by) != 0 {
		t.Errorf("ChangesRequestedBy = %+v, %v", by, err)
	}
	if states, err := e.signing.Pull.ReviewStatesByIDs(e.ctx, []int64{e.pr.ID}); err != nil || states[e.pr.ID] == "changes_requested" {
		t.Errorf("list state %q, %v", states[e.pr.ID], err)
	}
}

func TestImportedPull_AClaimDismissesTheClaimersVerdict(t *testing.T) {
	for state, reason := range map[model.PRReviewState]string{
		model.PRReviewApproved:         "claimed this pull request as their own after approving it",
		model.PRReviewChangesRequested: "claimed this pull request as their own after requesting changes",
	} {
		t.Run(string(state), func(t *testing.T) {
			e := newImportedPullEnv(t, model.BranchProtection{})
			e.storeVerdict(state)
			e.approve(e.alice)
			e.change((*service.ImportedAuthorService).Claim)
			e.change((*service.ImportedAuthorService).Undo)
			reviews, err := e.signing.PullReview.ListByPull(e.ctx, e.org, "app", 1)
			if err != nil || len(reviews) != 2 {
				t.Fatalf("reviews = %+v, %v", reviews, err)
			}
			if r := reviews[0]; r.State != model.PRReviewDismissed || r.DismissedBy != e.userName(e.carol) || r.DismissedReason != reason || r.DismissedAt == nil {
				t.Errorf("the claimer's review = %+v", r)
			}
			if r := reviews[1]; r.State != model.PRReviewApproved {
				t.Errorf("another reviewer's approval = %+v", r)
			}
		})
	}
}

func TestImportedPull_AClaimKeepsWhatAMergeReliedOn(t *testing.T) {
	e := newImportedPullEnv(t, model.BranchProtection{})
	e.storeVerdict(model.PRReviewApproved)
	testutil.Exec(t, e.db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, e.pr.ID)
	e.change((*service.ImportedAuthorService).Claim)
	if reviews, err := e.signing.PullReview.ListByPull(e.ctx, e.org, "app", 1); err != nil || len(reviews) != 1 || reviews[0].State != model.PRReviewApproved {
		t.Errorf("reviews = %+v, %v", reviews, err)
	}
}

func TestImportedPull_ATeamRequestDoesNotWaitOnItsAuthor(t *testing.T) {
	e := newImportedPullEnv(t, model.BranchProtection{})
	reviews := store.NewPullReviewStore(e.db)
	if _, err := reviews.RequestTeam(e.ctx, e.pr.ID, e.coreTeamID, e.writer); err != nil {
		t.Fatal(err)
	}
	if ids, err := reviews.ListPullIDsAwaitingReviewer(e.ctx, e.carol); err != nil || len(ids) != 0 {
		t.Errorf("awaiting the author: %v, %v", ids, err)
	}
	e.storeVerdict(model.PRReviewApproved)
	if teams, err := reviews.ListTeamRequests(e.ctx, e.pr.ID); err != nil || len(teams) != 1 || teams[0].Reviewed {
		t.Errorf("team requests = %+v, %v; want one still waiting", teams, err)
	}
}

func TestImportedPull_AReviewRequestDoesNotReachItsAuthor(t *testing.T) {
	e := newImportedPullEnv(t, model.BranchProtection{})
	asked := []model.User{{ID: e.carol, Username: e.userName(e.carol)}, {ID: e.alice, Username: e.userName(e.alice)}}
	testutil.Exec(t, e.db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer'), ($1, $3, 'writer')`, e.repo.ID, e.carol, e.alice)
	if err := e.signing.PullReview.RequestReviewers(e.ctx, e.org, "app", 1, e.writer, "writer", asked); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[int64]int{e.carol: 0, e.alice: 1} {
		var notified int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1`, user).Scan(&notified); err != nil || notified != want {
			t.Errorf("user %d: %d notifications, %v; want %d", user, notified, err, want)
		}
		if items, err := e.signing.Attention.ForUser(e.ctx, user); err != nil || len(items) != want {
			t.Errorf("user %d: attention %+v, %v; want %d", user, items, err, want)
		}
	}
	if reviews, err := e.signing.PullReview.ListByPull(e.ctx, e.org, "app", 1); err != nil || len(reviews) != 2 {
		t.Errorf("requests = %+v, %v", reviews, err)
	}
}
