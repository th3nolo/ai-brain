-- v6. Private mappings only. A generation identifies one interpretation
-- across repeated executions, so delayed feedback cannot overwrite a fix.
CREATE TABLE memory_key (id INTEGER PRIMARY KEY CHECK(id=1), secret BLOB NOT NULL) STRICT;
INSERT INTO memory_key VALUES(1,randomblob(32));
CREATE TABLE question_memory (
 actor TEXT NOT NULL REFERENCES people,
 fingerprint BLOB NOT NULL,
 domain TEXT NOT NULL REFERENCES guidance_reviews,
 revision TEXT NOT NULL,
 review_version INTEGER NOT NULL,
 generation TEXT NOT NULL UNIQUE,
 statement TEXT NOT NULL,
 created INTEGER NOT NULL DEFAULT (unixepoch()),
 PRIMARY KEY(actor,fingerprint)
) STRICT;
CREATE TRIGGER forget_person AFTER UPDATE OF digest ON people WHEN NEW.digest IS NULL BEGIN
 DELETE FROM question_memory WHERE actor=NEW.id;
END;
ALTER TABLE query_feedback ADD COLUMN corrected_sql TEXT NOT NULL DEFAULT '';
PRAGMA user_version=6;
