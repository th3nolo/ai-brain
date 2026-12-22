-- v8. Each confirmed question owns its feedback independently of the
-- candidate it selected. Withdrawn shared interpretations cannot survive
-- as private copies. A dismissal retains only a bounded exclusion.
ALTER TABLE question_memory ADD COLUMN embedded INTEGER NOT NULL DEFAULT 0 CHECK(embedded IN (0,1));
ALTER TABLE question_memory ADD COLUMN dismissed INTEGER NOT NULL DEFAULT 0 CHECK(dismissed IN (0,1));
ALTER TABLE question_memory ADD COLUMN learning TEXT REFERENCES learnings(id) ON DELETE CASCADE;
CREATE INDEX memory_learning ON question_memory(learning);
PRAGMA user_version=8;
