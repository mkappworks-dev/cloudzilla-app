package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrUnknownDiscussionCategory replaces the category foreign-key violation so
// the raw driver text, with its constraint name, never reaches a page.
var ErrUnknownDiscussionCategory = errors.New("unknown discussion category")

// DiscussionStore provides database operations for repository discussions and replies.
type DiscussionStore struct{ db *sql.DB }

// NewDiscussionStore creates a DiscussionStore backed by the given database.
func NewDiscussionStore(db *sql.DB) *DiscussionStore { return &DiscussionStore{db: db} }

// ---- Categories ----

// Categories are a fixed, instance-wide set seeded by migration — no runtime create/delete.

func (s *DiscussionStore) ListCategories(ctx context.Context) ([]model.DiscussionCategory, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description FROM discussion_categories ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("category list: %w", err)
	}
	defer rows.Close()
	var cats []model.DiscussionCategory
	for rows.Next() {
		var c model.DiscussionCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.Description); err != nil {
			return nil, err
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

func (s *DiscussionStore) GetCategory(ctx context.Context, id int64) (*model.DiscussionCategory, error) {
	var c model.DiscussionCategory
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, description FROM discussion_categories WHERE id = $1`, id,
	).Scan(&c.ID, &c.Name, &c.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// ---- Discussions ----

// NextNumber returns the next sequential discussion number for the repo.
func (s *DiscussionStore) NextNumber(ctx context.Context, repoID int64) (int, error) {
	var max sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(number) FROM discussions WHERE repo_id = $1`, repoID,
	).Scan(&max)
	if err != nil {
		return 0, fmt.Errorf("discussion next number: %w", err)
	}
	if max.Valid {
		return int(max.Int64) + 1, nil
	}
	return 1, nil
}

