package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCompareAPI_ForkHeadMatchesThePage(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	rr := requestAPI(api, http.MethodGet, "/api/v1/repos"+f.path+"/compare/main..."+f.forkRepo+":fix-x", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var got struct {
		Status       string `json:"status"`
		TotalCommits int    `json:"total_commits"`
		TotalFiles   int    `json:"total_files"`
		Files        []struct {
			Filename string `json:"filename"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "ahead" || got.TotalCommits != 1 || got.TotalFiles != 1 || len(got.Files) != 1 || got.Files[0].Filename != "x.txt" {
		t.Errorf("compare = %+v, want one commit adding x.txt, ahead", got)
	}
}

func TestCompareAPI_UnavailableAndOutsideTheNetwork(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	other := seedRaceRepo(t, db, reposRoot)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE owner_name = $1 AND name = $2`, f.forker.name, f.forkName)

	private := requestAPI(api, http.MethodGet, "/api/v1/repos"+f.path+"/compare/main..."+f.forkRepo+":fix-x", "")
	missing := requestAPI(api, http.MethodGet, "/api/v1/repos"+f.path+"/compare/main..."+f.forker.name+"/no-such:fix-x", "")
	if private.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || private.Body.String() != missing.Body.String() {
		t.Errorf("private fork %d %q vs missing %d %q: want identical 404s", private.Code, private.Body.String(), missing.Code, missing.Body.String())
	}
	if rr := requestAPI(api, http.MethodGet, "/api/v1/repos"+f.path+"/compare/main..."+other.owner.name+"/"+other.name+":feature", ""); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("outside the network: want 422, got %d", rr.Code)
	}
	if rr := requestAPI(api, http.MethodGet, "/api/v1/repos"+other.path+"/compare/main...feature", ""); rr.Code != http.StatusOK {
		t.Errorf("same-repository compare: want 200, got %d", rr.Code)
	}
}
