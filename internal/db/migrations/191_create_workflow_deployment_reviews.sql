-- One decision covers every Job of an environment in one attempt of a Run.
CREATE TABLE IF NOT EXISTS workflow_deployment_reviews (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,
    attempt INT NOT NULL,
    environment_id BIGINT REFERENCES ci_environments(id) ON DELETE SET NULL,
    environment TEXT NOT NULL,
    user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved', 'rejected', 'bypassed')),
    comment TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- An administrator may bypass the timer after somebody approved, so a bypass can stand next to a review.
CREATE UNIQUE INDEX IF NOT EXISTS idx_workflow_deployment_reviews_once
    ON workflow_deployment_reviews(run_id, attempt, environment_id, (decision = 'bypassed'));
CREATE INDEX IF NOT EXISTS idx_workflow_deployment_reviews_environment ON workflow_deployment_reviews(environment_id);
CREATE INDEX IF NOT EXISTS idx_workflow_deployment_reviews_user ON workflow_deployment_reviews(user_id);
