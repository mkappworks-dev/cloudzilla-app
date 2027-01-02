-- The commit that auto-merge of a pull request from a fork was turned on for, or the one that a writer of the base pushed
-- since. Empty for a pull request inside one repository, where only its writers can push.
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS auto_merge_head_sha TEXT NOT NULL DEFAULT '';

-- Nobody knows which commit an earlier auto-merge from a fork was turned on for, so it turns off.
WITH armed AS (
    SELECT id, auto_merge_by FROM pull_requests
    WHERE auto_merge_enabled AND state <> 'merged' AND auto_merge_head_sha = ''
      AND (head_repo_id = repo_id OR (head_repo_id IS NULL AND head_repo_label = '')) IS NOT TRUE
    ORDER BY id FOR NO KEY UPDATE
), off AS (
    UPDATE pull_requests pr
    SET auto_merge_enabled = FALSE, auto_merge_strategy = NULL, auto_merge_by = NULL, auto_merge_publish_to = NULL, updated_at = NOW()
    FROM armed WHERE pr.id = armed.id
    RETURNING pr.id, pr.repo_id, pr.number, pr.title, pr.state, armed.auto_merge_by
), told AS (
    INSERT INTO notifications (user_id, actor_id, actor_name, type, repo_id, repo_name, owner_name, subject_id, subject_url, subject_title, subject_kind)
    SELECT off.auto_merge_by, ghost_user_id(), 'Cloudzilla', 'auto_merge_disabled', r.id, r.name, r.owner_name, off.number,
           '/' || r.owner_name || '/' || r.name || '/pulls/' || off.number, off.title, 'pull'
    FROM off JOIN repositories r ON r.id = off.repo_id
    WHERE off.state = 'open' AND off.auto_merge_by IS NOT NULL AND r.deleted_at IS NULL
)
INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type, detail)
SELECT id, ghost_user_id(), 'Cloudzilla', 'auto_merge_disabled', 'upgraded' FROM off;
