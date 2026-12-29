package router_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestDelete_SendsAWebhookForWhatWasVisible(t *testing.T) {
	w := newDeletionWorld(t)
	testutil.Exec(t, w.db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'issues,pull_request')`, w.repo.ID)
	w.branch("seen", "main", w.repo.OwnerID)

	public, private := w.issue("seen", "", "public"), w.issue("hush", "", "private")
	seenPull, hushPull := w.openPull("seen", "main", w.owner), w.openPull(hiddenBranch, "main", w.invited)
	seenPullID := w.pull(seenPull).ID
	for _, gone := range []struct {
		list   string
		number int
	}{{"issues", private.Number}, {"pulls", hushPull}, {"issues", public.Number}, {"pulls", seenPull}} {
		w.want(w.delete(gone.list, gone.number, strconv.Itoa(gone.number), "password1", w.owner), http.StatusSeeOther, "delete")
	}

	const deleted = `SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks h ON h.id = d.webhook_id WHERE h.repo_id = $1 AND d.payload::jsonb->>'action' = 'deleted'`
	waitFor(t, "both deliveries", func() bool { return w.scan(deleted, w.repo.ID) == 2 })
	time.Sleep(250 * time.Millisecond)
	if n := w.scan(deleted, w.repo.ID); n != 2 {
		t.Errorf("%d deliveries about deleted items, want 2: the private ones are never told of", n)
	}
	for event, want := range map[string]struct {
		key        string
		id, number int64
	}{
		"issues":       {"issue", public.ID, int64(public.Number)},
		"pull_request": {"pull_request", seenPullID, int64(seenPull)},
	} {
		var raw []byte
		if err := w.db.QueryRow(`SELECT d.payload FROM webhook_deliveries d JOIN webhooks h ON h.id = d.webhook_id
			WHERE h.repo_id = $1 AND d.event = $2 AND d.payload::jsonb->>'action' = 'deleted'`, w.repo.ID, event).Scan(&raw); err != nil {
			t.Fatalf("%s: %v", event, err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		item := map[string]any{"id": float64(want.id), "number": float64(want.number)}
		if !reflect.DeepEqual(got[want.key], item) || len(got) != 3 || got["repository"] == nil {
			t.Errorf("%s = %s, want only the ID and number of the item, and the repository", event, raw)
		}
	}
}
