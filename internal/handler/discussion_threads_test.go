package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
		rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+r.path+path, r.owner.token, body)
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
	rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+r.path+replies, r.owner.token, fmt.Sprintf(`{"body":"x","parent_id":%d}`, foreign))
	if rr.Code != http.StatusBadRequest {
		t.Errorf("a parent from another discussion = %d, want 400", rr.Code)
	}
}

func TestCreateReply_PlainFormPostWithReplyToRedirectsToTheReply(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	r := seedOwnedRepo(t, db, false)
	testutil.Exec(t, db, `UPDATE repositories SET allow_discussions = TRUE WHERE id = $1`, r.id)
	var cat int64
	if err := db.QueryRow(`SELECT MIN(id) FROM discussion_categories`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	created := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+r.path+"/discussions", r.owner.token, fmt.Sprintf(`{"category_id":%d,"title":"t","body":""}`, cat))
	var d struct{ Number int }
	if err := json.Unmarshal(created.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	replies := fmt.Sprintf("/api/v1/repos%s/discussions/%d/replies", r.path, d.Number)
	var ids [2]int64
	for i, body := range []string{`{"body":"root"}`, ""} {
		if body == "" {
			body = fmt.Sprintf(`{"body":"nested","parent_id":%d}`, ids[0])
		}
		var out struct{ ID int64 }
		if err := json.Unmarshal(requestAPIBody(api, http.MethodPost, replies, r.owner.token, body).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		ids[i] = out.ID
	}

	form := url.Values{"body": {"@x plain"}, "parent_id": {fmt.Sprint(ids[0])}, "reply_to": {fmt.Sprint(ids[1])}}
	req := httptest.NewRequest(http.MethodPost, replies, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+r.owner.token)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("plain post = %d %s", rr.Code, rr.Body.String())
	}
	var id, parent, replyTo int64
	if err := db.QueryRow(`SELECT id, parent_id, reply_to_id FROM discussion_replies WHERE body = '@x plain'`).Scan(&id, &parent, &replyTo); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%s/discussions/%d#reply-%d", r.path, d.Number, id); rr.Header().Get("Location") != want {
		t.Errorf("Location = %q, want %q", rr.Header().Get("Location"), want)
	}
	if parent != ids[0] || replyTo != ids[1] {
		t.Errorf("stored parent %d reply_to %d, want %d and %d", parent, replyTo, ids[0], ids[1])
	}
}
