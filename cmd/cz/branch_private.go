package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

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
			branch, err := c.GetBranch(ctx, target, args[0])
			if err != nil {
				return err
			}
			if branch.InviteListID == 0 {
				return fmt.Errorf("%s isn't private", branch.Name)
			}
			var last json.RawMessage
			for _, arg := range args[1:] {
				username := strings.TrimPrefix(arg, "@")
				list, err := change(c, ctx, target, branch.InviteListID, username)
				if err != nil {
					return fmt.Errorf("%s: %w", username, err)
				}
				if last = list.Raw; a.jsonOut() {
					continue
				}
				names := make([]string, len(list.Branches))
				for i, b := range list.Branches {
					names[i] = b.Name
				}
				slices.Sort(names)
				if _, err := fmt.Fprintf(a.stdout, done, username, strings.Join(names, ", ")); err != nil {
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
