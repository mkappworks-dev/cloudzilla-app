package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type stackJSON struct {
	ID      int64 `json:"id"`
	Members []struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Head   string `json:"head"`
		Base   string `json:"base"`
	} `json:"members"`
}

func TestStackAPI(t *testing.T) {
	db := testutil.OpenTestDB(t)
	repo := seedOwnedRepo(t, db, true)
	stranger := seedSignedInUser(t, db)
	for i, b := range [][2]string{{"a", "main"}, {"b", "a"}, {"c", "b"}, {"d", "main"}} {
		testutil.Exec(t, db, `INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, head_repo_id)
			VALUES ($1, $2, $3, $4, '', 'open', $4, $5, $1)`, repo.id, i+1, repo.owner.id, b[0], b[1])
	}
	api := newAPIRouterAt(t, db, t.TempDir())
	base := "/api/v1/repos" + repo.path

	submit := func(body string, want int) stackJSON {
		t.Helper()
		rr := requestAPIBody(api, http.MethodPost, base+"/stacks", repo.owner.token, body)
		if rr.Code != want {
			t.Fatalf("POST /stacks %s: got %d %s, want %d", body, rr.Code, rr.Body, want)
		}
		var st stackJSON
		if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	if rr := requestAPI(api, http.MethodGet, base+"/pulls/1/stack", repo.owner.token); rr.Code != http.StatusNotFound {
		t.Errorf("an unstacked pull request: got %d, want 404", rr.Code)
	}
	created := submit(`{"pulls":[1,2]}`, http.StatusCreated)
	if extended := submit(`{"pulls":[1,2,3]}`, http.StatusOK); extended.ID != created.ID {
		t.Errorf("extending made stack %d, want %d", extended.ID, created.ID)
	}

	rr := requestAPIBody(api, http.MethodPost, base+"/stacks", repo.owner.token, `{"pulls":[1,2,3,4]}`)
	want := `{"error":"#4 is based on main, not on c, the branch of #3"}` + "\n"
	if rr.Code != http.StatusUnprocessableEntity || rr.Body.String() != want {
		t.Errorf("a broken chain: got %d %q, want 422 %q", rr.Code, rr.Body, want)
	}

	rr = requestAPI(api, http.MethodGet, base+"/pulls/2/stack", repo.owner.token)
	var st stackJSON
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("GET stack: %d %s: %v", rr.Code, rr.Body, err)
	}
	if len(st.Members) != 3 {
		t.Fatalf("members = %+v, want 3", st.Members)
	}
	for i, head := range []string{"a", "b", "c"} {
		if m := st.Members[i]; m.Number != i+1 || m.Head != head || m.State != "open" {
			t.Errorf("member %d = %+v, want #%d on %s", i, m, i+1, head)
		}
	}

	if rr := requestAPI(api, http.MethodGet, base+"/pulls/2/stack", stranger.token); rr.Code != http.StatusNotFound || rr.Body.String() != missingRepoBody {
		t.Errorf("a non-member reading: got %d %s, want 404", rr.Code, rr.Body)
	}
	if rr := requestAPIBody(api, http.MethodPost, base+"/stacks", stranger.token, `{"pulls":[1,2]}`); rr.Code != http.StatusNotFound {
		t.Errorf("a non-member submitting: got %d, want 404", rr.Code)
	}
	testutil.Exec(t, db, `UPDATE repositories SET private = FALSE WHERE id = $1`, repo.id)
	if rr := requestAPIBody(api, http.MethodPost, base+"/stacks", stranger.token, `{"pulls":[1,2]}`); rr.Code != http.StatusForbidden {
		t.Errorf("a reader submitting: got %d, want 403", rr.Code)
	}
}
