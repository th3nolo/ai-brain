-- v10. Only the outcome of a paired comparison survives. The original
-- query event already owns the actor and execution time.
CREATE TABLE plan_evaluations (
 query_seq INTEGER PRIMARY KEY REFERENCES audit,
 learning TEXT NOT NULL REFERENCES learnings(id) ON DELETE CASCADE,
 verdict TEXT NOT NULL CHECK(verdict IN ('approved','previous','neither'))
) STRICT;
CREATE INDEX evaluations_by_learning ON plan_evaluations(learning);
PRAGMA user_version=10;
