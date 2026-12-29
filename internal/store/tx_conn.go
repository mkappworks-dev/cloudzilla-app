package store

import (
	"context"
	"database/sql"
	"sync/atomic"
)

type txKey struct{}

// Emptied when the transaction ends, so work that outlives it with the same context goes back to the pool.
type openTx struct{ tx atomic.Pointer[sql.Tx] }

func withTx(ctx context.Context, tx *sql.Tx) (context.Context, *openTx) {
	o := &openTx{}
	o.tx.Store(tx)
	return context.WithValue(ctx, txKey{}, o), o
}

// txConn runs a statement on the transaction that InTx put in ctx, or else on the pool. A second connection taken while
// a transaction is open stalls the server for good once every connection of the pool is held by such a transaction.
//
// BeginTx always takes a connection of its own, so nothing called inside InTx may use it.
type txConn struct{ *sql.DB }

func (c txConn) on(ctx context.Context) workflowDB {
	if o, _ := ctx.Value(txKey{}).(*openTx); o != nil {
		if tx := o.tx.Load(); tx != nil {
			return tx
		}
	}
	return c.DB
}

func (c txConn) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return c.on(ctx).ExecContext(ctx, query, args...)
}

func (c txConn) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return c.on(ctx).QueryContext(ctx, query, args...)
}

func (c txConn) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return c.on(ctx).QueryRowContext(ctx, query, args...)
}
