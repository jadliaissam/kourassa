-- The weekly timetable (M7-T06a): a class's owner sets its weekly slots
-- (an ISO weekday, a wall-clock start in the org's zone, a length, a group
-- or the whole class, a room, the dates it is active). Saving a slot, and
-- the daily sweeper attendance.timetable_generate, create the slot's planned
-- sessions of the next 14 days: ordinary planned attendance sessions that
-- remember (slot_id, occurs_on), unique, so each occurrence is created once.
-- A generated session the professor deletes or edits by hand records
-- timetable_skips(slot_id, occurs_on): it is never recreated, nor removed by
-- a slot change. Spec: docs/specs/attendance.md ("Timetable (M7-T06)").
--
-- RLS: the standard org policy on both tables; the owner filter is in the
-- routes' queries. The class's purge takes them: app_purge_class deletes
-- the sessions, then the groups (a group's slots cascade), then the class
-- (the other slots cascade); a slot's skips cascade with it. A deleted slot
-- leaves its kept sessions (touched, open, closed) with slot_id NULL.
--
-- app_timetable_classes: the sweeper's look-up across orgs (ids only).
-- Additive: two tables, two nullable columns, a function and a policy;
-- older binaries never write the new columns.

-- +goose Up
CREATE TABLE timetable_slots (
  id           uuid PRIMARY KEY,
  org_id       uuid NOT NULL,
  class_id     uuid NOT NULL,
  group_id     uuid,
  weekday      smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7), -- ISO: 1 Monday … 7 Sunday
  starts_local time NOT NULL CHECK (starts_local = date_trunc('minute', starts_local)),
  minutes      integer NOT NULL CHECK (minutes BETWEEN 10 AND 480),
  room         text NOT NULL DEFAULT '' CHECK (length(room) <= 60),
  active_from  date NOT NULL,
  active_to    date CHECK (active_to >= active_from),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (group_id, class_id, org_id) REFERENCES class_groups (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX timetable_slots_class_idx ON timetable_slots (class_id, weekday, starts_local);
CREATE INDEX timetable_slots_group_idx ON timetable_slots (group_id) WHERE group_id IS NOT NULL;
SELECT app_enable_org_rls('timetable_slots');
GRANT SELECT, INSERT, DELETE ON timetable_slots TO kourassa_app;
GRANT UPDATE (group_id, weekday, starts_local, minutes, room, active_from, active_to, updated_at) ON timetable_slots TO kourassa_app;

-- An occurrence the professor took out of the generation (deleted or
-- edited by hand). Never deleted by the app: it goes with its slot.
CREATE TABLE timetable_skips (
  slot_id    uuid NOT NULL,
  occurs_on  date NOT NULL,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (slot_id, occurs_on),
  FOREIGN KEY (slot_id, class_id, org_id) REFERENCES timetable_slots (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('timetable_skips');
GRANT SELECT, INSERT ON timetable_skips TO kourassa_app;

-- A generated session: its slot and the occurrence's date in the org's
-- zone. Written at the insert only (no UPDATE grant); a deleted slot sets
-- slot_id NULL on the sessions it leaves (occurs_on stays, as a record).
ALTER TABLE attendance_sessions ADD COLUMN slot_id uuid, ADD COLUMN occurs_on date,
  ADD CONSTRAINT attendance_sessions_slot_fkey FOREIGN KEY (slot_id, class_id, org_id)
    REFERENCES timetable_slots (id, class_id, org_id) ON DELETE SET NULL (slot_id),
  ADD CONSTRAINT attendance_sessions_slot_occurrence_key UNIQUE (slot_id, occurs_on),
  ADD CONSTRAINT attendance_sessions_slot_occurs_check CHECK (slot_id IS NULL OR occurs_on IS NOT NULL);

-- The sweeper's look-up: the classes with a slot still active on or after
-- p_from (the slots drive it), writable (class and org not archived, owner
-- and membership active: docs/specs/classes.md), after p_after by class id
-- (keyset), ids and orgs only.
-- +goose StatementBegin
CREATE FUNCTION app_timetable_classes(p_from date, p_after uuid, p_limit integer)
RETURNS TABLE (class_id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT t.class_id, t.org_id
  FROM (SELECT DISTINCT s.class_id, s.org_id FROM timetable_slots s
        WHERE (s.active_to IS NULL OR s.active_to >= p_from)
          AND s.class_id > coalesce(p_after, '00000000-0000-0000-0000-000000000000'::uuid)) t
  JOIN classes c ON c.id = t.class_id AND c.org_id = t.org_id
  JOIN orgs o ON o.id = t.org_id
  JOIN accounts a ON a.id = c.owner_id
  JOIN org_memberships m ON m.org_id = t.org_id AND m.professor_id = c.owner_id
  WHERE c.archived_at IS NULL AND o.archived_at IS NULL AND a.status = 'active' AND m.status = 'active'
  ORDER BY t.class_id
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_timetable_classes(date, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_timetable_classes(date, uuid, integer) TO kourassa_app;

-- The definer reads the slots as the table owner (FORCE RLS); like
-- attendance_due_lookup (00018), this keeps it working if the owner is ever
-- a plain role. It never applies to kourassa_app.
CREATE POLICY timetable_lookup ON timetable_slots FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY timetable_lookup ON timetable_slots;
DROP FUNCTION app_timetable_classes(date, uuid, integer);
ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_slot_occurs_check,
  DROP CONSTRAINT attendance_sessions_slot_occurrence_key, DROP CONSTRAINT attendance_sessions_slot_fkey,
  DROP COLUMN occurs_on, DROP COLUMN slot_id;
DROP TABLE timetable_skips;
DROP TABLE timetable_slots;
