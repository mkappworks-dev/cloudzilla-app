package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func lfsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "lfs", Short: "Git LFS maintenance commands"}
	cmd.AddCommand(lfsPruneCmd())
	return cmd
}

func lfsPruneCmd() *cobra.Command {
	var repoArg string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Unlink LFS objects that no ref's history points to",
		Long: "Unlinks, from each repository, the LFS objects it linked longer ago than lfs.gc_grace and that no\n" +
			"pointer in the history of any ref names. The hourly sweep then deletes objects nothing links.\n" +
			"Walks every ref's full history, so run it off-peak.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return err
			}
			database, err := db.Connect(cfg.Database)
			if err != nil {
				return err
			}
			defer func() { _ = database.Close() }()
			stores := store.New(database)
			gc := service.NewLFSGCService(stores.LFS, cfg.LFS).WithRepos(stores.Repo, cfg.Git.ReposRoot)
			results, err := gc.Prune(cmd.Context(), repoArg, dryRun)
			if err != nil {
				return err
			}
			verb, failures, total := "unlinked", 0, 0
			if dryRun {
				verb = "would unlink"
			}
			for _, r := range results {
				if r.Err != nil {
					fmt.Printf("%s: skipped: %v\n", r.Repo, r.Err)
					failures++
					continue
				}
				fmt.Printf("%s: %s %d of %d old links\n", r.Repo, verb, len(r.OIDs), r.Linked)
				total += len(r.OIDs)
			}
			fmt.Printf("total: %s %d links (%d repositories failed)\n", verb, total, failures)
			if failures > 0 {
				return fmt.Errorf("%d repositories failed", failures)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&repoArg, "repo", "", "prune a single repository (owner/name); default: all")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be unlinked without changing anything")
	return cmd
}
