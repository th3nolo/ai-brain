-- v7. Old prompts cannot be reconstructed. Existing mappings remain exact.
ALTER TABLE question_memory ADD COLUMN semantic BLOB;
CREATE TABLE learnings (
 id TEXT PRIMARY KEY,
 domain TEXT NOT NULL REFERENCES guidance_reviews,
 revision TEXT NOT NULL,
 review_version INTEGER NOT NULL,
 statement TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('pending','approved'))
) STRICT;
CREATE UNIQUE INDEX learning_intent ON learnings(domain,revision,review_version,statement);
-- Decisions expire with the review that authorized them.
CREATE TRIGGER expire_learnings AFTER UPDATE ON guidance_reviews BEGIN
 DELETE FROM learnings WHERE domain=NEW.domain;
END;
PRAGMA user_version=7;
