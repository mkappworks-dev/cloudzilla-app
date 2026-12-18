package main

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func advisoriesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "advisories", Short: "Load and inspect the offline OSV advisory feed"}
	cmd.AddCommand(advisoriesSyncCmd(), advisoriesStatusCmd())
	return cmd
}

func openAdvisoryService() (*service.AdvisoryService, func(), error) {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return nil, nil, err
	}
	database, err := db.Connect(cfg.Database)
	if err != nil {
		return nil, nil, err
	}
	return service.NewAdvisoryService(store.NewAdvisoryStore(database)), func() { _ = database.Close() }, nil
}

func advisoriesSyncCmd() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Replace the advisories of every ecosystem found in an OSV dump",
		Long: "Reads OSV JSON documents from a directory, a zip (such as <Ecosystem>/all.zip from\n" +
			"osv-vulnerabilities.storage.googleapis.com) or an https URL of a zip, which this command fetches.\n" +
			"Each ecosystem found replaces that ecosystem's advisories in one transaction; the others are untouched.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, closeDB, err := openAdvisoryService()
			if err != nil {
				return err
			}
			defer closeDB()
			report, err := svc.Sync(cmd.Context(), from)
			if err != nil && len(report.Ecosystems) == 0 {
				return err
			}
			printSyncReport(cmd.OutOrStdout(), report)
			return err
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "directory, zip file or https URL of a zip of OSV documents")
	_ = cmd.MarkFlagRequired("from")
	return cmd
}

func printSyncReport(w io.Writer, r service.AdvisorySyncReport) {
	for _, e := range r.Ecosystems {
		_, _ = fmt.Fprintf(w, "%s (%s): %d loaded, skipped %d withdrawn, %d GIT-only\n",
			e.PackageMgr, service.OSVEcosystem(e.PackageMgr), e.Loaded, e.Withdrawn, e.GitOnly)
	}
	if len(r.Ecosystems) == 0 {
		_, _ = fmt.Fprintln(w, "no supported ecosystem found; nothing replaced")
	}
	_, _ = fmt.Fprintf(w, "skipped: %d affected entries in unsupported ecosystems, %d malformed documents\n",
		r.Unsupported, r.Malformed)
}

func advisoriesStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "status",
		Short:        "List each ecosystem's advisory count, sync time and source",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, closeDB, err := openAdvisoryService()
			if err != nil {
				return err
			}
			defer closeDB()
			feeds, err := svc.FeedStatus(cmd.Context())
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if len(feeds) == 0 {
				_, _ = fmt.Fprintln(w, "no advisory feed loaded; run cz-admin advisories sync --from <path>")
				return nil
			}
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "MANAGER\tADVISORIES\tSYNCED\tSOURCE")
			for _, f := range feeds {
				_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", f.PackageMgr, f.AdvisoryCount, f.SyncedAt.UTC().Format(time.RFC3339), f.Source)
			}
			return tw.Flush()
		},
	}
}
