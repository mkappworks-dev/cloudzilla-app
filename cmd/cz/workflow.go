package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func workflowCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "workflow", Short: "Work with CI Workflows"}
	cmd.AddCommand(workflowRunCmd(a))
	return cmd
}

func workflowRunCmd(a *app) *cobra.Command {
	var flag, ref string
	var fields []string
	cmd := &cobra.Command{
		Use:   "run <file>",
		Short: "Start a Workflow by hand (needs a token with repo:write)",
		Long: "Start a Workflow that has the workflow_dispatch trigger, by its file name, e.g. deploy.yml. The server reads each\n" +
			"input as the type the Workflow declares, so the value is sent as you type it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputs, err := parseInputs(fields)
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			if ref == "" {
				info, err := c.GetRepo(cmd.Context(), target)
				if err != nil {
					return err
				}
				if ref = info.DefaultBranch; ref == "" {
					return errors.New("the repository has no default branch yet; pass --ref")
				}
			}
			run, err := c.DispatchWorkflow(cmd.Context(), target, args[0], ref, inputs)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(run.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Started #%d %s on %s\n%s\nFollow it with `%s`\n", run.Number, runTitle(run), run.Ref, runWebURL(creds.Host, target, run.Number), watchCommand(flag, run.Number))
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	cmd.Flags().StringVarP(&ref, "ref", "r", "", "branch or tag to run on, by its short name (default: the repository's default branch)")
	cmd.Flags().StringArrayVarP(&fields, "field", "f", nil, "input `name=value` (repeatable)")
	return cmd
}

func parseInputs(fields []string) (map[string]string, error) {
	inputs := make(map[string]string, len(fields))
	for _, f := range fields {
		name, value, ok := strings.Cut(f, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("input %q must be name=value", f)
		}
		if _, twice := inputs[name]; twice {
			return nil, fmt.Errorf("input %q is given twice", name)
		}
		inputs[name] = value
	}
	return inputs, nil
}