func (s *DiscussionStore) Create(ctx context.Context, d *model.Discussion) error {
	n, err := s.NextNumber(ctx, d.RepoID)
	if err != nil {
		return err
	}
	d.Number = n
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO discussions (repo_id, category_id, number, title, body, author_id, author_name)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, created_at, updated_at`,
		d.RepoID, d.CategoryID, d.Number, d.Title, d.Body, d.AuthorID, d.AuthorName,
	).Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "discussions_category_id_fkey" {
		return ErrUnknownDiscussionCategory
	}
	return err
}

// DiscussionListFilter selects one page of a repo's discussions. CategoryID 0 means every category; State is "open",
// "answered" or "closed", where closed means locked without an answer.
type DiscussionListFilter struct {
	CategoryID int64
	State      string
	// Text matches the title or body as a case-insensitive substring; replies are not searched.
	Text       string
	AuthorName string
	// LabelIDs must all be on the discussion.
	LabelIDs []int64
	// Sort is "oldest", "updated" (last activity), "comments" (most replies) or newest first.
	Sort   string
	Limit  int
	Offset int
}

// ListPage returns one page of the repo's discussions and how many match in all. Body is left empty: the list never
// shows it.
func (s *DiscussionStore) ListPage(ctx context.Context, repoID int64, f DiscussionListFilter) ([]model.Discussion, int, error) {
	b := &listBuilder{args: []any{repoID}}
	where := []string{"d.repo_id = $1", discussionStatePredicate(f.State)}
	if f.CategoryID != 0 {
		where = append(where, "d.category_id = "+b.arg(f.CategoryID))
	}
	if f.Text != "" {
		p := b.arg("%" + escapeLike(f.Text) + "%")
		where = append(where, `(d.title ILIKE `+p+` ESCAPE '\' OR d.body ILIKE `+p+` ESCAPE '\')`)
	}
	if f.AuthorName != "" {
		where = append(where, "LOWER(d.author_name) = LOWER("+b.arg(f.AuthorName)+")")
	}
	for _, id := range f.LabelIDs {
		where = append(where, "EXISTS (SELECT 1 FROM discussion_labels dl WHERE dl.discussion_id = d.id AND dl.label_id = "+b.arg(id)+")")
	}
	cond := strings.Join(where, " AND ")
	order := "d.created_at DESC, d.id DESC"
	switch f.Sort {
	case "oldest":
		order = "d.created_at ASC, d.id ASC"
	case "updated":
		order = "d.updated_at DESC, d.id DESC"
	case "comments":
		// A per-row count before LIMIT, served by idx_discussion_replies_discussion: accepted as for the issue list.
		order = "(SELECT COUNT(*) FROM discussion_replies sr WHERE sr.discussion_id = d.id) DESC, d.created_at DESC, d.id DESC"
	}
	countArgs := len(b.args)
	rows, err := s.db.QueryContext(ctx,
		`SELECT d.id, d.repo_id, d.category_id, d.number, d.title, '', d.author_id, d.author_name, d.is_locked, d.is_answered,
		        d.answer_id, d.created_at, d.updated_at, COUNT(*) OVER ()
		 FROM discussions d WHERE `+cond+` ORDER BY `+order+` LIMIT `+b.arg(f.Limit)+` OFFSET `+b.arg(f.Offset),
		b.args...,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("discussion list: %w", err)
	}
	defer rows.Close()
	var list []model.Discussion
	total := 0
	for rows.Next() {
		var d model.Discussion
		if err := rows.Scan(&d.ID, &d.RepoID, &d.CategoryID, &d.Number, &d.Title, &d.Body, &d.AuthorID, &d.AuthorName, &d.IsLocked, &d.IsAnswered, &d.AnswerID, &d.CreatedAt, &d.UpdatedAt, &total); err != nil {
			return nil, 0, err
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(list) == 0 && f.Offset > 0 {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussions d WHERE `+cond, b.args[:countArgs]...).Scan(&total)
	}
	return list, total, err
}

func discussionStatePredicate(state string) string {
	switch state {
	case "answered":
		return `d.is_answered`
	case "closed":
		return `d.is_locked AND NOT d.is_answered`
	default:
		return `NOT d.is_answered AND NOT d.is_locked`
	}
}

// DiscussionCounts tallies a repo's discussions by state across every category, and by category across every state.
type DiscussionCounts struct {
	Open, Answered, Closed int
	ByCategory             map[int64]int
}

func (c DiscussionCounts) Total() int { return c.Open + c.Answered + c.Closed }

func (s *DiscussionStore) Counts(ctx context.Context, repoID int64) (DiscussionCounts, error) {
	c := DiscussionCounts{ByCategory: map[int64]int{}}
	rows, err := s.db.QueryContext(ctx,
		`SELECT category_id, is_answered, is_locked, COUNT(*) FROM discussions WHERE repo_id = $1
		 GROUP BY category_id, is_answered, is_locked`,
		repoID,
	)
	if err != nil {
		return c, fmt.Errorf("discussion counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cat int64
		var answered, locked bool
		var n int
		if err := rows.Scan(&cat, &answered, &locked, &n); err != nil {
			return c, err
		}
		c.ByCategory[cat] += n
		switch {
		case answered:
			c.Answered += n
		case locked:
			c.Closed += n
		default:
			c.Open += n
		}
	}
	return c, rows.Err()
}

// ReplyStats returns, per discussion, its reply count and its repliers in order of first reply.
func (s *DiscussionStore) ReplyStats(ctx context.Context, discussionIDs []int64) (map[int64]int, map[int64][]string, error) {
	counts := map[int64]int{}
	repliers := map[int64][]string{}
	if len(discussionIDs) == 0 {
		return counts, repliers, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT discussion_id, author_name, COUNT(*) FROM discussion_replies WHERE discussion_id = ANY($1)
		 GROUP BY discussion_id, author_name ORDER BY discussion_id, MIN(created_at), MIN(id)`,
		discussionIDs,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("discussion reply stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var n int
		if err := rows.Scan(&id, &name, &n); err != nil {
			return nil, nil, err
		}
		counts[id] += n
		if name != "" {
			repliers[id] = append(repliers[id], name)
		}
	}
	return counts, repliers, rows.Err()
}

// Authors lists who started the repo's discussions, by name, for the list's Author menu.
func (s *DiscussionStore) Authors(ctx context.Context, repoID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT author_name FROM discussions WHERE repo_id = $1 AND author_name <> '' ORDER BY author_name LIMIT 100`, repoID)
	if err != nil {
		return nil, fmt.Errorf("discussion authors: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

func (s *DiscussionStore) CountByRepo(ctx context.Context, repoID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM discussions WHERE repo_id = $1`,
		repoID,
	).Scan(&n)
	return n, err
}

func (s *DiscussionStore) GetByNumber(ctx context.Context, repoID int64, number int) (*model.Discussion, error) {
	var d model.Discussion
	err := s.db.QueryRowContext(ctx,
		`SELECT id, repo_id, category_id, number, title, body, author_id, author_name, is_locked, is_answered, answer_id, created_at, updated_at
		 FROM discussions WHERE repo_id = $1 AND number = $2`,
		repoID, number,
	).Scan(&d.ID, &d.RepoID, &d.CategoryID, &d.Number, &d.Title, &d.Body, &d.AuthorID, &d.AuthorName, &d.IsLocked, &d.IsAnswered, &d.AnswerID, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("discussion get: %w", err)
	}
	return &d, nil
}

func (s *DiscussionStore) SetAnswer(ctx context.Context, discussionID int64, replyID *int64) error {
	if replyID == nil {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE discussions SET answer_id = NULL, is_answered = FALSE, updated_at = NOW() WHERE id = $1`,
			discussionID,
		); err != nil {
			return err
		}
		_, err := s.db.ExecContext(ctx,
			`UPDATE discussion_replies SET is_answer = FALSE WHERE discussion_id = $1`,
			discussionID,
		)
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE discussions SET answer_id = $2, is_answered = TRUE, updated_at = NOW()
		 WHERE id = $1
		   AND EXISTS (SELECT 1 FROM discussion_replies WHERE id = $2 AND discussion_id = $1)`,
		discussionID, *replyID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("reply does not belong to this discussion")
	}
	_, err = s.db.ExecContext(ctx,
		`UPDATE discussion_replies SET is_answer = (id = $2) WHERE discussion_id = $1`,
		discussionID, *replyID,
	)
	return err
}

func (s *DiscussionStore) LockDiscussion(ctx context.Context, id int64, locked bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE discussions SET is_locked = $2, updated_at = NOW() WHERE id = $1`,
		id, locked,
	)
	return err
}

func (s *DiscussionStore) UpdateContent(ctx context.Context, id int64, title, body string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE discussions SET title = $2, body = $3, updated_at = NOW() WHERE id = $1`,
		id, title, body,
	)
	return err
}

func (s *DiscussionStore) SetCategory(ctx context.Context, id, categoryID int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE discussions SET category_id = $2, updated_at = NOW() WHERE id = $1`,
		id, categoryID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ---- Replies ----

// CreateReply also bumps the discussion's updated_at, so sort:updated means last activity.
func (s *DiscussionStore) CreateReply(ctx context.Context, reply *model.DiscussionReply) error {
	return s.db.QueryRowContext(ctx,
		`WITH r AS (
		   INSERT INTO discussion_replies (discussion_id, parent_id, reply_to_id, author_id, author_name, body)
		   VALUES ($1, $2, $3, $4, $5, $6)
		   RETURNING id, discussion_id, created_at, updated_at
		 ), bump AS (
		   UPDATE discussions SET updated_at = r.created_at FROM r WHERE discussions.id = r.discussion_id
		 )
		 SELECT id, created_at, updated_at FROM r`,
		reply.DiscussionID, reply.ParentID, reply.ReplyToID, reply.AuthorID, reply.AuthorName, reply.Body,
	).Scan(&reply.ID, &reply.CreatedAt, &reply.UpdatedAt)
}

// GetReply returns a reply by id, or nil when there is none.
func (s *DiscussionStore) GetReply(ctx context.Context, id int64) (*model.DiscussionReply, error) {
	var r model.DiscussionReply
	err := s.db.QueryRowContext(ctx,
		`SELECT id, discussion_id, parent_id, reply_to_id, author_id, author_name, body, is_answer, created_at, updated_at
		 FROM discussion_replies WHERE id = $1`, id,
	).Scan(&r.ID, &r.DiscussionID, &r.ParentID, &r.ReplyToID, &r.AuthorID, &r.AuthorName, &r.Body, &r.IsAnswer, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reply get: %w", err)
	}
	return &r, nil
}

func (s *DiscussionStore) ListReplies(ctx context.Context, discussionID int64) ([]model.DiscussionReply, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, discussion_id, parent_id, reply_to_id, author_id, author_name, body, is_answer, created_at, updated_at
		 FROM discussion_replies WHERE discussion_id = $1 ORDER BY created_at ASC`,
		discussionID,
	)
	if err != nil {
		return nil, fmt.Errorf("reply list: %w", err)
	}
	defer rows.Close()
	var replies []model.DiscussionReply
	for rows.Next() {
		var r model.DiscussionReply
		if err := rows.Scan(&r.ID, &r.DiscussionID, &r.ParentID, &r.ReplyToID, &r.AuthorID, &r.AuthorName, &r.Body, &r.IsAnswer, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		replies = append(replies, r)
	}
	return replies, rows.Err()
}

func (s *DiscussionStore) DeleteReply(ctx context.Context, id, discussionID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM discussion_replies WHERE id = $1 AND discussion_id = $2`, id, discussionID)
	return err
}
