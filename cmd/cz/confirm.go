package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func addPublishFlag(cmd *cobra.Command, publish *bool) {
	cmd.Flags().BoolVar(publish, "publish", false, "confirm that more people will see it")
}

func (a *app) confirmPublish(ctx context.Context, warning string) error {
	if _, err := fmt.Fprintln(a.stderr, warning); err != nil {
		return err
	}
	if !a.stdinTTY || !a.stdoutTTY {
		return errors.New("nothing was changed; add --publish to confirm")
	}
	if _, err := fmt.Fprint(a.stderr, "Continue? [y/N] "); err != nil {
		return err
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(a.stdin).ReadString('\n')
		answer <- strings.ToLower(strings.TrimSpace(line))
	}()
	select {
	// Ctrl-C only cancels ctx, and the read would go on waiting.
	case <-ctx.Done():
		return ctx.Err()
	case line := <-answer:
		if line != "y" && line != "yes" {
			return errors.New("nothing was changed")
		}
		return nil
	}
}
