-- v2. No automatic approvals or grants, including on upgrade.
CREATE TABLE dataset_reviews (
  dataset TEXT PRIMARY KEY,
  version INTEGER NOT NULL CHECK(version>0)
) STRICT;

CREATE TABLE approved_columns (
  dataset TEXT NOT NULL REFERENCES dataset_reviews,
  field TEXT NOT NULL,
  PRIMARY KEY(dataset,field)
) STRICT;

CREATE TABLE dataset_grants (
  dataset TEXT NOT NULL REFERENCES dataset_reviews,
  person TEXT NOT NULL REFERENCES people,
  expires INTEGER NOT NULL,
  pii INTEGER NOT NULL CHECK(pii IN (0,1)),
  PRIMARY KEY(dataset,person)
) STRICT;

-- The resource is authoritative for ownership, grants and matter lineage.
CREATE TABLE work_events (
  resource TEXT NOT NULL REFERENCES resources,
  event TEXT NOT NULL,
  day TEXT NOT NULL,
  minutes INTEGER NOT NULL CHECK(minutes BETWEEN 1 AND 1440),
  PRIMARY KEY(resource,event)
) STRICT;

-- Only a normalized query definition is shared. No results, user tokens or PII settings.
CREATE TABLE reports (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL REFERENCES people,
  team TEXT NOT NULL,
  statement TEXT NOT NULL
) STRICT;

PRAGMA user_version=2;
