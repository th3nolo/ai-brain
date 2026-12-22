-- v11. A suggestion belongs to one issuance of a grant. Reissuing a grant
-- with the same person, expiry and columns must not revive an old suggestion.
CREATE TABLE grant_generations (
  dataset TEXT NOT NULL,
  person TEXT NOT NULL,
  generation BLOB NOT NULL CHECK(length(generation)=16),
  PRIMARY KEY(dataset,person),
  FOREIGN KEY(dataset,person) REFERENCES dataset_grants(dataset,person) ON DELETE CASCADE
) STRICT;
INSERT INTO grant_generations SELECT dataset,person,randomblob(16) FROM dataset_grants;
CREATE TRIGGER issue_generation AFTER INSERT ON dataset_grants BEGIN
  INSERT INTO grant_generations VALUES(NEW.dataset,NEW.person,randomblob(16));
END;
CREATE TRIGGER renew_generation AFTER UPDATE ON dataset_grants BEGIN
  UPDATE grant_generations SET generation=randomblob(16)
    WHERE dataset=NEW.dataset AND person=NEW.person;
END;
-- Isolate current, actor-scoped entries before the candidate scan.
CREATE INDEX searchable_memory ON question_memory(actor,domain,revision,review_version,created DESC)
 WHERE dismissed=0;
CREATE INDEX searchable_learnings ON learnings(domain,revision,review_version,id)
 WHERE state='approved';
PRAGMA user_version=11;
