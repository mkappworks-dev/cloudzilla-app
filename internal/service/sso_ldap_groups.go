package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const ldapSyncPasswordPurpose = "ldap-sync-password"

// ldapMaxSyncInterval is a week; a longer gap is no longer a sync.
const ldapMaxSyncInterval = 7 * 24 * 60

// SSOSettingError refuses a save with a message the settings page shows as is.
type SSOSettingError struct{ Message string }

func (e *SSOSettingError) Error() string { return e.Message }
func (e *SSOSettingError) Unwrap() error { return ErrSSOInvalidSetting }

func settingError(msg string) error { return &SSOSettingError{Message: msg} }

// ldapGroupRule maps one group, by normalised DN, to an instance role.
type ldapGroupRule struct {
	role string
	dn   string
	norm string
}

// parseLDAPGroupMap reads one "role: group DN" per line. The role comes first
// because a DN may itself hold a colon; blank lines are skipped.
func parseLDAPGroupMap(text string) ([]ldapGroupRule, error) {
	var rules []ldapGroupRule
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		role, dn, ok := strings.Cut(line, ":")
		role, dn = strings.ToLower(strings.TrimSpace(role)), strings.TrimSpace(dn)
		if !ok || dn == "" || (role != model.LDAPRoleSuperadmin && role != model.LDAPRoleUser) {
			return nil, settingError(fmt.Sprintf("Group mapping line %d: write superadmin or user, a colon, then the group's DN.", i+1))
		}
		norm := normalizeLDAPDN(dn)
		if seen[norm] {
			return nil, settingError(fmt.Sprintf("Group mapping line %d: that group is already mapped.", i+1))
		}
		seen[norm] = true
		rules = append(rules, ldapGroupRule{role: role, dn: dn, norm: norm})
	}
	return rules, nil
}

func formatLDAPGroupMap(rules []ldapGroupRule) string {
	lines := make([]string, len(rules))
	for i, r := range rules {
		lines[i] = r.role + ": " + r.dn
	}
	return strings.Join(lines, "\n")
}

