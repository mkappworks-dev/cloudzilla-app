package pages_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestAuditLog_TimesLinksAndDateFilter(t *testing.T) {
	var sb strings.Builder
	data := view.AuditLogData{
		Entries: []model.AuditEntry{{
			ActorName: "ada", ActorUsername: "ada", TargetType: "user", TargetName: "bob", TargetPath: "/bob",
			Action: "admin.mode.enter", CreatedAt: time.Now(),
			Metadata: map[string]any{"expires_at": "2026-12-13T17:48:34Z", "path": "/admin"},
		}, {
			ActorName: "gone", TargetType: "repo", TargetName: "o/deleted", Action: "repo.delete", CreatedAt: time.Now(),
		}},
		Filter:     model.AuditFilter{ActorName: "ad", From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
		TotalCount: 120, Page: 1, PerPage: 50,
	}
	if err := pages.AuditLog(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	// static/local-time.js leaves a time with a mode alone: the filters are UTC days, so the rows must be UTC too.
	if n := strings.Count(out, "<time "); n == 0 || n != strings.Count(out, `data-local-time="fixed"`) {
		t.Errorf("every <time> on the audit log should opt out of local-time.js: %d times, %d fixed", n, strings.Count(out, `data-local-time="fixed"`))
	}
	for _, want := range []string{
		`<time datetime="2026-12-13T17:48:34Z" title="2026-12-13T17:48:34Z" data-local-time="fixed">`,
		`href="/ada"`, `href="/bob"`,
		`name="actor"`, `value="ad"`, `name="from"`, `value="2026-12-01"`, `name="to"`,
		`actor=ad&amp;`, `from=2026-12-01`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Contains(out, `>2026-12-13T17:48:34Z<`) {
		t.Error("a time detail still renders as a raw ISO string")
	}
	if strings.Contains(out, `href="/gone"`) || strings.Contains(out, `o/deleted</a>`) {
		t.Error("an actor or target that no longer exists is linked")
	}
	if !strings.Contains(out, `/admin`) {
		t.Error("a plain detail value is missing")
	}
}

func TestAuditLog_FiltersAreSelectsWithReadableLabels(t *testing.T) {
	out := render(t, pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50, Filter: model.AuditFilter{Action: "admin.user.suspend", TargetType: "repo"}}))
	for _, want := range []string{
		`id="filter-action"`, `Suspended a user (admin.user.suspend)</option>`,
		`value="admin.user.suspend" selected`, `id="filter-target-type"`, `value="repo" selected`,
		`Through (UTC, day included)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("audit log filter bar lacks %q", want)
		}
	}
	if !strings.Contains(out, "<select") || strings.Contains(out, `type="date"`) {
		t.Errorf("date filters should use the calendar field that reads like the rows, not the browser's locale format")
	}
}

func TestAuditLog_UnknownActionStaysSelected(t *testing.T) {
	out := render(t, pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50, Filter: model.AuditFilter{Action: "legacy.thing"}}))
	if !strings.Contains(out, `value="legacy.thing" selected`) {
		t.Errorf("a bookmarked action outside the known list must stay selected")
	}
}

func TestAuditLog_EmptyResultNamesTheFilters(t *testing.T) {
	f := model.AuditFilter{ActorName: "alice", Action: "login", From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)}
	out := render(t, pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50, Filter: f}))
	for _, want := range []string{"No entries match these filters", "actor starts with “alice”", "action: Signed in", "from Dec 1, 2026", "through Dec 14, 2026", ">Clear filters<"} {
		if !strings.Contains(out, want) {
			t.Errorf("filtered empty state lacks %q", want)
		}
	}
	plain := render(t, pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50}))
	if !strings.Contains(plain, "No audit log entries found.") || strings.Contains(plain, "Clear filters") {
		t.Errorf("an unfiltered empty log is just empty")
	}
}

func TestAuditLog_AContributionChangeReadsInWords(t *testing.T) {
	out := render(t, pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50, TotalCount: 1, Entries: []model.AuditEntry{{
		Action: model.AuditActionContributionsUpdate, CreatedAt: time.Now(),
		Metadata: map[string]any{
			"issues":            map[string]any{"old": "everyone", "new": "approved"},
			"pull_requests":     map[string]any{"old": "approved", "new": "writers"},
			"deletion_requests": map[string]any{"old": true, "new": false},
			"added":             []any{"ada"},
		},
	}}}))
	for _, want := range []string{
		"Everyone who can read → Write access and approved contributors", "Write access and approved contributors → Write access only",
		"Authors can ask an administrator → Administrators only", "ada",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(out, "&#34;old&#34;") {
		t.Error("a change still shows as JSON")
	}
}
