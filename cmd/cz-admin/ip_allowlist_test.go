package main

// Integration tests for the ip-allowlist command. They require TEST_DATABASE_DSN and skip otherwise.

import (
	"bytes"
	"context"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// The command runs on a schema of its own: an enabled rule in the shared one
// would refuse other packages' test requests.
func TestIPAllowlistCLI(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	stores := store.New(db)
	var out bytes.Buffer
	cli := newIPAllowlistCLI(stores, &out)

	// A running server's gate, to check it follows the command.
	server := service.NewIPAllowlistGate(stores.IPAllowlist.EnabledCIDRs)
	me := netip.MustParseAddr("198.51.100.7")

	if err := cli.list(ctx); err != nil || !strings.Contains(out.String(), "No rules") {
		t.Fatalf("empty list: %v %q", err, out.String())
	}
	out.Reset()
	// No self-lockout check: the command adds a rule that leaves out any address.
	if err := cli.add(ctx, "203.0.113.0/24", "office vpn"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := cli.add(ctx, "2001:db8::1", ""); err != nil {
		t.Fatalf("add v6: %v", err)
	}
	if err := cli.add(ctx, "0.0.0.0/0", ""); err == nil {
		t.Error("add /0 succeeded")
	}
	if ok, err := server.Allows(ctx, me); ok || err != nil {
		t.Errorf("server after add: %v, %v; want refused", ok, err)
	}

	out.Reset()
	if err := cli.list(ctx); err != nil {
		t.Fatal(err)
	}
	listing := out.String()
	for _, want := range []string{"203.0.113.0/24", "office vpn", "2001:db8::1/128", "enabled"} {
		if !strings.Contains(listing, want) {
			t.Errorf("list lacks %q:\n%s", want, listing)
		}
	}

	var id int64
	if err := db.QueryRow(`SELECT id FROM ip_allowlists WHERE cidr = '203.0.113.0/24'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := cli.disable(ctx, "999999"); err == nil || !strings.Contains(err.Error(), "no rule with ID") {
		t.Errorf("disable missing: %v", err)
	}
	if err := cli.disable(ctx, "x"); err == nil {
		t.Error("disable x succeeded")
	}
	if err := cli.disable(ctx, strconv.FormatInt(id, 10)); err != nil {
		t.Fatalf("disable: %v", err)
	}
	out.Reset()
	if err := cli.disableAll(ctx); err != nil || !strings.Contains(out.String(), "Disabled 1 rule(s)") {
		t.Fatalf("disable --all: %v %q", err, out.String())
	}
	// A real server would wait out the cache time; this gate is read again on invalidation.
	server.Invalidate()
	if ok, err := server.Allows(ctx, me); !ok || err != nil {
		t.Errorf("server after disable --all: %v, %v; want allowed", ok, err)
	}

	rows, err := db.Query(`SELECT action, actor_id IS NULL, actor_name FROM audit_log WHERE target_type = $1 ORDER BY id`, model.AuditTargetIPAllowlistRule)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var actions []string
	for rows.Next() {
		var action, actor string
		var noID bool
		if err := rows.Scan(&action, &noID, &actor); err != nil {
			t.Fatal(err)
		}
		if !noID || actor != "cz-admin" {
			t.Errorf("%s: actor id null %v, name %q; want cz-admin with no id", action, noID, actor)
		}
		actions = append(actions, action)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{model.AuditActionAdminIPAllowlistAdd, model.AuditActionAdminIPAllowlistAdd,
		model.AuditActionAdminIPAllowlistDisable, model.AuditActionAdminIPAllowlistDisable}
	if strings.Join(actions, ",") != strings.Join(want, ",") {
		t.Errorf("audit = %v, want %v", actions, want)
	}
}
