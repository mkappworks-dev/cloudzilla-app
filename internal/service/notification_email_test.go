package service

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestUnsubscribeToken_RoundTripsAndRejectsTampering(t *testing.T) {
	k := newUnsubscribeKeys("secret-one")
	for _, want := range []UnsubscribeTarget{
		{UserID: 7, RepoID: 3, Kind: model.ThreadKindPull, Number: 12},
		{UserID: 7},
	} {
		tok := k.token(want)
		if got, err := k.parse(tok); err != nil || got != want {
			t.Errorf("parse(token(%+v)) = %+v, %v", want, got, err)
		}
		if _, err := newUnsubscribeKeys("secret-two").parse(tok); err != ErrBadUnsubscribeToken {
			t.Errorf("a token signed with another secret parsed: %v", err)
		}
		if _, err := k.parse(tok[:len(tok)-2]); err != ErrBadUnsubscribeToken {
			t.Errorf("a cut-short token parsed: %v", err)
		}
	}
	forged := k.token(UnsubscribeTarget{UserID: 7})
	other := k.token(UnsubscribeTarget{UserID: 8})
	head, _, _ := strings.Cut(other, ".")
	_, sig, _ := strings.Cut(forged, ".")
	if _, err := k.parse(head + "." + sig); err != ErrBadUnsubscribeToken {
		t.Errorf("another user's payload with this signature parsed: %v", err)
	}
	if _, err := (unsubscribeKeys{}).parse(forged); err != ErrBadUnsubscribeToken {
		t.Errorf("an unkeyed service accepted a token: %v", err)
	}
}

func headerOf(m Email, name string) string {
	for _, h := range m.Headers {
		if h[0] == name {
			return h[1]
		}
	}
	return ""
}

func captureMail() (*EmailService, *[]Email) {
	s := NewEmailService(config.SMTPConfig{}).WithLinks("https://cz.test/", "secret")
	var sent []Email
	s.deliver = func(m Email) error { sent = append(sent, m); return nil }
	return s, &sent
}

