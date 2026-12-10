package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrLDAPSyncAbandoned stops a sync that would leave no LDAP account a
// superadmin: more likely a moved group or a broken Directory than intent.
var ErrLDAPSyncAbandoned = errors.New("ldap sync would demote every ldap superadmin; abandoned")

// ldapSyncPoll is how often the scheduler checks whether a sync is due.
const ldapSyncPoll = time.Minute

const ldapSyncRetry = 5 * time.Minute

// LDAPSyncReport counts what one sync did.
type LDAPSyncReport struct {
	Checked, Promoted, Demoted int
}

// RunLDAPSync syncs LDAP roles every sync_interval_minutes until ctx ends.
// Each instance keeps its own schedule; an advisory lock stops two running at once.
func (s *SSOService) RunLDAPSync(ctx context.Context) {
	ticker := time.NewTicker(ldapSyncPoll)
	defer ticker.Stop()
	var last time.Time
	for {
		s.syncLDAPIfDue(ctx, &last)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *SSOService) syncLDAPIfDue(ctx context.Context, last *time.Time) {
	cfg, err := s.GetConfig(ctx, "ldap")
	if err != nil {
		slog.Error("ldap sync: config lookup failed", "error", err)
		return
	}
	if cfg == nil || !cfg.Enabled {
		return
	}
	interval := ldapSyncInterval(cfg.Config)
	now := s.clock()
	if interval == 0 || (!last.IsZero() && now.Sub(*last) < interval) {
		return
	}
	*last = now
	var report LDAPSyncReport
	defer func() {
		// A failed run retries in ldapSyncRetry rather than a whole interval later.
		if err != nil && interval > ldapSyncRetry {
			*last = now.Add(ldapSyncRetry - interval)
		}
	}()
	ran, err := s.store.TryExclusive(ctx, "ldap-sync", func(ctx context.Context) error {
		report, err = s.SyncLDAPRoles(ctx)
		return err
	})
	switch {
	case err != nil:
		slog.Error("ldap sync failed; no roles changed after the error", "error", err)
	case ran:
		slog.Info("ldap sync", "checked", report.Checked, "promoted", report.Promoted, "demoted", report.Demoted)
	}
}

type ldapRoleChange struct {
	account model.SSOAccount
	role    ldapRole
}

// SyncLDAPRoles reads every LDAP account's entry as the sync account and sets
// its role as sign-in would. An account the Directory reports missing or
// AD-disabled is demoted, never suspended. Every entry is read before any role
// changes, so a connection, bind or server error changes nothing.
func (s *SSOService) SyncLDAPRoles(ctx context.Context) (LDAPSyncReport, error) {
	var report LDAPSyncReport
	cfg, err := s.GetConfig(ctx, "ldap")
	if err != nil || cfg == nil || !cfg.Enabled {
		return report, err
	}
	rules, err := parseLDAPGroupMap(cfg.Config[model.LDAPKeyGroupMap])
	if err != nil || len(rules) == 0 {
		return report, err
	}
	password, err := s.openLDAPSyncPassword(cfg.Config)
	if errors.Is(err, errNoLDAPSyncAccount) {
		return report, nil
	}
	if err != nil {
		return report, err
	}
	accounts, err := s.store.ListAccounts(ctx, "ldap")
	if err != nil || len(accounts) == 0 {
		return report, err
	}

	plan, err := s.planLDAPSync(cfg.Config, password, rules, accounts)
	if err != nil {
		return report, err
	}
	report.Checked = len(accounts)

	active, demoted := 0, 0
	for _, a := range accounts {
		if a.IsSuperadmin && !a.Suspended {
			active++
		}
	}
	for _, c := range plan {
		if !c.role.superadmin && c.account.IsSuperadmin && !c.account.Suspended {
			demoted++
		}
	}
	if active > 0 && demoted == active {
		if s.audit != nil {
			if err := s.audit.RecordOffline(ctx, "ldap", model.AuditActionLDAPSyncAbandon, "", 0, "",
				map[string]any{"superadmins": active}); err != nil {
				slog.Error("ldap sync: audit write failed", "error", err)
			}
		}
		return report, ErrLDAPSyncAbandoned
	}

	for _, c := range plan {
		changed, err := s.applyLDAPRole(ctx, c.account.UserID, c.account.Username, c.account.IsSuperadmin, c.role, "sync")
		if err != nil {
			return report, err
		}
		switch {
		case !changed:
		case c.role.superadmin:
			report.Promoted++
		default:
			report.Demoted++
		}
	}
	return report, nil
}

// planLDAPSync reads each account's entry over one connection bound as the
// sync account and returns the accounts whose role should change.
func (s *SSOService) planLDAPSync(config map[string]string, password string, rules []ldapGroupRule, accounts []model.SSOAccount) ([]ldapRoleChange, error) {
	conn, err := dialLDAP(ldapAddr(config), ldapUseTLS(config))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.bind(config[model.LDAPKeySyncBindDN], password); err != nil {
		return nil, fmt.Errorf("sync account: %w", err)
	}
	// OpenLDAP answers noSuchObject for an entry the bound DN may not see, so
	// unless the sync account can see the superadmin groups, a not-found
	// account proves nothing. A group missing here was moved or renamed.
	for _, r := range rules {
		if r.role != model.LDAPRoleSuperadmin {
			continue
		}
		if _, err := conn.readEntry(r.dn); err != nil {
			return nil, fmt.Errorf("sync account can't read group %s: %w", r.dn, err)
		}
	}
	var plan []ldapRoleChange
	for _, a := range accounts {
		entry, err := conn.readEntry(a.SSOID, "memberOf", "userAccountControl")
		var role ldapRole
		switch {
		case errors.Is(err, errLDAPNoSuchObject):
			role = ldapRole{reason: "not_found"}
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", a.Username, err)
		case adAccountDisabled(entry):
			role = ldapRole{reason: "disabled"}
		default:
			role = ldapRoleFor(rules, entry["memberof"])
		}
		switch {
		case role.superadmin == a.IsSuperadmin:
		case role.superadmin && a.Suspended:
			// A suspended account can't be promoted; it waits for unsuspension and a sign-in.
		default:
			plan = append(plan, ldapRoleChange{account: a, role: role})
		}
	}
	return plan, nil
}
