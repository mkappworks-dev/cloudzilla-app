package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
)

func migrateStorageCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate-storage",
		Short: "Copy the local storage root to the S3 bucket",
		Long: "Copies every object under storage.local.root to the bucket in storage.s3.*, whatever\n" +
			"storage.backend says, and verifies each one by reading it back. Rerun it to resume. Local\n" +
			"files are never deleted.\n\n" +
			"A first pass may run while the server does. Then stop the server, run it once more, set\n" +
			"storage.backend to s3 and start the server: nothing here detects a running one.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()

			dst, err := storage.NewS3(ctx, cfg.Storage.S3)
			if err != nil {
				return err
			}
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			stats, err := storage.CopyDir(ctx, cfg.Storage.Local.Root, dst, func(key string, problem error) {
				_, _ = fmt.Fprintf(errOut, "%s: %v\n", key, problem)
			})
			if stats == nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "%s: %d copied (%s), %d already there (%s), %d skipped, %d failed\n",
				cfg.Storage.Local.Root,
				stats.Copied, formatBytes(stats.CopiedBytes), stats.Present, formatBytes(stats.PresentBytes),
				stats.Skipped, stats.Failed)
			if err != nil {
				return err
			}
			if stats.Failed > 0 {
				return fmt.Errorf("%d objects failed; fix the cause and rerun", stats.Failed)
			}
			return nil
		},
	}
}
