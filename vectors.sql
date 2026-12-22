-- Each embedding belongs to one exact live passage. Replacement removes both
-- through the same foreign key cascade as terms and reviewed answers.
CREATE TABLE brain_vectors (
  source TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  model TEXT NOT NULL,
  embedding BLOB NOT NULL CHECK(length(embedding)=1536),
  PRIMARY KEY(source,ordinal),
  FOREIGN KEY(source,ordinal) REFERENCES brain_passages ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
ALTER TABLE brain_sources ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';
PRAGMA user_version=13;
