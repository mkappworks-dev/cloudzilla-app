package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const cliActor = "cz-admin"

type ipAllowlistCLI struct {
	rules  *service.IPAllowlistService
	audit  *service.AuditService
	stdout io.Writer
}

func newIPAllowlistCLI(stores *store.Stores, stdout io.Writer) *ipAllowlistCLI {
	gate := service.NewIPAllowlistGate(stores.IPAllowlist.EnabledCIDRs)
	return &ipAllowlistCLI{
		rules:  service.NewIPAllowlistService(stores.IPAllowlist, gate),
		audit:  service.NewAuditService(stores.AuditLog),
		stdout: stdout,
	}
}

func ipAllowlistCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ip-allowlist",
		Short: "List and change the IP allowlist",
		Long: "Lists and changes the addresses allowed to reach the server over HTTP and SSH, as /admin/access-policies " +
			"does. It is the way back in for an operator the allowlist shuts out: unlike the page, it doesn't refuse a " +
			"change that would block some address. A running server follows a change within " +
			service.IPAllowlistCacheTTL.String() + ".",
	}
	run := func(fn func(cli *ipAllowlistCLI, args []string) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return err
			}
			database, err := db.Connect(cfg.Database)
			if err != nil {
				return err
			}
			defer func() { _ = database.Close() }()
			return fn(newIPAllowlistCLI(store.New(database), cmd.OutOrStdout()), args)
		}
	}
	var all bool
	disable := &cobra.Command{
		Use:          "disable <id> | --all",
		Short:        "Disable one rule, or every rule to turn the allowlist off",
		SilenceUsage: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if all && len(args) > 0 || !all && len(args) != 1 {
				return errors.New("give a rule ID or --all")
			}
			return nil
		},
		RunE: run(func(cli *ipAllowlistCLI, args []string) error {
			if all {
				return cli.disableAll(context.Background())
			}
			return cli.disable(context.Background(), args[0])
		}),
	}
	disable.Flags().BoolVar(&all, "all", false, "disable every rule, which lets every address in")
	cmd.AddCommand(
		&cobra.Command{
			Use:          "list",
			Short:        "List the rules",
			Args:         cobra.NoArgs,
			SilenceUsage: true,
			RunE: run(func(cli *ipAllowlistCLI, _ []string) error {
				return cli.list(context.Background())
			}),
		},
		&cobra.Command{
			Use:          "add <cidr> [label]",
			Short:        "Add an enabled rule: a CIDR range, or one address",
			Args:         cobra.RangeArgs(1, 2),
			SilenceUsage: true,
			RunE: run(func(cli *ipAllowlistCLI, args []string) error {
				label := ""
				if len(args) == 2 {
					label = args[1]
				}
				return cli.add(context.Background(), args[0], label)
			}),
		},
		disable,
	)
	return cmd
}

func (c *ipAllowlistCLI) list(ctx context.Context) error {
	rules, err := c.rules.List(ctx)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		_, err := fmt.Fprintln(c.stdout, "No rules. Every address may reach the server.")
		return err
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATE\tCIDR\tLABEL")
	enabled := 0
	for _, r := range rules {
		state := "disabled"
		if r.Enabled {
			state = "enabled"
			enabled++
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", r.ID, state, r.CIDR, r.Label)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if enabled == 0 {
		_, err = fmt.Fprintln(c.stdout, "No rule is enabled, so every address may reach the server.")
	}
	return err
}

func (c *ipAllowlistCLI) add(ctx context.Context, cidr, label string) error {
	r, err := c.rules.Add(ctx, cidr, label, netip.Addr{})
	if err != nil {
		return fmt.Errorf("%q: %w", cidr, err)
	}
	if err := c.record(ctx, model.AuditActionAdminIPAllowlistAdd, r); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.stdout, "Added rule %d: %s.\n", r.ID, r.CIDR)
	return err
}

func (c *ipAllowlistCLI) disable(ctx context.Context, arg string) error {
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return fmt.Errorf("%q is not a rule ID", arg)
	}
	r, err := c.rules.SetEnabled(ctx, id, false, netip.Addr{})
	if errors.Is(err, service.ErrAllowlistRuleNotFound) {
		return fmt.Errorf("no rule with ID %d", id)
	}
	if err != nil {
		return err
	}
	if err := c.record(ctx, model.AuditActionAdminIPAllowlistDisable, r); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.stdout, "Disabled rule %d: %s.\n", r.ID, r.CIDR)
	return err
}

func (c *ipAllowlistCLI) disableAll(ctx context.Context) error {
	rules, err := c.rules.DisableAll(ctx)
	if err != nil {
		return err
	}
	for i := range rules {
		if err := c.record(ctx, model.AuditActionAdminIPAllowlistDisable, &rules[i]); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(c.stdout, "Disabled %d rule(s). Every address may reach the server.\n", len(rules))
	return err
}

func (c *ipAllowlistCLI) record(ctx context.Context, action string, r *model.IPAllowlistRule) error {
	if err := c.audit.RecordOffline(ctx, cliActor, action, model.AuditTargetIPAllowlistRule, r.ID, r.CIDR,
		map[string]any{"label": r.Label}); err != nil {
		return fmt.Errorf("rule %d (%s) changed, but the audit entry failed: %w", r.ID, r.CIDR, err)
	}
	return nil
}
