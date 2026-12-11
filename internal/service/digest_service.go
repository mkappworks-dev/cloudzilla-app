package service

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const digestHourUTC = 8

// DigestService mails daily digests at 08:00 UTC, and weekly ones on Mondays.
type DigestService struct {
	users  *store.UserStore
	notifs *NotificationService
	email  *EmailService
}

func NewDigestService(users *store.UserStore, notifs *NotificationService, email *EmailService) *DigestService {
	return &DigestService{users: users, notifs: notifs, email: email}
}

// DigestResult counts one slot's digests.
type DigestResult struct {
	Sent, Failed int
}

func (s *DigestService) Run(ctx context.Context) {
	for {
		slot := nextDigestSlot(time.Now())
		timer := time.NewTimer(time.Until(slot))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		res := s.Send(ctx, slot)
		if res.Sent > 0 || res.Failed > 0 {
			slog.Info("email digest finished", "sent", res.Sent, "failed", res.Failed)
		}
	}
}

func nextDigestSlot(now time.Time) time.Time {
	now = now.UTC()
	slot := time.Date(now.Year(), now.Month(), now.Day(), digestHourUTC, 0, 0, 0, time.UTC)
	if !now.Before(slot) {
		slot = slot.AddDate(0, 0, 1)
	}
	return slot
}

// Send mails the digests due at slot. Every instance runs it; each user's
// digest goes out once, from whichever instance claims it first.
func (s *DigestService) Send(ctx context.Context, slot time.Time) DigestResult {
	modes := []string{model.EmailDigestDaily}
	if slot.Weekday() == time.Monday {
		modes = append(modes, model.EmailDigestWeekly)
	}
	var res DigestResult
	for _, mode := range modes {
		users, err := s.users.ListUsersForDigest(ctx, mode)
		if err != nil {
			slog.Error("email digest: list users failed", "mode", mode, "error", err)
			s.fail(&res)
			continue
		}
		for _, u := range users {
			s.sendOne(ctx, &u, mode, slot, &res)
		}
	}
	return res
}

func (s *DigestService) sendOne(ctx context.Context, u *model.User, mode string, slot time.Time, res *DigestResult) {
	notifs, err := s.notifs.ListUnreadForDigest(ctx, u, mode)
	if err != nil {
		slog.Error("email digest: list notifications failed", "user_id", u.ID, "error", err)
		s.fail(res)
		return
	}
	if len(notifs) == 0 {
		return
	}
	// Claimed before sending: a failed send loses this slot's digest rather than risking two.
	claimed, err := s.users.ClaimDigest(ctx, u.ID, slot)
	if err != nil {
		slog.Error("email digest: claim failed", "user_id", u.ID, "error", err)
		s.fail(res)
		return
	}
	if !claimed {
		return
	}
	subject := fmt.Sprintf("Your %s Cloudzilla digest", mode)
	if err := s.email.send(u.Email, subject, digestBody(u, notifs)); err != nil {
		slog.Error("email digest: send failed", "user_id", u.ID, "error", err)
		s.fail(res)
		return
	}
	res.Sent++
	metrics.EmailDigests.WithLabelValues("sent").Inc()
}

func (s *DigestService) fail(res *DigestResult) {
	res.Failed++
	metrics.EmailDigests.WithLabelValues("error").Inc()
}

func digestBody(u *model.User, notifs []model.Notification) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<h2>Hello %s,</h2><p>Here are your unread notifications:</p><ul>", html.EscapeString(u.Username))
	for _, n := range notifs {
		fmt.Fprintf(&sb, "<li><a href=\"%s\">%s/%s #%d</a> — %s by %s</li>",
			n.SubjectURL, html.EscapeString(n.OwnerName), html.EscapeString(n.RepoName), n.SubjectID, string(n.Type), html.EscapeString(n.ActorName))
	}
	sb.WriteString("</ul>")
	return sb.String()
}
