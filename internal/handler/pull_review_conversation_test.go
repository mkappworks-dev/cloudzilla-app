package handler_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPagePullDetail_ReviewListsItsThreadsWithoutOthersPendingComments(t *testing.T) {
	f := newPendingFixture(t)
	if rr := requestAPIBody(f.api, http.MethodPost, f.base+"/reviews", f.author.token, `{"state":"commented","body":"looks fine"}`); rr.Code != http.StatusCreated {
		t.Fatalf("submit: %d %s", rr.Code, rr.Body.String())
	}
	postComment(t, f.api, f.repo, f.writer.token, fmt.Sprintf(`{"thread_id":%d,"body":"WRITERSECRETREPLY","pending":true}`, f.threadID), http.StatusCreated)
	postComment(t, f.api, f.repo, f.writer.token, `{"path":"b.txt","line":9,"body":"WRITERSECRETTHREAD","pending":true}`, http.StatusCreated)

	other := seedSignedInUser(t, testutil.OpenTestDB(t))
	for name, token := range map[string]string{"anonymous": "", "other user": other.token} {
		page := requestAPI(f.api, http.MethodGet, f.repo.path+"/pulls/1/conversation", token).Body.String()
		link := fmt.Sprintf(`/pulls/1/files#thread-%d"`, f.threadID)
		if !strings.Contains(page, link) {
			t.Errorf("%s: the review does not link its thread (%s)", name, link)
		}
		if !strings.Contains(page, "No replies") {
			t.Errorf("%s: the reply count includes the pending reply", name)
		}
		if strings.Contains(page, "WRITERSECRET") || strings.Contains(page, "b.txt") {
			t.Errorf("%s: another user's pending comment leaked into the page", name)
		}
	}

	own := requestAPI(f.api, http.MethodGet, f.repo.path+"/pulls/1/conversation", f.writer.token).Body.String()
	if strings.Contains(own, "WRITERSECRET") {
		t.Error("a pending comment is listed under a review it was not published by")
	}
}

func TestPagePullConversation_HidesAPrivateRepository(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newPendingFixture(t)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, f.repo.id)
	for name, tc := range map[string]struct {
		token string
		want  int
	}{
		"signed out": {"", http.StatusNotFound},
		"stranger":   {seedSignedInUser(t, db).token, http.StatusNotFound},
		"owner":      {f.repo.owner.token, http.StatusOK},
	} {
		if rr := requestAPI(f.api, http.MethodGet, f.repo.path+"/pulls/1/conversation", tc.token); rr.Code != tc.want {
			t.Errorf("%s = %d, want %d", name, rr.Code, tc.want)
		}
	}
}
