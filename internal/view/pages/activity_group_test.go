package pages

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func pushEvent(actor, repo, branch string, total int, msg string) model.Event {
	payload, _ := json.Marshal(model.PushSummary{
		Branch:      branch,
		CommitTotal: total,
		Commits:     []model.CommitSummary{{SHA: "abc1234", Message: msg}, {SHA: "def5678", Message: "older"}},
	})
	return model.Event{
		ActorName: actor, OwnerName: "acme", RepoName: repo,
		EventType: model.EventPush, Payload: payload, CreatedAt: time.Now(),
	}
}

func TestGroupActivityRows_RunOfThree(t *testing.T) {
	rows := groupActivityRows([]model.Event{
		pushEvent("mk", "app", "main", 2, "newest"),
		pushEvent("mk", "app", "main", 1, "middle"),
		pushEvent("mk", "app", "main", 4, "oldest"),
	})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.CommitTotal != 7 || !r.Grouped {
		t.Errorf("CommitTotal = %d, Grouped = %v", r.CommitTotal, r.Grouped)
	}
	if len(r.Commits) != 1 || r.Commits[0].Message != "newest" {
		t.Errorf("Commits = %+v, want only the newest title", r.Commits)
	}
}

func TestGroupActivityRows_InterleavedActors(t *testing.T) {
	rows := groupActivityRows([]model.Event{
		pushEvent("mk", "app", "main", 1, "a"),
		pushEvent("yumi", "app", "main", 1, "b"),
		pushEvent("mk", "app", "main", 1, "c"),
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
}

func TestGroupActivityRows_DifferentBranchOrRepo(t *testing.T) {
	rows := groupActivityRows([]model.Event{
		pushEvent("mk", "app", "main", 1, "a"),
		pushEvent("mk", "app", "dev", 1, "b"),
		pushEvent("mk", "other", "dev", 1, "c"),
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
}

func TestGroupActivityRows_NonPushBreaksRun(t *testing.T) {
	star := model.Event{ActorName: "mk", OwnerName: "acme", RepoName: "app", EventType: model.EventStar}
	rows := groupActivityRows([]model.Event{
		pushEvent("mk", "app", "main", 1, "a"), star, pushEvent("mk", "app", "main", 1, "b"),
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
}

func TestGroupActivityRows_BadPayloadNeverGroups(t *testing.T) {
	bad := pushEvent("mk", "app", "main", 1, "x")
	bad.Payload = []byte("{not json")
	rows := groupActivityRows([]model.Event{bad, bad, pushEvent("mk", "app", "main", 1, "a")})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for _, r := range rows {
		if r.Grouped {
			t.Errorf("row grouped: %+v", r)
		}
	}
}

func TestGroupActivityRows_PageEdge(t *testing.T) {
	page1 := []model.Event{pushEvent("mk", "app", "main", 1, "a")}
	page2 := []model.Event{pushEvent("mk", "app", "main", 1, "b")}
	if n := len(groupActivityRows(page1)) + len(groupActivityRows(page2)); n != 2 {
		t.Fatalf("rows across pages = %d, want 2", n)
	}
}

func starEvent(actor, repo string) model.Event {
	return model.Event{ActorName: actor, OwnerName: "acme", RepoName: repo, EventType: model.EventStar, CreatedAt: time.Now()}
}

func TestGroupActivityRows_IdenticalStarsCount(t *testing.T) {
	rows := groupActivityRows([]model.Event{starEvent("mk", "w"), starEvent("mk", "w"), starEvent("mk", "w")})
	if len(rows) != 1 || rows[0].Count != 3 || rows[0].WhenTitle == "" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestGroupActivityRows_StarsAcrossRepositoriesFoldIntoOneRow(t *testing.T) {
	rows := groupActivityRows([]model.Event{starEvent("mk", "w"), starEvent("mk", "other"), starEvent("mk", "w"), starEvent("mk", "third")})
	if len(rows) != 1 || rows[0].RepoName != "acme/w" || !slices.Equal(rows[0].MoreRepos, []string{"acme/other", "acme/third"}) {
		t.Fatalf("rows = %+v; want one row for acme/w listing the other two", rows)
	}
}

func TestGroupActivityRows_StarRunEndsAtAnotherActor(t *testing.T) {
	rows := groupActivityRows([]model.Event{starEvent("mk", "w"), starEvent("ab", "other"), starEvent("mk", "third")})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
}

func TestGroupActivityRows_TwoActorsAndRunOfOne(t *testing.T) {
	rows := groupActivityRows([]model.Event{starEvent("mk", "w"), starEvent("ab", "w")})
	if len(rows) != 2 || rows[0].Count != 1 || rows[1].Count != 1 {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestGroupActivityRows_DistinctIssuesStaySeparate(t *testing.T) {
	mk := func(n string) model.Event {
		return model.Event{ActorName: "mk", OwnerName: "acme", RepoName: "w", EventType: model.EventIssueOpened,
			Payload: []byte(`{"number":` + n + `}`), CreatedAt: time.Now()}
	}
	if rows := groupActivityRows([]model.Event{mk("1"), mk("2")}); len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
}
