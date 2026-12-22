-- One database per firm. A missing policy grants no clearance.
CREATE TABLE people (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE COLLATE NOCASE,
  admin INTEGER NOT NULL CHECK(admin IN (0,1)),
  digest BLOB UNIQUE CHECK(digest IS NULL OR length(digest)=32)
) STRICT;

CREATE TABLE teams (
  team TEXT NOT NULL,
  person TEXT NOT NULL REFERENCES people,
  PRIMARY KEY(team,person)
) STRICT;
CREATE INDEX by_person ON teams(person);

CREATE TABLE matters (
  id TEXT PRIMARY KEY,
  client TEXT NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL
) STRICT;
CREATE TABLE walls (
  matter TEXT PRIMARY KEY REFERENCES matters,
  mode TEXT NOT NULL CHECK(mode IN ('include','exclude','open')),
  version INTEGER NOT NULL CHECK(version>0)
) STRICT;
CREATE TABLE members (
  matter TEXT NOT NULL REFERENCES walls,
  person TEXT NOT NULL REFERENCES people,
  PRIMARY KEY(matter,person)
) STRICT;

CREATE TABLE resources (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL REFERENCES people,
  matter TEXT NOT NULL REFERENCES matters,
  kind TEXT NOT NULL CHECK(kind IN ('chat','file','project')),
  title TEXT NOT NULL,
  body TEXT NOT NULL,
  restricted INTEGER NOT NULL CHECK(restricted IN (0,1)),
  CHECK(restricted=0 OR kind='project'),
  CHECK(body='' OR kind!='project')
) STRICT;
CREATE INDEX owned ON resources(owner);
CREATE TABLE direct_shares (
  resource TEXT NOT NULL REFERENCES resources,
  person TEXT NOT NULL REFERENCES people,
  PRIMARY KEY(resource,person)
) STRICT;
CREATE INDEX by_recipient ON direct_shares(person);
CREATE TABLE team_shares (
  resource TEXT NOT NULL REFERENCES resources,
  team TEXT NOT NULL,
  PRIMARY KEY(resource,team)
) STRICT;
CREATE INDEX by_team ON team_shares(team);

CREATE TABLE sources (
  parent TEXT NOT NULL REFERENCES resources,
  source TEXT NOT NULL REFERENCES resources,
  PRIMARY KEY(parent,source),
  CHECK(parent<>source)
) STRICT;
CREATE INDEX reverse_links ON sources(source);
CREATE TABLE history (
  chat TEXT NOT NULL REFERENCES resources,
  matter TEXT NOT NULL REFERENCES matters,
  PRIMARY KEY(chat,matter)
) STRICT;

-- A chat inherits the entire source project, including files added later.
-- Deleting a link never deletes history. Resources cannot be retagged.
CREATE TRIGGER remember_source AFTER INSERT ON sources BEGIN
  INSERT OR IGNORE INTO history
    SELECT NEW.parent,s.matter FROM resources p JOIN resources s ON s.id=NEW.source
    WHERE p.id=NEW.parent AND p.kind='chat';
  INSERT OR IGNORE INTO history
    SELECT NEW.parent,f.matter FROM sources l JOIN resources f ON f.id=l.source
    JOIN resources p ON p.id=NEW.parent WHERE l.parent=NEW.source AND p.kind='chat';
  INSERT OR IGNORE INTO history
    SELECT l.parent,f.matter FROM sources l JOIN resources f ON f.id=NEW.source
    WHERE l.source=NEW.parent;
END;

CREATE TABLE audit (
  seq INTEGER PRIMARY KEY,
  at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL,
  detail TEXT NOT NULL CHECK(json_valid(detail))
) STRICT;

-- The single enforcement path for resources, sources and retrieval.
CREATE VIEW clearance AS
  SELECT u.id AS person,w.matter FROM people u CROSS JOIN walls w
  LEFT JOIN members m ON m.matter=w.matter AND m.person=u.id
  WHERE w.mode='open' OR (w.mode='include' AND m.person IS NOT NULL)
     OR (w.mode='exclude' AND m.person IS NULL);

CREATE VIEW required AS
  SELECT id AS resource,matter FROM resources
  UNION ALL SELECT chat,matter FROM history
  UNION ALL SELECT p.id,f.matter FROM resources p
    JOIN sources s ON s.parent=p.id JOIN resources f ON f.id=s.source
    WHERE p.kind='project' AND p.restricted=1;

CREATE VIEW cleared AS
  SELECT u.id AS person,r.id AS resource FROM people u CROSS JOIN resources r
  WHERE NOT EXISTS (
    SELECT 1 FROM required need WHERE need.resource=r.id AND NOT EXISTS (
      SELECT 1 FROM clearance c WHERE c.person=u.id AND c.matter=need.matter
    )
  );

CREATE VIEW readable AS
  SELECT c.person,c.resource FROM cleared c JOIN resources r ON r.id=c.resource
  WHERE r.owner=c.person OR EXISTS (
    SELECT 1 FROM direct_shares d WHERE d.resource=c.resource AND d.person=c.person
  ) OR EXISTS (
    SELECT 1 FROM team_shares s JOIN teams t ON t.team=s.team
    WHERE s.resource=c.resource AND t.person=c.person
  );

PRAGMA user_version=1;
