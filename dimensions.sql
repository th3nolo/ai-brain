-- v4. The facts are projections so a grant or source change needs no ETL.
CREATE VIEW dim_resource AS
 SELECT id AS resource, matter, kind, owner FROM resources;
CREATE VIEW fact_inventory AS
 SELECT id AS resource FROM resources;
CREATE VIEW fact_worklog AS
 SELECT resource, event, day, minutes FROM work_events;

CREATE TABLE dim_calendar (
 day TEXT PRIMARY KEY CHECK(date(day,'+0 days') IS day AND length(day)=10),
 month TEXT GENERATED ALWAYS AS (substr(day,1,7)) VIRTUAL,
 quarter TEXT GENERATED ALWAYS AS (substr(day,1,4)||'-Q'||((CAST(substr(day,6,2) AS INTEGER)-1)/3+1)) VIRTUAL,
 year TEXT GENERATED ALWAYS AS (substr(day,1,4)) VIRTUAL
) STRICT;
INSERT INTO dim_calendar(day) SELECT DISTINCT day FROM work_events;

ALTER TABLE dataset_reviews ADD COLUMN steward TEXT REFERENCES people;
UPDATE dataset_reviews SET steward=(
 SELECT actor FROM audit WHERE action='analytics.review' AND target=dataset_reviews.dataset
 AND actor IN (SELECT id FROM people) ORDER BY seq DESC LIMIT 1
);
ALTER TABLE reports ADD COLUMN metric_version INTEGER NOT NULL DEFAULT 1 CHECK(metric_version>0);
ALTER TABLE reports ADD COLUMN require_verified INTEGER NOT NULL DEFAULT 0 CHECK(require_verified IN (0,1));

-- Each owner reconciles a cumulative, inclusive UTC cutoff with an external total.
CREATE TABLE work_checks (
 resource TEXT PRIMARY KEY REFERENCES resources,
 through_day TEXT NOT NULL,
 checked INTEGER NOT NULL
) STRICT;
CREATE TRIGGER record_work_day AFTER INSERT ON work_events BEGIN
 INSERT INTO dim_calendar(day) VALUES(NEW.day) ON CONFLICT DO NOTHING;
 DELETE FROM work_checks WHERE resource=NEW.resource AND through_day>=NEW.day;
END;
CREATE INDEX work_by_resource_day ON work_events(resource,day);

CREATE UNIQUE INDEX query_trace ON audit(json_extract(detail,'$.query_id'))
 WHERE action='analytics.query';
CREATE TABLE query_feedback (
 query_seq INTEGER PRIMARY KEY REFERENCES audit,
 reason TEXT NOT NULL CHECK(reason IN ('metric','filter','freshness','other'))
) STRICT;
CREATE INDEX query_time ON audit(at) WHERE action='analytics.query';
PRAGMA user_version=4;
