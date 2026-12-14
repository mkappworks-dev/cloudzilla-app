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
