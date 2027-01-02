package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// A new entry here needs a decision: does the row go with the item, and if no foreign key does it, does Purge?
var (
	itemForeignKeys = strings.Fields(`
		comments.issue_id:c comments.parent_id:c comments.pull_id:c comments.review_id:n commit_statuses.run_id:n
		discussion_labels.discussion_id:c discussion_replies.discussion_id:c discussion_replies.parent_id:c
		discussion_replies.reply_to_id:n discussions.answer_id:n events.comment_id:c events.issue_id:c events.pull_id:c
		issue_assignees.issue_id:c issue_events.issue_id:c issue_events.pull_id:n issue_labels.issue_id:c
		mentions.comment_id:c project_cards.issue_id:c project_cards.pull_id:c pull_assignees.pull_id:c
		merge_queue_entry_pulls.pull_id:c pull_conversation_reads.comment_id:c pull_conversation_reads.pull_id:c pull_conversation_reads.thread_id:c
		pull_earlier_heads.pull_id:c pull_events.pull_id:c pull_file_views.pull_id:c pull_issue_links.issue_id:c
		pull_issue_links.pull_id:c pull_labels.pull_id:c pull_line_comments.pending_review_id:c
		pull_line_comments.pull_id:c pull_line_comments.review_id:n pull_line_comments.thread_id:c
		pull_pending_reviews.pull_id:c pull_review_requested_teams.pull_id:c pull_review_threads.pull_id:c
		pull_reviews.pull_id:c pull_visits.pull_id:c reactions.comment_id:c reactions.discussion_id:c
		reactions.discussion_reply_id:c workflow_deployment_reviews.run_id:c workflow_jobs.run_id:c
		workflow_run_sources.run_id:c workflow_runs.pull_request_id:n workflow_steps.job_id:c`)

	// What names an item, or a Run of one, without a foreign key.
	itemColumns = strings.Fields(`
		deleted_conversations.number deletion_requests.number notifications.subject_id notifications.subject_kind
		notifications.subject_title notifications.subject_url saved_threads.number thread_subscriptions.number
		webhook_deliveries.subject_kind webhook_deliveries.subject_number webhook_deliveries.subject_repo_id
		workflow_artifacts.job_id workflow_artifacts.run_id workflow_log_chunks.job_id`)

	// Named alike, and about something else.
	otherColumns = strings.Fields(`
		milestones.number package_manifests.pull_count package_manifests.subject_digest package_tags.pull_count
		secret_scan_alerts.number workflow_runs.number discussions.number issues.number pull_requests.number`)
)

func TestPurge_KnowsEveryTableThatNamesAnItem(t *testing.T) {
	db := testutil.OpenTestDB(t)
	list := func(query string) []string {
		rows, err := db.QueryContext(context.Background(), query)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	compare := func(what string, got, known []string) {
		for _, name := range got {
			if !slices.Contains(known, name) {
				t.Errorf("%s %s isn't known to the purge: add it to DeletionStore.Purge or say here why not", what, name)
			}
		}
		for _, name := range known {
			if !slices.Contains(got, name) {
				t.Errorf("%s %s is gone: take it out of this list", what, name)
			}
		}
	}
	compare("foreign key", list(`
		SELECT c.conrelid::regclass::text || '.' || a.attname || ':' || c.confdeltype::text
		FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f' AND c.confrelid::regclass::text IN ('issues', 'pull_requests', 'discussions', 'comments', 'discussion_replies',
			'pull_reviews', 'pull_review_threads', 'pull_line_comments', 'pull_pending_reviews', 'workflow_runs', 'workflow_jobs')`), itemForeignKeys)

	compare("column", list(`
		SELECT c.table_name || '.' || c.column_name FROM information_schema.columns c
		WHERE c.table_schema = 'public'
		  AND (c.column_name IN ('number', 'pr_number') OR c.column_name LIKE '%subject\_%'
		       OR c.column_name ~ '^(issue|pull|discussion|comment|reply|thread|review|run|job)_(id|number|count)$' OR c.column_name ~ '_(issue|pull|discussion|run|job)_id$')
		  AND NOT EXISTS (SELECT 1 FROM pg_constraint f JOIN pg_attribute a ON a.attrelid = f.conrelid AND a.attnum = ANY (f.conkey)
		                  WHERE f.contype = 'f' AND f.conrelid::regclass::text = c.table_name AND a.attname = c.column_name)`),
		slices.Concat(itemColumns, otherColumns))
}