func TestSendNotification_ThreadsByThreadAndOffersUnsubscribe(t *testing.T) {
	s, sent := captureMail()
	u := emailPrefsUser(func(u *model.User) { u.ID = 7 })
	for _, id := range []int64{101, 102} {
		n := &model.Notification{ID: id, Type: model.NotifPRComment, ActorName: "bob", RepoID: 3, OwnerName: "o", RepoName: "r",
			SubjectID: 12, SubjectKind: model.ThreadKindPull, SubjectURL: "/o/r/pulls/12"}
		if err := s.SendNotification(context.Background(), u, n); err != nil {
			t.Fatal(err)
		}
	}
	if len(*sent) != 2 {
		t.Fatalf("sent %d emails, want 2", len(*sent))
	}
	a, b := (*sent)[0], (*sent)[1]
	ref := "<repo-3/pull/12@cz.test>"
	for _, m := range []Email{a, b} {
		if headerOf(m, "In-Reply-To") != ref || headerOf(m, "References") != ref {
			t.Errorf("thread headers = %q / %q, want %q", headerOf(m, "In-Reply-To"), headerOf(m, "References"), ref)
		}
		if headerOf(m, "List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" {
			t.Error("missing List-Unsubscribe-Post")
		}
	}
	if headerOf(a, "Message-ID") == headerOf(b, "Message-ID") || headerOf(a, "Message-ID") == ref {
		t.Errorf("Message-IDs %q, %q must differ from each other and from the thread ref", headerOf(a, "Message-ID"), headerOf(b, "Message-ID"))
	}

	unsub := strings.Trim(headerOf(a, "List-Unsubscribe"), "<>")
	tok, ok := strings.CutPrefix(unsub, "https://cz.test/notifications/unsubscribe/")
	if !ok {
		t.Fatalf("List-Unsubscribe = %q", unsub)
	}
	if got, err := s.unsub.parse(tok); err != nil || got != (UnsubscribeTarget{UserID: 7, RepoID: 3, Kind: model.ThreadKindPull, Number: 12}) {
		t.Errorf("unsubscribe token names %+v, %v; want this user's thread", got, err)
	}
	for _, want := range []string{`href="https://cz.test/o/r/pulls/12"`, `href="https://cz.test/settings#notifications"`, "Mute this thread", unsub} {
		if !strings.Contains(a.HTML, want) {
			t.Errorf("body missing %q:\n%s", want, a.HTML)
		}
	}
}

func TestSendNotification_WithoutAThreadUnsubscribesFromAllEmail(t *testing.T) {
	s, sent := captureMail()
	u := emailPrefsUser(func(u *model.User) { u.ID = 7 })
	n := &model.Notification{ID: 5, Type: model.NotifRunFailed, RepoID: 3, OwnerName: "o", RepoName: "r", SubjectID: 4,
		SubjectURL: "/o/r/actions/runs/4", SubjectTitle: "CI on main"}
	if err := s.SendNotification(context.Background(), u, n); err != nil {
		t.Fatal(err)
	}
	m := (*sent)[0]
	if headerOf(m, "In-Reply-To") != "" || headerOf(m, "Message-ID") != "<notification-5@cz.test>" {
		t.Errorf("headers = %v", m.Headers)
	}
	if !strings.Contains(m.HTML, "Unsubscribe from all notification email") || !strings.Contains(m.Subject, "Run #4 failed") {
		t.Errorf("subject %q, body:\n%s", m.Subject, m.HTML)
	}
}

func TestFormatNotifEmail_NewTypesHaveTheirOwnText(t *testing.T) {
	for _, typ := range []model.NotificationType{model.NotifReviewRequested, model.NotifAssigned, model.NotifRunFailed, model.NotifMirrorFailed, model.NotifDeletionRequested, model.NotifDeletionApproved, model.NotifDeletionDeclined} {
		subject, body := formatNotifEmail(&model.Notification{Type: typ, ActorName: "bob", OwnerName: "o", RepoName: "r", SubjectURL: "/x"}, "")
		if strings.Contains(subject, "New notification") || strings.Contains(body, "You have a new notification") {
			t.Errorf("%s fell back to the generic text", typ)
		}
	}
}

func TestFormatNotifEmail_DeclinedDeletionPointsToTheAnswer(t *testing.T) {
	_, body := formatNotifEmail(&model.Notification{Type: model.NotifDeletionDeclined, OwnerName: "o", RepoName: "r", SubjectURL: "/o/r/issues/4"}, "")
	if !strings.Contains(body, "answer") {
		t.Errorf("body:\n%s", body)
	}
}

func TestSendNotification_FollowedNamesNoRepository(t *testing.T) {
	s, sent := captureMail()
	u := emailPrefsUser(func(u *model.User) { u.ID = 7 })
	n := &model.Notification{ID: 6, Type: model.NotifFollowed, ActorID: 9, ActorName: "bob", SubjectID: 9, SubjectURL: "/bob"}
	if err := s.SendNotification(context.Background(), u, n); err != nil {
		t.Fatal(err)
	}
	m := (*sent)[0]
	if m.Subject != "bob started following you" || !strings.Contains(m.HTML, `href="https://cz.test/bob"`) {
		t.Errorf("subject %q, body:\n%s", m.Subject, m.HTML)
	}
	if headerOf(m, "List-ID") != "" || strings.Contains(m.Subject, "[/]") {
		t.Errorf("a followed email names a repository: %v", m.Headers)
	}
}

func TestHeaderValue_KeepsOneLine(t *testing.T) {
	if got := headerValue("a\r\nBcc: x@evil.test"); strings.ContainsAny(got, "\r\n") {
		t.Errorf("headerValue left a line break: %q", got)
	}
}

func TestFormatNotifEmail_MentionNamesTheThread(t *testing.T) {
	n := &model.Notification{Type: model.NotifMention, ActorName: "bob", OwnerName: "o", RepoName: "r", SubjectKind: model.ThreadKindPull,
		SubjectID: 4, SubjectURL: "/o/r/pulls/4", SubjectTitle: "Fix <retries>"}
	subject, body := formatNotifEmail(n, "")
	if subject != "[o/r] bob mentioned you in pull request #4: Fix <retries>" {
		t.Errorf("subject = %q", subject)
	}
	if !strings.Contains(body, `<a href="/o/r/pulls/4">#4 Fix &lt;retries&gt;</a>`) {
		t.Errorf("body = %s", body)
	}

	n.SubjectTitle = ""
	if subject, _ := formatNotifEmail(n, ""); subject != "[o/r] bob mentioned you in pull request #4" {
		t.Errorf("untitled subject = %q", subject)
	}
}
