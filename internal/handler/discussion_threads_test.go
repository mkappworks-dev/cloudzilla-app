package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCreateReply_ReparentsToTheRootAndRejectsForeignParents(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	r := seedOwnedRepo(t, db, false)
	testutil.Exec(t, db, `UPDATE repositories SET allow_discussions = TRUE WHERE id = $1`, r.id)
	post := func(path, body string) map[string]any {
		t.Helper()
		rr := requestAPIBody(api, http.MethodPost, "/api/repos"+r.path+path, r.owner.token, body)
		if rr.Code != http.StatusCreated {
			t.Fatalf("POST %s %s: %d %s", path, body, rr.Code, rr.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var cat int64
	if err := db.QueryRow(`SELECT MIN(id) FROM discussion_categories`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	d := int(post("/discussions", fmt.Sprintf(`{"category_id":%d,"title":"t","body":""}`, cat))["number"].(float64))
	other := int(post("/discussions", fmt.Sprintf(`{"category_id":%d,"title":"u","body":""}`, cat))["number"].(float64))
	replies := fmt.Sprintf("/discussions/%d/replies", d)

	root := int64(post(replies, `{"body":"root"}`)["id"].(float64))
	child := int64(post(replies, fmt.Sprintf(`{"body":"child","parent_id":%d}`, root))["id"].(float64))
	grandchild := post(replies, fmt.Sprintf(`{"body":"grandchild","parent_id":%d}`, child))
	if got := int64(grandchild["parent_id"].(map[string]any)["Int64"].(float64)); got != root {
		t.Errorf("grandchild parent = %d, want the root %d", got, root)
	}

	foreign := int64(post(fmt.Sprintf("/discussions/%d/replies", other), `{"body":"x"}`)["id"].(float64))
	rr := requestAPIBody(api, http.MethodPost, "/api/repos"+r.path+replies, r.owner.token, fmt.Sprintf(`{"body":"x","parent_id":%d}`, foreign))
	if rr.Code != http.StatusBadRequest {
		t.Errorf("a parent from another discussion = %d, want 400", rr.Code)
	}
}
