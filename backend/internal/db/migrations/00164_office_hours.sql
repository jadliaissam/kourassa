-- Office hours (UX12-T02s, docs/plans/UX.md decision 12; spec
-- docs/specs/calendar.md, "Office hours"): a professor's "Permanence de
-- bureau" in one org, one-off or weekly, in a room, shown to the classes
-- they choose (none: only their own calendar).
--
-- office_hours: the date (a one-off's day, or a weekly series' first day,
-- whose weekday it repeats on), the start and end as minutes of the day in
-- the org's zone (wall-clock: a weekly 10:00 stays 10:00 across a DST
-- change), and for a weekly series an optional last day. The calendar reads
-- expand the series over their bounded window (internal/calendar).
-- Org RLS (a student's read is filtered to their classes by the query);
-- only the owner, a professor, inserts, updates or deletes (restrictive
-- policies). Goes with the account (cascade).
--
-- office_hour_classes: the classes an office hour is shown to; each one the
-- owner's class in the same org (restrictive policies). Goes with the office
-- hour and with the class (cascade).
--
-- Additive: two new tables; older binaries never read them.

-- +goose Up
CREATE TABLE office_hours (
  id           uuid PRIMARY KEY,
  org_id       uuid NOT NULL REFERENCES orgs (id),
  owner_id     uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  room         text NOT NULL CHECK (length(room) BETWEEN 1 AND 120),
  first_on     date NOT NULL,
  start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1438),
  end_minute   smallint NOT NULL CHECK (end_minute BETWEEN 1 AND 1439 AND end_minute > start_minute),
  weekly       boolean NOT NULL DEFAULT false,
  until_on     date CHECK (until_on IS NULL OR (weekly AND until_on >= first_on)),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, org_id)
);
-- The professor's reads (calendar and list) and the account's cascade.
CREATE INDEX office_hours_owner_idx ON office_hours (owner_id, org_id);
SELECT app_enable_org_rls('office_hours');
CREATE POLICY office_hours_owner_insert ON office_hours AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (owner_id = app_account_id() AND app_role() = 'professor');
CREATE POLICY office_hours_owner_update ON office_hours AS RESTRICTIVE FOR UPDATE TO kourassa_app
  USING (owner_id = app_account_id()) WITH CHECK (owner_id = app_account_id() AND app_role() = 'professor');
CREATE POLICY office_hours_owner_delete ON office_hours AS RESTRICTIVE FOR DELETE TO kourassa_app
  USING (owner_id = app_account_id());
GRANT SELECT, INSERT, DELETE ON office_hours TO kourassa_app;
GRANT UPDATE (room, first_on, start_minute, end_minute, weekly, until_on, updated_at) ON office_hours TO kourassa_app;

CREATE TABLE office_hour_classes (
  office_hour_id uuid NOT NULL,
  class_id       uuid NOT NULL,
  org_id         uuid NOT NULL,
  PRIMARY KEY (office_hour_id, class_id),
  FOREIGN KEY (office_hour_id, org_id) REFERENCES office_hours (id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- The student's read (from their classes) and the class's cascade.
CREATE INDEX office_hour_classes_class_idx ON office_hour_classes (class_id);
SELECT app_enable_org_rls('office_hour_classes');
CREATE POLICY office_hour_classes_owner_insert ON office_hour_classes AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (
    EXISTS (SELECT 1 FROM office_hours h WHERE h.id = office_hour_classes.office_hour_id AND h.org_id = office_hour_classes.org_id AND h.owner_id = app_account_id())
    AND EXISTS (SELECT 1 FROM classes c WHERE c.id = office_hour_classes.class_id AND c.org_id = office_hour_classes.org_id AND c.owner_id = app_account_id()));
CREATE POLICY office_hour_classes_owner_delete ON office_hour_classes AS RESTRICTIVE FOR DELETE TO kourassa_app
  USING (EXISTS (SELECT 1 FROM office_hours h WHERE h.id = office_hour_classes.office_hour_id AND h.org_id = office_hour_classes.org_id AND h.owner_id = app_account_id()));
-- Never updated: a change deletes and inserts.
GRANT SELECT, INSERT, DELETE ON office_hour_classes TO kourassa_app;

-- +goose Down
DROP TABLE office_hour_classes;
DROP TABLE office_hours;
