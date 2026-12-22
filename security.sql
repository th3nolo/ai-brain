-- v3. Upgrade once, without ever extending the deadline on restart.
ALTER TABLE people ADD COLUMN token_expires INTEGER NOT NULL DEFAULT 0 CHECK(token_expires>=0);
UPDATE people SET token_expires=unixepoch()+86400 WHERE digest IS NOT NULL;

-- Preserve exclusions, ownership and provenance. Clear outstanding incoming grants.
DELETE FROM dataset_grants WHERE person IN (SELECT id FROM people WHERE digest IS NULL);
DELETE FROM direct_shares WHERE person IN (SELECT id FROM people WHERE digest IS NULL);
DELETE FROM teams WHERE person IN (SELECT id FROM people WHERE digest IS NULL);
CREATE TRIGGER disable_person AFTER UPDATE OF digest ON people WHEN NEW.digest IS NULL BEGIN
  DELETE FROM dataset_grants WHERE person=NEW.id;
  DELETE FROM direct_shares WHERE person=NEW.id;
  DELETE FROM teams WHERE person=NEW.id;
END;

PRAGMA user_version=3;
