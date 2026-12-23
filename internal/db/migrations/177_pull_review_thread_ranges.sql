-- 0 means the thread is on one line; otherwise it covers start_line to line on diff_side.
ALTER TABLE pull_review_threads ADD COLUMN IF NOT EXISTS start_line INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pull_review_threads DROP CONSTRAINT IF EXISTS pull_review_threads_start_line_check;
ALTER TABLE pull_review_threads ADD CONSTRAINT pull_review_threads_start_line_check
    CHECK (start_line >= 0 AND start_line < GREATEST(line, 1));
