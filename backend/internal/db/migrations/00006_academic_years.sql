-- Academic years and semesters (ROADMAP M0-T11). The platform admin manages
-- them per org; professors read their active org's (to pick one for a class
-- in M1). Design: docs/specs/academic-years.md.
--
-- Org-scoped, standard org RLS. The admin's requests run with app.org_id set
-- to the org in the URL, so each admin transaction sees one org only (the
-- policy has no platform-admin clause).
--
-- Overlaps are refused by the database: years of one org, and semesters of
-- one year, may not share a day (inclusive date ranges). That a semester lies
-- inside its year is checked by the service under a lock on the year row.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE academic_years (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL REFERENCES orgs (id),
  label      text NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
  starts_on  date NOT NULL,
  ends_on    date NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (starts_on < ends_on),
  UNIQUE (id, org_id),
  CONSTRAINT academic_years_no_overlap
    EXCLUDE USING gist (org_id WITH =, daterange(starts_on, ends_on, '[]') WITH &&)
);

CREATE TABLE semesters (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  year_id    uuid NOT NULL,
  label      text NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
  starts_on  date NOT NULL,
  ends_on    date NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (starts_on < ends_on),
  -- Composite FK: a semester is in the same org as its year (ROADMAP 2.3).
  FOREIGN KEY (year_id, org_id) REFERENCES academic_years (id, org_id),
  CONSTRAINT semesters_no_overlap
    EXCLUDE USING gist (year_id WITH =, daterange(starts_on, ends_on, '[]') WITH &&)
);
CREATE INDEX semesters_org_year ON semesters (org_id, year_id, starts_on);

SELECT app_enable_org_rls('academic_years');
SELECT app_enable_org_rls('semesters');
GRANT SELECT, INSERT, UPDATE, DELETE ON academic_years, semesters TO kourassa_app;

-- +goose Down
DROP TABLE semesters;
DROP TABLE academic_years;
