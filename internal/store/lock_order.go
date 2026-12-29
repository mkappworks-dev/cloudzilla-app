package store

import (
	"context"
	"database/sql"
	"fmt"
)

// DECISION(pull-lock-order): a statement or transaction that writes several pull requests first locks them by id, as
// every other one does; two that lock them in different orders can deadlock. Change it only for all of them together.
func pullsByID(where string) string {
	return `SELECT id FROM pull_requests WHERE ` + where + ` ORDER BY id FOR NO KEY UPDATE`
}

func lockRows(ctx context.Context, tx *sql.Tx, strength, table, where string, args ...any) error {
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM `+table+` WHERE `+where+` ORDER BY id FOR `+strength, args...); err != nil {
		return fmt.Errorf("lock %s: %w", table, err)
	}
	return nil
}
