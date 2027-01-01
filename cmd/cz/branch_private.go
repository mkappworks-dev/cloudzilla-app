package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

func branchCreateCmd(a *app) *cobra.Command {
	var flag string
	var b cli.CreateBranch
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a branch on the server (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			b.Name = args[0]
			created, err := c.CreateBranch(cmd.Context(), target, b)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(created.Raw)
			}
			if !created.Private {
				_, err = fmt.Fprintf(a.stdout, "Created %s\n", created.Name)
				return err
			}
			_, err = fmt.Fprintf(a.stdout, "Created %s, private\nInvite people with `cz branch invite %s <username>`\n", created.Name, created.Name)
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	f := cmd.Flags()
	f.StringVar(&b.From, "from", "", "branch, tag or commit to start from (default: the repository's default branch)")
	f.BoolVar(&b.Private, "private", false, "only you, people you invite and repository admins see it")
	return cmd
}

func branchInviteCmd(a *app) *cobra.Command {
	return changeInvites(a, "invite <branch> <username>...", "Let people see a private branch and everything built on it", "Invited %s to %s\n", (*cli.Client).Invite)
}

func branchUninviteCmd(a *app) *cobra.Command {
	return changeInvites(a, "uninvite <branch> <username>...", "Take people off a private branch and everything built on it", "Removed %s from %s\n", (*cli.Client).Uninvite)
}

func changeInvites(a *app, use, short, done string, change func(*cli.Client, context.Context, cli.Repo, int64, string) (cli.InviteList, error)) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   use,
		Short: short + " (needs a token with repo:write)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			id, err := listOf(ctx, c, target, args[0])
			if err != nil {
				return err
			}
			var last json.RawMessage
			for _, arg := range args[1:] {
				username := strings.TrimPrefix(arg, "@")
				list, err := change(c, ctx, target, id, username)
				if err != nil {
					return fmt.Errorf("%s: %w", username, err)
				}
				if last = list.Raw; a.jsonOut() {
					continue
				}
				if _, err := fmt.Fprintf(a.stdout, done, username, strings.Join(list.BranchNames(), ", ")); err != nil {
					return err
				}
			}
			if a.jsonOut() {
				return a.printJSON(last)
			}
			return nil
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func listOf(ctx context.Context, c *cli.Client, target cli.Repo, branch string) (int64, error) {
	b, err := c.GetBranch(ctx, target, branch)
	if err != nil {
		return 0, err
	}
	if b.InviteListID == 0 {
		return 0, fmt.Errorf("%s isn't private", b.Name)
	}
	return b.InviteListID, nil
}

func branchInvitesCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "invites <branch>",
		Short: "List who is invited to a private branch",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			id, err := listOf(ctx, c, target, args[0])
			if err != nil {
				return err
			}
			list, err := c.GetInviteList(ctx, target, id)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(list.Raw)
			}
			_, _ = fmt.Fprintf(a.stdout, "Branches on this Invite list: %s\n\n", strings.Join(list.BranchNames(), ", "))
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "USERNAME\tNOTE")
			for _, m := range list.Members {
				var notes []string
				if m.Creator {
					notes = append(notes, "creator")
				}
				if m.InvitedBy != "" {
					notes = append(notes, "invited by "+m.InvitedBy)
				}
				if !m.HasAccess {
					notes = append(notes, "can't read the repository now")
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\n", m.Username, strings.Join(notes, ", "))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			_, err = fmt.Fprintln(a.stdout, "\nRepository administrators can always see private branches.")
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func branchMakePrivateCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "make-private <branch>",
		Short: "Hide a branch and the branches built on it (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			list, hidden, err := c.MakePrivate(cmd.Context(), target, args[0])
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(list.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Made %s private\nSee who is invited with `cz branch invites %s`\n", strings.Join(hidden, ", "), args[0])
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func branchMakeVisibleCmd(a *app) *cobra.Command {
	var flag string
	var publish bool
	cmd := &cobra.Command{
		Use:   "make-visible <branch>",
		Short: "Show a private branch and every branch on its Invite list to everyone who can read the repository (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			id, err := listOf(ctx, c, target, args[0])
			if err != nil {
				return err
			}
			if !publish {
				list, err := c.GetInviteList(ctx, target, id)
				if err != nil {
					return err
				}
				if err := a.confirmPublish(ctx, visibleWarning(target, list)); err != nil {
					return err
				}
			}
			visible, err := c.MakeVisible(ctx, target, id)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(visible.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Made %s visible\n", strings.Join(visible.Branches, ", "))
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	addPublishFlag(cmd, &publish)
	return cmd
}

func visibleWarning(target cli.Repo, list cli.InviteList) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "Everyone who can read %s will see, with their Runs:\n  branches: %s\n", target, strings.Join(list.BranchNames(), ", "))
	if len(list.OpenPulls) > 0 {
		_, _ = fmt.Fprintf(&b, "  open pull requests: %s\n", numberList(list.OpenPulls))
	}
	b.WriteString("Merged and closed pull requests stay private until you reveal each one.\nThis can't be undone for people who have seen or fetched them.")
	return b.String()
}
