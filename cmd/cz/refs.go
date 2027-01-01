package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func branchCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "branch", Short: "Work with branches"}
	cmd.AddCommand(branchListCmd(a), branchCreateCmd(a), branchInvitesCmd(a), branchInviteCmd(a), branchUninviteCmd(a),
		branchMakePrivateCmd(a), branchMakeVisibleCmd(a))
	return cmd
}

func tagCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "tag", Short: "Work with tags"}
	cmd.AddCommand(tagListCmd(a))
	return cmd
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func branchListCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List branches",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, c, err := a.login()
			if err != nil {
				return err
			}
			target, err := a.targetRepo(creds.Host, flag, nil)
			if err != nil {
				return err
			}
			branches, err := c.ListBranches(cmd.Context(), target)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				raws := make([]json.RawMessage, len(branches))
				for i, b := range branches {
					raws[i] = b.Raw
				}
				return a.printJSON(raws)
			}
			if len(branches) == 0 {
				_, err := fmt.Fprintln(a.stdout, "No branches")
				return err
			}
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NAME\tCOMMIT\tFLAGS")
			for _, b := range branches {
				var flags []string
				if b.Default {
					flags = append(flags, "default")
				}
				if b.Protected {
					flags = append(flags, "protected")
				}
				if b.Private {
					flags = append(flags, "private")
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", b.Name, shortSHA(b.SHA), strings.Join(flags, ", "))
			}
			return tw.Flush()
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func tagListCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List tags",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, c, err := a.login()
			if err != nil {
				return err
			}
			target, err := a.targetRepo(creds.Host, flag, nil)
			if err != nil {
				return err
			}
			tags, err := c.ListTags(cmd.Context(), target)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				raws := make([]json.RawMessage, len(tags))
				for i, t := range tags {
					raws[i] = t.Raw
				}
				return a.printJSON(raws)
			}
			if len(tags) == 0 {
				_, err := fmt.Fprintln(a.stdout, "No tags")
				return err
			}
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NAME\tCOMMIT")
			for _, t := range tags {
				_, _ = fmt.Fprintf(tw, "%s\t%s\n", t.Name, shortSHA(t.SHA))
			}
			return tw.Flush()
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}