// normalizeLDAPDN lowercases a DN and drops the spaces around its separators,
// so "CN=Admins, DC=Example" matches "cn=admins,dc=example". Attribute types
// and the values directories use for groups compare case-insensitively.
func normalizeLDAPDN(dn string) string {
	var rdns []string
	var cur strings.Builder
	escaped := false
	for _, c := range dn {
		switch {
		case escaped:
			escaped = false
			cur.WriteRune(c)
		case c == '\\':
			escaped = true
			cur.WriteRune(c)
		case c == ',':
			rdns = append(rdns, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	rdns = append(rdns, cur.String())
	for i, rdn := range rdns {
		typ, val, ok := strings.Cut(rdn, "=")
		if ok {
			rdn = strings.TrimSpace(typ) + "=" + strings.TrimSpace(val)
		}
		rdns[i] = strings.ToLower(strings.TrimSpace(rdn))
	}
	return strings.Join(rdns, ",")
}

// ldapRole is the role the Directory gives an account, and why.
type ldapRole struct {
	superadmin bool
	// groups are the mapped superadmin groups the account is a direct member of.
	groups []string
	// reason is "groups", or "not_found" or "disabled" when sync demotes.
	reason string
}

// ldapRoleFor maps memberOf to a role. Non-membership demotes: while the map
// is set, the Directory decides both ways. A "user" rule grants nothing more
// than no rule at all; it documents the group.
func ldapRoleFor(rules []ldapGroupRule, memberOf []string) ldapRole {
	member := map[string]bool{}
	for _, dn := range memberOf {
		member[normalizeLDAPDN(dn)] = true
	}
	role := ldapRole{reason: "groups"}
	for _, r := range rules {
		if r.role == model.LDAPRoleSuperadmin && member[r.norm] {
			role.superadmin = true
			role.groups = append(role.groups, r.dn)
		}
	}
	return role
}

// adAccountDisabled reports Active Directory's ACCOUNTDISABLE flag (bit 2 of userAccountControl).
func adAccountDisabled(entry ldapEntry) bool {
	for _, v := range entry["useraccountcontrol"] {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n&2 != 0 {
			return true
		}
	}
	return false
}

func ldapAddr(config map[string]string) string {
	port := strings.TrimSpace(config[model.LDAPKeyPort])
	if port == "" {
		port = "389"
	}
	return net.JoinHostPort(strings.TrimSpace(config[model.LDAPKeyHost]), port)
}

func ldapUseTLS(config map[string]string) bool { return config[model.LDAPKeyUseTLS] == "true" }

// sameLDAPEndpoint reports whether a and b send a bind to the same place, the
// condition for reusing a saved password with a.
func sameLDAPEndpoint(a, b map[string]string) bool {
	return strings.EqualFold(ldapAddr(a), ldapAddr(b)) && ldapUseTLS(a) == ldapUseTLS(b)
}

func ldapSyncInterval(config map[string]string) time.Duration {
	n, err := strconv.Atoi(config[model.LDAPKeySyncInterval])
	if err != nil || n < model.LDAPMinSyncInterval {
		return 0
	}
	return time.Duration(n) * time.Minute
}

// prepareLDAPSettings checks config and seals the sync password. On the way in
// config[LDAPKeySyncPassword] is the password as typed, empty to keep the one
// saved in prev; on the way out it is sealed.
func (s *SSOService) prepareLDAPSettings(config, prev map[string]string) error {
	rules, err := parseLDAPGroupMap(config[model.LDAPKeyGroupMap])
	if err != nil {
		return err
	}
	config[model.LDAPKeyGroupMap] = formatLDAPGroupMap(rules)
	if len(rules) > 0 && !strings.Contains(config[model.LDAPKeyBindDNTmpl], "=") {
		return settingError("Group mapping reads the account's own entry, so the Bind DN Template must make a DN, such as uid=%s,ou=people,dc=example,dc=com.")
	}

	config[model.LDAPKeySyncBindDN] = strings.TrimSpace(config[model.LDAPKeySyncBindDN])
	typed := config[model.LDAPKeySyncPassword]
	config[model.LDAPKeySyncPassword] = ""
	switch {
	case config[model.LDAPKeySyncBindDN] == "":
		if typed != "" {
			return settingError("Fill in the sync bind DN the password belongs to.")
		}
	case typed != "":
		if s.secrets == nil {
			return settingError("A sync password needs security.secret_key, which is not set on this instance: it seals the password.")
		}
		sealed, err := s.secrets.Seal(ldapSyncPasswordPurpose, []byte(typed))
		if err != nil {
			return err
		}
		config[model.LDAPKeySyncPassword] = base64.StdEncoding.EncodeToString(sealed)
	case prev[model.LDAPKeySyncPassword] != "":
		if !sameLDAPEndpoint(config, prev) {
			return settingError("Host, port or TLS changed, so type the sync password again: a saved password is only sent where it was saved for.")
		}
		if _, err := s.openLDAPSyncPassword(prev); err != nil {
			return settingError("The saved sync password can't be opened with this instance's security.secret_key. Type it again.")
		}
		config[model.LDAPKeySyncPassword] = prev[model.LDAPKeySyncPassword]
	}

	minutes := 0
	if v := strings.TrimSpace(config[model.LDAPKeySyncInterval]); v != "" {
		minutes, err = strconv.Atoi(v)
		if err != nil || minutes < 0 || (minutes > 0 && minutes < model.LDAPMinSyncInterval) || minutes > ldapMaxSyncInterval {
			return settingError(fmt.Sprintf("Sync every 0 minutes (off), or from %d to %d.", model.LDAPMinSyncInterval, ldapMaxSyncInterval))
		}
	}
	config[model.LDAPKeySyncInterval] = ""
	if minutes > 0 {
		if config[model.LDAPKeySyncPassword] == "" {
			return settingError("Periodic sync needs a sync bind DN and password.")
		}
		if len(rules) == 0 {
			return settingError("Periodic sync applies the group mapping, so add one first.")
		}
		config[model.LDAPKeySyncInterval] = strconv.Itoa(minutes)
	}
	return nil
}

var errNoLDAPSyncAccount = errors.New("no ldap sync account saved")

func (s *SSOService) openLDAPSyncPassword(config map[string]string) (string, error) {
	sealedB64 := config[model.LDAPKeySyncPassword]
	if sealedB64 == "" || config[model.LDAPKeySyncBindDN] == "" {
		return "", errNoLDAPSyncAccount
	}
	if s.secrets == nil {
		return "", ErrSSONoSecretKey
	}
	sealed, err := base64.StdEncoding.DecodeString(sealedB64)
	if err != nil {
		return "", fmt.Errorf("ldap sync password: %w", err)
	}
	pw, err := s.secrets.Open(ldapSyncPasswordPurpose, sealed)
	if err != nil {
		return "", fmt.Errorf("ldap sync password: %w", err)
	}
	return string(pw), nil
}

// directoryRole reads the account at dn's groups. It reads as the sync
// account when one is saved, since a directory may hide memberOf from the
// user's own bind; otherwise it reads over userConn, bound as that user.
func (s *SSOService) directoryRole(config map[string]string, rules []ldapGroupRule, userConn *ldapConn, dn string) (ldapRole, error) {
	conn := userConn
	pw, err := s.openLDAPSyncPassword(config)
	switch {
	case err == nil:
		sc, err := dialLDAP(ldapAddr(config), ldapUseTLS(config))
		if err != nil {
			return ldapRole{}, err
		}
		defer sc.Close()
		if err := sc.bind(config[model.LDAPKeySyncBindDN], pw); err != nil {
			return ldapRole{}, fmt.Errorf("sync account: %w", err)
		}
		conn = sc
	case !errors.Is(err, errNoLDAPSyncAccount):
		return ldapRole{}, err
	}
	entry, err := conn.readEntry(dn, "memberOf")
	if err != nil {
		return ldapRole{}, err
	}
	return ldapRoleFor(rules, entry["memberof"]), nil
}

// applyLDAPRole sets the account's role to what the Directory says, and
// audits the change. It never demotes the last active superadmin and never
// promotes a suspended account; both leave the role as it is.
func (s *SSOService) applyLDAPRole(ctx context.Context, userID int64, username string, isSuperadmin bool, role ldapRole, source string) (bool, error) {
	if role.superadmin == isSuperadmin {
		return false, nil
	}
	action := model.AuditActionLDAPRolePromote
	var err error
	if role.superadmin {
		err = s.users.Promote(ctx, userID)
	} else {
		action = model.AuditActionLDAPRoleDemote
		err = s.users.Demote(ctx, userID)
	}
	switch {
	case errors.Is(err, store.ErrLastSuperadmin):
		slog.Warn("ldap role: not demoting the last active superadmin", "user", username, "source", source)
		return false, nil
	case errors.Is(err, store.ErrUserSuspended):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("ldap role %s: %w", username, err)
	}
	meta := map[string]any{"source": source, "reason": role.reason}
	if len(role.groups) > 0 {
		meta["groups"] = role.groups
	}
	if s.audit != nil {
		if err := s.audit.RecordOffline(ctx, "ldap", action, model.AuditTargetUser, userID, username, meta); err != nil {
			slog.Error("ldap role: audit write failed", "user", username, "action", action, "error", err)
		}
	}
	return true, nil
}
