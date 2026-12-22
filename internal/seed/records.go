package seed

import (
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// seedDeletedAccounts leaves work by two people who are gone, because every page that names people must also show the
// ghost, once, without a link.
func (s *seeder) seedDeletedAccounts() error {
	if len(s.repos) == 0 {
		return nil
	}
	r, admin := s.repos[0], s.people[0]
	pr, err := s.openPull(r)
	if err != nil {
		return err
	}
	categories, err := s.svcs.Discussion.ListCategories(s.ctx)
	if err != nil {
		return err
	}
	if len(categories) == 0 {
		return fmt.Errorf("no discussion categories")
	}
	d, err := s.svcs.Discussion.Create(s.ctx, r.OwnerName, r.Name, admin.ID, admin.Username, categories[0].ID,
		"Who looks after the nightly job now?", "The two people who set it up have left.")
	if err != nil {
		return err
	}
	s.report.Discussions++

	for _, gone := range []struct{ username, review, reply string }{
		{"former-member", "Looks right to me.", "I wrote it, but this is my last week. The notes are in the wiki."},
		{"former-reviewer", "The names are clear now.", "I can explain it to whoever takes over."},
	} {
		u, err := s.svcs.User.Create(s.ctx, gone.username, gone.username+"@example.test", s.opts.Password)
		if err != nil {
			return fmt.Errorf("create %s: %w", gone.username, err)
		}
		if pr != nil {
			if _, err := s.svcs.PullReview.SubmitReview(s.ctx, r.OwnerName, r.Name, pr.Number, u.ID, u.Username, "commented", gone.review, ""); err != nil {
				return err
			}
		}
		if _, err := s.svcs.Discussion.CreateReply(s.ctx, *d, u.ID, u.Username, gone.reply, nil); err != nil {
			return err
		}
		if err := s.svcs.User.DeleteUser(s.ctx, u.ID); err != nil {
			return fmt.Errorf("delete %s: %w", gone.username, err)
		}
		if err := s.audit(admin, model.AuditActionAdminUserDelete, model.AuditTargetUser, u.ID, u.Username, map[string]any{"email": u.Email}); err != nil {
			return err
		}
	}
	return nil
}

// openPull rereads the state: r.pulls holds each pull request as it was created.
func (s *seeder) openPull(r *seedRepo) (*model.PullRequest, error) {
	for i := len(r.pulls) - 1; i >= 0; i-- {
		pr, err := s.svcs.Pull.Get(s.ctx, r.OwnerName, r.Name, r.pulls[i].Number)
		if err != nil {
			return nil, err
		}
		if pr.State == model.PRStateOpen {
			return pr, nil
		}
	}
	return nil, nil
}

// audit records an action the way a handler does. The addresses come from the documentation ranges.
func (s *seeder) audit(actor *person, action, targetType string, targetID int64, targetName string, metadata map[string]any) error {
	ip := netip.AddrFrom4([4]byte{203, 0, 113, byte(1 + actor.ID%250)})
	if actor.ID%4 == 0 {
		ip = netip.MustParseAddr(fmt.Sprintf("2001:db8:85a3::8a2e:370:%x", actor.ID))
	}
	req := &http.Request{
		RemoteAddr: netip.AddrPortFrom(ip, 443).String(),
		Header:     http.Header{"User-Agent": {"Mozilla/5.0 (seed)"}},
	}
	return s.svcs.AuditLog.RecordNow(s.ctx, req, actor.ID, actor.Username, action, targetType, targetID, targetName, metadata)
}

// seedAuditLog runs last, since seeding calls services and only handlers record audit entries. The less common actions
// end up on the first page.
func (s *seeder) seedAuditLog() error {
	admin := s.people[0]
	for _, r := range s.repos {
		if err := s.audit(r.owners[0], model.AuditActionRepoCreate, model.AuditTargetRepo, r.ID, r.Name, nil); err != nil {
			return err
		}
	}
	for _, p := range s.people {
		if err := s.audit(p, model.AuditActionLogin, model.AuditTargetUser, p.ID, p.Username, nil); err != nil {
			return err
		}
	}
	for _, o := range s.orgs {
		if err := s.audit(o.owners[0], model.AuditActionOrgRename, model.AuditTargetOrg, o.ID, o.Name,
			map[string]any{"from": o.Name + "-old", "to": o.Name}); err != nil {
			return err
		}
	}
	if len(s.repos) > 0 {
		r := s.repos[0]
		if err := s.audit(r.owners[0], model.AuditActionRepoRename, model.AuditTargetRepo, r.ID, r.Name,
			map[string]any{"from": r.Name + "-draft", "to": r.Name}); err != nil {
			return err
		}
	}
	for _, e := range []struct {
		action   string
		metadata map[string]any
	}{
		{model.AuditActionPasswordChange, nil},
		{model.AuditActionTokenCreate, map[string]any{"source": "device login", "token": "cz on laptop"}},
		{model.AuditActionAdminModeEnter, map[string]any{"expires_at": s.opts.Now.Add(time.Hour).UTC().Format(time.RFC3339)}},
	} {
		if err := s.audit(admin, e.action, model.AuditTargetUser, admin.ID, admin.Username, e.metadata); err != nil {
			return err
		}
	}
	// A command has no address and no account behind it.
	return s.svcs.AuditLog.RecordOffline(s.ctx, "cz-admin", model.AuditActionPasswordResetLink, model.AuditTargetUser, admin.ID, admin.Username, nil)
}
