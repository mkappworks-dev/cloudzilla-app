package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ssh"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

// Must stay a var: release builds set it with -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	view.SetVersion(version)

	cfg, err := config.Load("")
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	if err := cfg.Auth.CheckJWTSecret(); err != nil {
		slog.Error("refusing to start", "error", err)
		os.Exit(1)
	}
	if cfg.Auth.AllowInsecureJWTSecret {
		slog.Warn("SECURITY: auth.allow_insecure_jwt_secret is set, so a known or short JWT secret is accepted; never set it in production")
	}

	database, err := db.Connect(cfg.Database)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	if cfg.Database.AutoMigrate {
		if err := db.Migrate(database); err != nil {
			slog.Error("failed to migrate the database", "error", err)
			os.Exit(1)
		}
	}

	backend, err := storage.New(context.Background(), cfg.Storage)
	if err != nil {
		slog.Error("failed to configure storage", "error", err)
		os.Exit(1)
	}

	metrics.SetBuildInfo(version)
	if err := metrics.RegisterDB(database); err != nil {
		slog.Error("failed to register db metrics", "error", err)
		os.Exit(1)
	}

	stores := store.New(database)
	services := service.New(stores, cfg).WithStorage(backend)
	if err := services.Repo.RepairOwnerMoves(context.Background()); err != nil {
		slog.Error("failed to repair interrupted renames", "error", err)
		os.Exit(1)
	}
	service.WarnShadowedOwnerNames(context.Background(), stores.User)
	if reason := services.Passkey.OffReason(); reason != "" {
		slog.Warn("passkeys are off because of server.base_url: "+reason, "base_url", cfg.Server.BaseURL)
	}
	if problem := cfg.SMTP.Problem(); problem != "" {
		slog.Warn("email will not be sent: "+problem, "smtp_host", cfg.SMTP.Host)
	}
	if services.Secrets == nil {
		slog.Warn("security.secret_key is not set: server-made commits are not signed and mirror credentials can't be stored")
	}
	// A restart loses in-flight registry uploads: their spool files are emptied and their session rows dropped.
	if err := services.Registry.ResetSpool(context.Background(), filepath.Join(os.TempDir(), "cloudzilla-registry-spool")); err != nil {
		slog.Error("failed to reset the registry upload spool", "error", err)
		os.Exit(1)
	}
	if err := services.Import.RemoveStaleTemp(); err != nil {
		slog.Warn("remove clones of interrupted imports failed", "error", err)
	}
	if err := metrics.RegisterImportJobs(services.Import.JobCounts); err != nil {
		slog.Error("failed to register import metrics", "error", err)
		os.Exit(1)
	}

	workerCtx, workerCancel := context.WithCancel(context.Background())

	// Re-run safety relies on BackfillRecentCommits' HasRowsForRepoSince guard against the additive AddCount.
	concurrency.Go("commit_stats.backfill", func() {
		ctx, cancel := context.WithTimeout(workerCtx, 30*time.Minute)
		defer cancel()
		repos, err := stores.Repo.ListAll(ctx)
		if err != nil {
			slog.Warn("commit-stats backfill: list repos failed", "error", err)
			return
		}
		slog.Info("commit-stats backfill starting", "repos", len(repos))
		if err := services.CommitStats.BackfillRecentCommits(ctx, repos, services.Code, 365); err != nil {
			slog.Warn("commit-stats backfill failed", "error", err)
			return
		}
	})

	r, err := router.New(services, cfg, frontendFS)
	if err != nil {
		slog.Error("failed to build router", "error", err)
		os.Exit(1)
	}

	concurrency.Go("email.digest", func() { services.Digest.Run(workerCtx) })

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	sshSrv := ssh.New(cfg.Git, services)
	go func() {
		sshAddr := fmt.Sprintf(":%d", cfg.Git.SSHPort)
		slog.Info("ssh server starting", "addr", sshAddr)
		if err := sshSrv.ListenAndServe(); err != nil {
			slog.Error("ssh server error", "error", err)
		}
	}()

	concurrency.Go("webhook.retry", func() {
		concurrency.Every(workerCtx, time.Minute, time.Minute, func(ctx context.Context) {
			if err := services.Webhook.RetryPending(ctx); err != nil {
				slog.Warn("webhook retry pending failed", "error", err)
			}
		})
	})

	if cfg.Mirror.Enabled {
		concurrency.Go("mirror.run", func() { services.Mirror.Run(workerCtx) })
		concurrency.Go("push_mirror.run", func() { services.PushMirror.Run(workerCtx) })
	}

	// Outside the ci.enabled check: turning CI off must not stop old logs and artifacts from expiring.
	concurrency.Go("workflow_log.retention", func() { services.WorkflowLog.Run(workerCtx) })

	if cfg.CI.Enabled {
		concurrency.Go("workflow_run.sweep", func() { services.WorkflowRun.Run(workerCtx) })
		concurrency.Go("workflow_run.schedules", func() { services.WorkflowRun.RunSchedules(workerCtx) })
		concurrency.Go("ci_runner.lost_sweep", func() { services.CIRunner.Run(workerCtx) })
	}

	concurrency.Go("import.run", func() { services.Import.Run(workerCtx) })

	concurrency.Go("secretscan.backfill", func() { services.SecretScan.RunBackfill(workerCtx) })

	concurrency.Go("quota.backfill", func() { services.Quota.Backfill(workerCtx) })
	concurrency.Go("pull.backfill-merged-ranges", func() { services.Pull.BackfillMergedRanges(workerCtx, services.PullEvent) })
	concurrency.Go("attachment.sweep", func() { services.Attachment.Run(workerCtx) })
	// Outside the registry.enabled check: turning the registry off must not stop deleted images from being reclaimed.
	concurrency.Go("registry.sweep", func() { services.RegistryGC.Run(workerCtx) })
	// Outside the lfs.enabled check, as for the registry sweep.
	concurrency.Go("lfs.sweep", func() { services.LFSGC.Run(workerCtx) })
	concurrency.Go("registry.pull_counts", func() { services.Registry.RunPullCounts(workerCtx) })
	concurrency.Go("account_export.run", func() { services.Export.Run(workerCtx) })
	concurrency.Go("ldap.sync", func() { services.SSO.RunLDAPSync(workerCtx) })
	concurrency.Go("symbols.run", func() { services.Symbol.Run(workerCtx) })
	concurrency.Go("merge_queue.run", func() { services.MergeQueue.Run(workerCtx) })
	concurrency.Go("deletion.sweep", func() { services.Deletion.Run(workerCtx) })
	concurrency.Go("retention.sweep", func() { services.Retention.Run(workerCtx) })

	// Soon after start as well as daily: an install redeployed every day would never reach a 24-hour tick.
	concurrency.Go("repo.purge", func() {
		concurrency.Every(workerCtx, 5*time.Minute, 24*time.Hour, func(ctx context.Context) {
			if err := services.Repo.PurgeExpired(ctx); err != nil {
				slog.Error("repo purge failed", "error", err)
			} else {
				slog.Info("repo purge completed")
			}
		})
	})

	addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	go func() {
		slog.Info("server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	var metricsSrv *http.Server
	if cfg.Metrics.ListenAddr != "" {
		metricsSrv = &http.Server{
			Addr:              cfg.Metrics.ListenAddr,
			Handler:           metrics.Mux(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			slog.Info("metrics server starting", "addr", cfg.Metrics.ListenAddr)
			if err := metricsSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("metrics server error", "error", err)
				os.Exit(1)
			}
		}()
	}

	<-quit
	workerCancel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("http graceful shutdown failed", "error", err)
	}

	if metricsSrv != nil {
		if err := metricsSrv.Shutdown(ctx); err != nil {
			slog.Error("metrics graceful shutdown failed", "error", err)
		}
	}

	// Every pull has been counted once the HTTP server has drained.
	if err := services.Registry.FlushPulls(ctx); err != nil {
		slog.Error("registry pull counts final flush failed", "error", err)
	}

	sshCtx, sshCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer sshCancel()
	if err := sshSrv.Shutdown(sshCtx); err != nil {
		slog.Error("ssh graceful shutdown failed", "error", err)
	}

	mirrorCtx, mirrorCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer mirrorCancel()
	services.Mirror.Shutdown(mirrorCtx)
	services.PushMirror.Shutdown(mirrorCtx)
	services.Import.Shutdown(mirrorCtx)

	// Workers still running when the database closes would fail mid-write.
	workersCtx, workersCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer workersCancel()
	if err := concurrency.Wait(workersCtx); err != nil {
		slog.Warn("background workers did not stop in time", "error", err)
	}

	slog.Info("server stopped")
}
