-- One space mirrors one source audience. A reader must be a current
-- member, even when they are a steward or an administrator.
CREATE TABLE brain_spaces (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  team TEXT NOT NULL,
  steward TEXT NOT NULL REFERENCES people,
  version INTEGER NOT NULL CHECK(version>0)
) STRICT;
CREATE VIEW brain_readers AS
  SELECT s.id AS space,t.person,s.steward FROM brain_spaces s
  JOIN teams t ON t.team=s.team;

-- Keep a watermark after deletion so stale connector events cannot reopen it.
CREATE TABLE brain_sources (
  id TEXT PRIMARY KEY,
  space TEXT NOT NULL REFERENCES brain_spaces,
  origin TEXT NOT NULL,
  external TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK(revision>0),
  digest TEXT NOT NULL,
  kind TEXT NOT NULL,
  title TEXT NOT NULL,
  link TEXT NOT NULL,
  captured INTEGER NOT NULL,
  expires INTEGER NOT NULL,
  withdrawn INTEGER NOT NULL CHECK(withdrawn IN (0,1)),
  UNIQUE(space,origin,external)
) STRICT;
CREATE TABLE brain_passages (
  source TEXT NOT NULL REFERENCES brain_sources ON DELETE CASCADE,
  ordinal INTEGER NOT NULL CHECK(ordinal>0),
  body TEXT NOT NULL,
  PRIMARY KEY(source,ordinal)
) STRICT;
CREATE TABLE brain_terms (
  term TEXT NOT NULL,
  source TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  in_title INTEGER NOT NULL CHECK(in_title IN (0,1)),
  PRIMARY KEY(term,source,ordinal),
  FOREIGN KEY(source,ordinal) REFERENCES brain_passages ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
CREATE INDEX brain_terms_by_passage ON brain_terms(source,ordinal);

-- A source replacement deletes the old passages and every derived answer.
CREATE TABLE brain_memories (
  id TEXT PRIMARY KEY,
  source TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  revision INTEGER NOT NULL,
  question TEXT NOT NULL,
  normalized TEXT NOT NULL,
  answer TEXT NOT NULL,
  author TEXT NOT NULL REFERENCES people,
  created INTEGER NOT NULL,
  reviewer TEXT REFERENCES people,
  reviewed INTEGER,
  state TEXT NOT NULL CHECK(state IN ('pending','approved','retired')),
  CHECK(reviewer IS NULL OR reviewer<>author),
  FOREIGN KEY(source,ordinal) REFERENCES brain_passages ON DELETE CASCADE
) STRICT;
CREATE INDEX brain_answers ON brain_memories(normalized,source) WHERE state='approved';
CREATE INDEX brain_reviews ON brain_memories(source,ordinal,state);
CREATE UNIQUE INDEX brain_pending ON brain_memories(source,normalized,author) WHERE state='pending';
PRAGMA user_version=12;
