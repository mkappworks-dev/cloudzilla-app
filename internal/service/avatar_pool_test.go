package service_test

import (
	"bytes"
	"context"
	"database/sql"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type uploadKey struct{}

type lockTracer struct {
	mu      sync.Mutex
	uploads map[any]bool
}

func (l *lockTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if id := ctx.Value(uploadKey{}); id != nil && strings.Contains(q.SQL, "advisory_xact_lock") {
		l.mu.Lock()
		l.uploads[id] = true
		l.mu.Unlock()
	}
	return ctx
}

func (l *lockTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (l *lockTracer) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.uploads)
}

type hookBackend struct {
	storage.Backend
	afterPut func()
}

func (b *hookBackend) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	err := b.Backend.Put(ctx, key, r, size)
	if b.afterPut != nil {
		b.afterPut()
	}
	return err
}

func newHookedAvatarEnv(t *testing.T, db *sql.DB) (avatarEnv, *hookBackend) {
	t.Helper()
	local, err := storage.NewLocal(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	backend := &hookBackend{Backend: local}
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: t.TempDir()}}
	return avatarEnv{svcs: service.New(store.New(db), cfg).WithStorage(backend), backend: backend, users: store.NewUserStore(db)}, backend
}

func TestAvatarService_ChangesNeedOneConnection(t *testing.T) {
	db := testutil.OpenTestDB(t)
	env, _ := newHookedAvatarEnv(t, db)
	userID := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	org, err := env.svcs.Org.Create(testCtx, userID, "org-"+testutil.UniqueSuffix(t), "Org", "")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)

	for _, tc := range []struct {
		name   string
		set    func(ctx context.Context, r io.Reader) (string, error)
		remove func(ctx context.Context) error
	}{
		{"user",
			func(ctx context.Context, r io.Reader) (string, error) {
				return env.svcs.Avatar.SetUserAvatar(ctx, userID, r)
			},
			func(ctx context.Context) error { return env.svcs.Avatar.RemoveUserAvatar(ctx, userID) }},
		{"org",
			func(ctx context.Context, r io.Reader) (string, error) {
				return env.svcs.Avatar.SetOrgAvatar(ctx, org.ID, userID, r)
			},
			func(ctx context.Context) error { return env.svcs.Avatar.RemoveOrgAvatar(ctx, org.ID, userID) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(testCtx, poolDeadline)
			defer cancel()
			first, err := tc.set(ctx, bytes.NewReader(pngOf(t, color.White)))
			if err != nil {
				t.Fatalf("set: %v", err)
			}
			second, err := tc.set(ctx, bytes.NewReader(pngOf(t, color.Black)))
			if err != nil {
				t.Fatalf("replace: %v", err)
			}
			if env.exists(t, first) || !env.exists(t, second) {
				t.Error("replace did not leave only the new object")
			}
			if err := tc.remove(ctx); err != nil {
				t.Fatalf("remove: %v", err)
			}
			if env.exists(t, second) {
				t.Error("remove left the object")
			}
		})
	}
}

func TestAvatarService_ManyUploadsForOneOwnerOnASmallPool(t *testing.T) {
	const pool, uploads = 3, 9
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; skipping integration test")
	}
	pgCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	tracer := &lockTracer{uploads: map[any]bool{}}
	pgCfg.Tracer = tracer
	db := stdlib.OpenDB(*pgCfg)
	t.Cleanup(func() { db.Close() })
	env, backend := newHookedAvatarEnv(t, db)
	userID := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	db.SetMaxOpenConns(pool)

	ctx, cancel := context.WithTimeout(testCtx, poolDeadline)
	defer cancel()
	// The first upload keeps the owner's lock until every other one has asked for it.
	release := make(chan struct{})
	backend.afterPut = func() {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	type result struct {
		key string
		err error
	}
	results := make(chan result, uploads)
	for i := range uploads {
		data := pngOf(t, color.NRGBA{uint8(i * 20), 0, 0, 255})
		go func() {
			key, err := env.svcs.Avatar.SetUserAvatar(context.WithValue(ctx, uploadKey{}, i), userID, bytes.NewReader(data))
			results <- result{key, err}
		}()
	}
	for tracer.count() < uploads {
		if ctx.Err() != nil {
			t.Fatalf("%d of %d uploads got a connection while one held the lock", tracer.count(), uploads)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)

	keys := map[string]bool{}
	for range uploads {
		r := <-results
		if r.err != nil {
			t.Errorf("upload: %v", r.err)
			continue
		}
		keys[r.key] = true
	}
	if len(keys) != uploads {
		t.Fatalf("%d different keys, want %d", len(keys), uploads)
	}
	current := env.userKey(t, userID)
	for key := range keys {
		if env.exists(t, key) != (key == current) {
			t.Errorf("object %q exists = %v, current key is %q", key, key != current, current)
		}
	}
}

func TestAvatarService_FailedCommitKeepsTheOldObject(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	env, backend := newHookedAvatarEnv(t, db)
	userID := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	old, err := env.svcs.Avatar.SetUserAvatar(testCtx, userID, bytes.NewReader(pngOf(t, color.White)))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `CREATE FUNCTION fail_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'commit refused'; END $$`)
	testutil.Exec(t, db, `CREATE CONSTRAINT TRIGGER fail_commit AFTER UPDATE ON users DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION fail_commit()`)

	if err := env.svcs.Avatar.RemoveUserAvatar(testCtx, userID); err == nil {
		t.Error("remove succeeded without its commit")
	}
	if env.userKey(t, userID) != old || !env.exists(t, old) {
		t.Fatal("a failed remove lost the avatar")
	}
	put := false
	backend.afterPut = func() { put = true }
	if _, err := env.svcs.Avatar.SetUserAvatar(testCtx, userID, bytes.NewReader(pngOf(t, color.White))); err == nil || !put {
		t.Errorf("same image: err = %v, stored = %v, want a failed commit after the write", err, put)
	}
	if !env.exists(t, old) {
		t.Fatal("a failed re-upload of the same image deleted the object in use")
	}
	key := avatarKeyOf(t, userID, pngOf(t, color.Black))
	if _, err := env.svcs.Avatar.SetUserAvatar(testCtx, userID, bytes.NewReader(pngOf(t, color.Black))); err == nil {
		t.Error("replace succeeded without its commit")
	}
	if env.userKey(t, userID) != old || !env.exists(t, old) {
		t.Error("a failed replace lost the old avatar")
	}
	if env.exists(t, key) {
		t.Error("a failed replace left the new object")
	}
}

func TestAvatarService_CancelledUploadDeletesNewObject(t *testing.T) {
	db := testutil.OpenTestDB(t)
	env, backend := newHookedAvatarEnv(t, db)
	userID := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	ctx, cancel := context.WithCancel(testCtx)
	defer cancel()
	backend.afterPut = cancel
	data := pngOf(t, color.White)
	if _, err := env.svcs.Avatar.SetUserAvatar(ctx, userID, bytes.NewReader(data)); err == nil {
		t.Fatal("a cancelled upload succeeded")
	}
	if env.userKey(t, userID) != "" || env.exists(t, avatarKeyOf(t, userID, data)) {
		t.Error("a cancelled upload left its key or object")
	}
}
