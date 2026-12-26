package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func removePasskeysCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove-passkeys <username>",
		Short: "Remove all of a user's passkeys",
		Long: "Removes every passkey of a user, for a lost or stolen device, as the admin remove-passkeys action does. " +
			"The user is mailed a security notice when SMTP is configured. Two-factor authentication and sessions stay as they are.",
		Args:         cobra.ExactArgs(1),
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

			return removePasskeys(cmd.Context(), store.New(database), cfg, args[0], cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
}

func removePasskeys(ctx context.Context, stores *store.Stores, cfg *config.Config, username string, stdout, stderr io.Writer) error {
	audit := service.NewAuditService(stores.AuditLog)
	admin := service.NewAdminUserService(stores.User, stores.Passkey, nil, audit).WithSecurityNotices(service.NewEmailService(cfg.SMTP))
	u, n, err := admin.RemovePasskeysOffline(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("no user named %q", username)
	}
	if err != nil {
		return err
	}
	if n == 0 {
		_, err := fmt.Fprintf(stdout, "@%s has no passkeys; nothing to remove.\n", u.Username)
		return err
	}
	auditErr := audit.RecordOffline(ctx, "cz-admin", model.AuditActionAdminUserPasskeysRemove,
		model.AuditTargetUser, u.ID, u.Username, map[string]any{"passkeys": n})
	// The passkeys are already gone, so the owner hears about it even when the audit write failed.
	if err := admin.SendPasskeysRemovedNotice(ctx, u.ID); err != nil {
		_, _ = fmt.Fprintf(stderr, "warning: couldn't mail @%s the security notice: %v\n", u.Username, err)
	}
	if auditErr != nil {
		return fmt.Errorf("the passkeys of @%s are removed, but the audit entry failed: %w", u.Username, auditErr)
	}
	keys := "passkeys"
	if n == 1 {
		keys = "passkey"
	}
	_, err = fmt.Fprintf(stdout, "Removed %d %s of @%s.\n", n, keys, u.Username)
	return err
}
