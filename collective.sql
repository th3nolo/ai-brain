-- v9. A null contribution keeps feedback private, including pre-upgrade rows.
-- A replacement or dismissal removes the live join to question_memory.
ALTER TABLE query_feedback ADD COLUMN contribution TEXT;
CREATE UNIQUE INDEX feedback_contribution ON query_feedback(contribution) WHERE contribution IS NOT NULL;
CREATE INDEX active_corrections ON question_memory(domain,review_version,created) WHERE dismissed=0;
CREATE INDEX learning_decisions ON audit(json_extract(detail,'$.domain'),json_extract(detail,'$.review_version'),json_extract(detail,'$.sql')) WHERE action='analytics.learning';
PRAGMA user_version=9;
