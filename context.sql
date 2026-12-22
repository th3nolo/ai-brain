-- v5. Curators approve a particular compiled revision, never arbitrary SQL.
CREATE TABLE guidance_reviews (
 domain TEXT PRIMARY KEY,
 dataset TEXT NOT NULL REFERENCES dataset_reviews,
 dataset_version INTEGER NOT NULL,
 revision TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0),
 reviewer TEXT NOT NULL REFERENCES people,
 reviewed_at INTEGER NOT NULL,
 approved INTEGER NOT NULL CHECK(approved IN (0,1))
) STRICT;
-- Re-enabling an identity cannot revive approvals made before a suspension.
CREATE TRIGGER withdraw_guidance AFTER UPDATE OF digest ON people WHEN NEW.digest IS NULL BEGIN
 UPDATE guidance_reviews SET approved=0,version=version+1 WHERE reviewer=NEW.id AND approved=1;
END;
CREATE INDEX analyst_outcomes ON audit(at,action) WHERE action IN ('analytics.query','analytics.denied','analytics.save','analytics.feedback');
PRAGMA user_version=5;
