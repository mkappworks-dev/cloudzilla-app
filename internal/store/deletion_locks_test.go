package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestDeletionLocks_UsersThenRepositoryThenItem(t *testing.T) {
	db := testutil.OpenTestDB(t)
	owner := testutil.SeedUser(t, db, "locks_owner")
	author := testutil.SeedUser(t, db, "locks_author")
	repoID := testutil.SeedRepo(t, db, owner, "locks_owner", "locks")

	writers := map[string]func(ctx context.Context, number int) error{
		"notification": func(ctx context.Context, number int) error {
			return store.NewNotificationStore(db).Create(ctx, &model.Notification{
				UserID: owner, ActorID: author, ActorName: "a", Type: model.NotifIssueComment, RepoID: repoID, RepoName: "r",
				OwnerName: "o", SubjectID: int64(number), SubjectURL: "/x", SubjectTitle: "x", SubjectKind: model.ThreadKindIssue,
			})
		},
		"purge": func(ctx context.Context, number int) error {
			_, _, err := store.NewDeletionStore(db).Purge(ctx, repoID, model.ThreadKindIssue, number, owner)
			return err
		},
	}
	subscriptions, deletions := store.NewThreadSubscriptionStore(db), store.NewDeletionStore(db)
	writers["subscription"] = func(ctx context.Context, number int) error {
		return subscriptions.Upsert(ctx, owner, repoID, model.ThreadKindIssue, int64(number), "subscribed", "manual")
	}
	writers["first subscription"] = func(ctx context.Context, number int) error {
		return subscriptions.InsertIfAbsent(ctx, owner, repoID, model.ThreadKindIssue, int64(number), "subscribed", "manual")
	}
	writers["request"] = func(ctx context.Context, number int) error {
		_, err := deletions.AddRequest(ctx, &model.DeletionRequest{RepoID: repoID, Kind: model.ThreadKindIssue, Number: number, RequestedBy: owner})
		return err
	}
	const user, repository = `SELECT pg_backend_pid() FROM users WHERE id = $1 FOR UPDATE`, `SELECT pg_backend_pid() FROM repositories WHERE id = $1 FOR UPDATE`
	type held struct {
		what, query string
		id          int64
		next        string
	}
	const repositoryFree, itemFree = `SELECT 1 FROM repositories WHERE id = $1 AND $2::int > 0 FOR UPDATE NOWAIT`, `SELECT 1 FROM issues WHERE repo_id = $1 AND number = $2 FOR UPDATE NOWAIT`
	number := 0
	for name, write := range writers {
		holds := []held{{"the user", user, owner, repositoryFree}, {"the repository", repository, repoID, itemFree}}
		if name == "notification" {
			holds = append(holds, held{"the actor", user, author, repositoryFree})
		}
		for _, h := range holds {
			number++
			t.Run(name+" waits for "+h.what, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				testutil.Exec(t, db, `INSERT INTO issues (repo_id, number, title, body, author_id) VALUES ($1, $2, 'x', '', $3)`, repoID, number, author)

				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback() }()
				var pid int
				if err := tx.QueryRowContext(ctx, h.query, h.id).Scan(&pid); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- write(ctx, number) }()
				for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
					if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := tx.ExecContext(ctx, h.next, repoID, number); err != nil {
					t.Errorf("the writer already holds what comes next: %v", err)
				}
				_ = tx.Rollback()
				if err := <-done; err != nil {
					t.Error(err)
				}
			})
		}
	}
}
