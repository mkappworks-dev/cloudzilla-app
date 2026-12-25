package pages_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestNotifications_SubjectTitleAndPager(t *testing.T) {
	var sb strings.Builder
	data := view.NotificationsData{
		Groups: []model.NotificationGroup{{Notification: model.Notification{
			ID: 1, ActorName: "bob", Type: model.NotifPRMerged, OwnerName: "alice", RepoName: "demo",
			SubjectID: 7, SubjectURL: "/alice/demo/pulls/7", SubjectTitle: "Add retries", CreatedAt: time.Now(),
		}, Count: 1, Unread: 1}},
		Filter: "unread", Page: 3, TotalPages: 9, PerPage: 25, Total: 210, UnreadCount: 210,
	}
	if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()
	for _, want := range []string{
		"Add retries",
		"@bob merged PR #7",
		`hx-post="/api/v1/notifications/done?filter=unread&amp;page=3"`,
		`href="/notifications?filter=unread&amp;page=2"`,
		`href="/notifications?filter=unread&amp;page=4"`,
		"Page 3 of 9",
		"51–51",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestNotifications_RowActions(t *testing.T) {
	var sb strings.Builder
	data := view.NotificationsData{
		Groups: []model.NotificationGroup{
			{Notification: model.Notification{ID: 1, ActorName: "bob", Type: model.NotifIssueComment, SubjectKind: model.ThreadKindIssue, RepoID: 10, OwnerName: "alice", RepoName: "demo", SubjectID: 1, SubjectURL: "/alice/demo/issues/1", CreatedAt: time.Now()}, Count: 1, Unread: 1},
			{Notification: model.Notification{ID: 2, ActorName: "bob", Type: model.NotifPRComment, SubjectKind: model.ThreadKindPull, RepoID: 11, OwnerName: "alice", RepoName: "plain", SubjectID: 2, SubjectURL: "/alice/plain/pulls/2", Read: true, CreatedAt: time.Now()}, Count: 1, Unread: 0},
			{Notification: model.Notification{ID: 3, ActorName: "bob", Type: model.NotifRepoTransfer, RepoID: 10, OwnerName: "alice", RepoName: "demo", SubjectID: 3, SubjectURL: "/repos/transfers", CreatedAt: time.Now()}, Count: 1, Unread: 1},
			{Notification: model.Notification{ID: 4, ActorName: "bob", Type: model.NotifMention, RepoID: 10, OwnerName: "alice", RepoName: "demo", SubjectID: 4, SubjectURL: "/alice/demo/wiki", CreatedAt: time.Now()}, Count: 1, Unread: 1},
		},
		Filter: "inbox", Page: 1, TotalPages: 1, PerPage: 25, Total: 4, UnreadCount: 3,
	}
	if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()

	if got := strings.Count(out, `name="ids"`); got != 4 {
		t.Errorf("row checkboxes = %d, want 4", got)
	}
	if got := strings.Count(out, `hx-post="/api/v1/notifications/unsubscribe"`); got != 3 {
		t.Errorf("active unsubscribe hx-posts = %d, want 3 (2 row buttons + the bulk bar)", got)
	}
	if got := strings.Count(out, `title="Unsubscribe: mute this thread. Repo watch unchanged."`); got != 2 {
		t.Errorf("enabled Unsubscribe tooltips = %d, want 2", got)
	}
	for _, want := range []string{"A repository transfer has no thread to unsubscribe from", "This notification has no thread to unsubscribe from"} {
		if !strings.Contains(out, want) {
			t.Errorf("disabled Unsubscribe tooltip %q missing", want)
		}
	}
	if got := strings.Count(out, " disabled>"); got != 4 {
		t.Errorf("disabled buttons = %d, want 4 (Save and Unsubscribe on the transfer and null-kind rows)", got)
	}
	for _, want := range []string{"A repository transfer has no thread to save", "This notification has no thread to save"} {
		if !strings.Contains(out, want) {
			t.Errorf("disabled Save tooltip %q missing", want)
		}
	}
	if strings.Contains(out, "stop watching") || strings.Contains(out, "not watching") {
		t.Error("Unsubscribe still talks about the repo watch")
	}
	if got := strings.Count(out, `data-notif-read>`); got != 3 {
		t.Errorf("Mark as read buttons = %d, want 3 (read rows have none)", got)
	}
	if got := strings.Count(out, `data-notif-unread>`); got != 1 {
		t.Errorf("Mark as unread buttons = %d, want 1 (only the read row)", got)
	}
	if strings.Contains(out, "Done") || strings.Contains(out, "Mark as done") {
		t.Error("the inbox still says Done; want Mark as read throughout")
	}
	for _, want := range []string{`hx-post="/api/v1/notifications/unread"`, "Mark as unread (u)", "Mark as read (e)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	for _, want := range []string{`hx-post="/api/v1/notifications/done"`, `hx-post="/api/v1/notifications/unsubscribe"`, `hx-include="#notifications-form"`, `title="Mute the selected threads"`} {
		if !strings.Contains(out, want) {
			t.Errorf("bulk bar missing %q", want)
		}
	}
}

func TestNotifications_TitlesForDeliveredTypes(t *testing.T) {
	for _, tc := range []struct {
		typ  model.NotificationType
		want string
	}{
		{model.NotifPRReview, "@bob reviewed PR #7"},
		{model.NotifMention, "@bob mentioned you"},
		{model.NotifMention, "Pull request #7"},
		{model.NotifDiscussionReply, "@bob replied in a discussion"},
		{model.NotifReviewRequested, "@bob requested your review on PR #7"},
		{model.NotifAssigned, "@bob assigned you to PR #7"},
		{model.NotifRunFailed, "Run #7 failed"},
		{model.NotifMirrorFailed, "Mirror sync is failing"},
	} {
		var sb strings.Builder
		data := view.NotificationsData{Groups: []model.NotificationGroup{{Notification: model.Notification{
			ID: 1, ActorName: "bob", Type: tc.typ, OwnerName: "alice", RepoName: "demo", SubjectKind: model.ThreadKindPull,
			SubjectID: 7, SubjectURL: "/alice/demo/pull/7", CreatedAt: time.Now(),
		}, Count: 1, Unread: 1}}}
		if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
			t.Fatalf("%s: render: %v", tc.typ, err)
		}
		if !strings.Contains(sb.String(), tc.want) {
			t.Errorf("%s: title %q not rendered", tc.typ, tc.want)
		}
	}
}

func TestNotifications_NavAndEmptyStateKeepTheFilters(t *testing.T) {
	var sb strings.Builder
	data := view.NotificationsData{Filter: "unread", Reason: "assigned", Repo: "a/b", Text: "crash", Page: 1, TotalPages: 1, PerPage: 25}
	if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()
	for _, want := range []string{
		`href="/notifications?q=crash&amp;reason=assigned&amp;repo=a%2Fb"`,
		`href="/notifications?filter=read&amp;q=crash&amp;reason=assigned&amp;repo=a%2Fb"`,
		`href="/notifications?filter=saved&amp;q=crash&amp;reason=assigned&amp;repo=a%2Fb"`,
		`No notifications match these filters.`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if !regexp.MustCompile(`href="/notifications\?filter=unread[^"]*"[^>]*aria-current="page"`).MatchString(out) {
		t.Error("the active tab is not marked aria-current")
	}
	if strings.Contains(out, "Mark all as read") {
		t.Error("Mark all as read would reach rows the filters hide")
	}
}

func TestNotifications_ThreadCountAndShortcuts(t *testing.T) {
	var sb strings.Builder
	data := view.NotificationsData{
		Groups: []model.NotificationGroup{{Notification: model.Notification{
			ID: 9, ActorName: "bob", Type: model.NotifIssueComment, SubjectKind: model.ThreadKindIssue, OwnerName: "alice", RepoName: "demo",
			SubjectID: 4, SubjectURL: "/alice/demo/issues/4", CreatedAt: time.Now(),
		}, Count: 5, Unread: 2}},
		Filter: "inbox", Page: 1, TotalPages: 1, PerPage: 25, Total: 1,
	}
	if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()
	for _, want := range []string{
		`>5 notifications on this thread<`,
		`id="shortcuts-dialog"`,
		`data-shortcuts-open`,
		`aria-keyshortcuts="?"`,
		"Next notification",
		"Previous notification",
		"Mark as read",
		"Mark as unread",
		"Select or deselect",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestNotifications_SelectAllAcrossPages(t *testing.T) {
	render := func(total int) string {
		var sb strings.Builder
		data := view.NotificationsData{
			Groups: []model.NotificationGroup{{Notification: model.Notification{ID: 1, ActorName: "bob", Type: model.NotifIssueComment, SubjectKind: model.ThreadKindIssue, RepoID: 10, OwnerName: "alice", RepoName: "demo", SubjectID: 1, SubjectURL: "/alice/demo/issues/1", CreatedAt: time.Now()}, Count: 3, Unread: 1}},
			Filter: "inbox", Page: 1, TotalPages: 2, PerPage: 25, Total: total, UnreadCount: 1,
		}
		if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
			t.Fatalf("render: %v", err)
		}
		return sb.String()
	}

	out := render(372)
	for _, want := range []string{`name="all" value="1"`, "Select all 372 threads", "All 372 threads selected", "Clear selection", "3 updates"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if out := render(1); strings.Contains(out, "Select all 1 thread") {
		t.Error("offered select-all when everything is already on the page")
	}
}

func TestNotifications_FilteredSearchWithNoHits(t *testing.T) {
	render := func(text string) string {
		var sb strings.Builder
		data := view.NotificationsData{
			Filter: "unread", Text: text, Page: 1, TotalPages: 1, PerPage: 25,
			All: service.NotifTabCounts{Inbox: 14, Unread: 9, Read: 5, Saved: 3},
		}
		if text == "" {
			data.InboxCount, data.UnreadCount, data.ReadCount, data.SavedCount = 14, 9, 5, 3
		}
		if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
			t.Fatalf("render: %v", err)
		}
		return sb.String()
	}

	out := render("zzzz")
	for _, want := range []string{
		`title="0 of 14 match the filters"`,
		`title="0 of 9 match the filters"`,
		"No notifications match these filters.",
		`href="/notifications?filter=unread" class="mt-1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("filtered output missing %q", want)
		}
	}

	if out := render(""); strings.Contains(out, "match the filters") || strings.Contains(out, ">Clear filters<") {
		t.Error("an unfiltered inbox shows filtered counts or a Clear filters link")
	}
}

func TestNotifications_TitledMentionNamesTheThread(t *testing.T) {
	var sb strings.Builder
	data := view.NotificationsData{Groups: []model.NotificationGroup{{Notification: model.Notification{
		ID: 1, ActorName: "bob", Type: model.NotifMention, OwnerName: "alice", RepoName: "demo", SubjectKind: model.ThreadKindIssue,
		SubjectID: 4, SubjectURL: "/alice/demo/issues/4", SubjectTitle: "Flaky test on push", CreatedAt: time.Now(),
	}, Count: 1, Unread: 1}}}
	if err := pages.Notifications(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{"Flaky test on push", "@bob mentioned you in issue #4"} {
		if !strings.Contains(sb.String(), want) {
			t.Errorf("output missing %q", want)
		}
	}
}
