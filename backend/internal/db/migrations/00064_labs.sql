-- Labs (M4-T01a): a class's labs, live (tied to one of its attendance
-- sessions) or normal (optional open and due dates), with their exercises
-- written in Markdown. Submissions, files, feedback and grades come in the
-- next M4 tasks. app_purge_class (00061) now deletes a class's labs too.
-- Spec: docs/specs/labs.md. Additive.

-- +goose Up
CREATE TABLE labs (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('live', 'normal')),
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  body_md     text NOT NULL DEFAULT '' CHECK (length(body_md) <= 100000),
  -- A live lab belongs to one session of its class; a normal lab to none.
  session_id  uuid,
  -- A normal lab's optional dates (the org's wall clock, stored as instants).
  opens_at    timestamptz,
  closes_at   timestamptz,
  state       text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'open', 'closed')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'live') = (session_id IS NOT NULL)),
  CHECK (kind = 'normal' OR (opens_at IS NULL AND closes_at IS NULL)),
  CHECK (opens_at IS NULL OR closes_at IS NULL OR closes_at > opens_at),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  FOREIGN KEY (session_id, class_id, org_id) REFERENCES attendance_sessions (id, class_id, org_id),
  UNIQUE (id, class_id, org_id)
);
CREATE INDEX labs_class_idx ON labs (class_id, created_at DESC, id DESC);
CREATE INDEX labs_session_idx ON labs (session_id) WHERE session_id IS NOT NULL;
SELECT app_enable_org_rls('labs');
-- No org, class or kind change.
GRANT SELECT, INSERT, DELETE ON labs TO kourassa_app;
GRANT UPDATE (title, body_md, session_id, opens_at, closes_at, state, updated_at) ON labs TO kourassa_app;

CREATE TABLE lab_exercises (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  lab_id      uuid NOT NULL,
  position    integer NOT NULL CHECK (position >= 0),
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  body_md     text NOT NULL DEFAULT '' CHECK (length(body_md) <= 100000),
  -- A live lab's exercises are released one by one (M4-T03).
  released_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (lab_id, class_id, org_id) REFERENCES labs (id, class_id, org_id) ON DELETE CASCADE,
  UNIQUE (id, lab_id, org_id)
);
CREATE INDEX lab_exercises_lab_idx ON lab_exercises (lab_id, position, id);
SELECT app_enable_org_rls('lab_exercises');
GRANT SELECT, INSERT, DELETE ON lab_exercises TO kourassa_app;
GRANT UPDATE (position, title, body_md, released_at, updated_at) ON lab_exercises TO kourassa_app;

-- The class purge (M3-T19c) deletes the class's labs before its sessions.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_class(p_class uuid, p_org uuid)
RETURNS TABLE (purged boolean, object_key text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_files uuid[];
BEGIN
  PERFORM 1 FROM classes c
  WHERE c.id = p_class AND c.org_id = p_org AND c.archived_at IS NOT NULL
    AND c.purge_at <= now() AND c.purge_notice_at >= c.archived_at AND c.purge_notice_at <= now() - interval '30 days'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;

  SELECT coalesce(array_agg(DISTINCT f), '{}') INTO v_files FROM (
    SELECT j.file_id AS f FROM absence_justifications j WHERE j.class_id = p_class AND j.org_id = p_org AND j.file_id IS NOT NULL
    UNION SELECT r.file_id FROM roster_imports r WHERE r.class_id = p_class AND r.org_id = p_org AND r.file_id IS NOT NULL) x;

  -- Children before parents (the foreign keys without a cascade).
  DELETE FROM absence_justifications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM participation_marks WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_records WHERE class_id = p_class AND org_id = p_org;
  -- Attempts take their questions and answers; assessments their items,
  -- extensions, grades and overrides.
  DELETE FROM attempts WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_overrides WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grades WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM assessments WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_categories WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_publications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_entries WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_imports WHERE class_id = p_class AND org_id = p_org;
  -- Labs (M4-T01a) point to sessions: before them (exercises cascade).
  DELETE FROM labs WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_sessions WHERE class_id = p_class AND org_id = p_org;
  -- Members take their groups, notes, progress and extensions.
  DELETE FROM class_members WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM class_groups WHERE class_id = p_class AND org_id = p_org;
  -- The class takes its sections' releases.
  DELETE FROM classes WHERE id = p_class AND org_id = p_org;

  -- Its stored events: the class topic (sessions and quizzes push on the
  -- staff channels, never stored; a student's user: events stay theirs).
  DELETE FROM events WHERE topic = 'class:' || p_class;
  DELETE FROM topic_seq WHERE topic = 'class:' || p_class;

  RETURN QUERY SELECT true, NULL::text;
  -- Its files, when nothing else points to them.
  RETURN QUERY
  DELETE FROM files f
  WHERE f.id = ANY (v_files) AND f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
  RETURNING true, f.object_key;
END
$$;
-- +goose StatementEnd

CREATE POLICY purge_class ON labs TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON lab_exercises TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY purge_class ON lab_exercises;
DROP POLICY purge_class ON labs;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_class(p_class uuid, p_org uuid)
RETURNS TABLE (purged boolean, object_key text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_files uuid[];
BEGIN
  PERFORM 1 FROM classes c
  WHERE c.id = p_class AND c.org_id = p_org AND c.archived_at IS NOT NULL
    AND c.purge_at <= now() AND c.purge_notice_at >= c.archived_at AND c.purge_notice_at <= now() - interval '30 days'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;

  SELECT coalesce(array_agg(DISTINCT f), '{}') INTO v_files FROM (
    SELECT j.file_id AS f FROM absence_justifications j WHERE j.class_id = p_class AND j.org_id = p_org AND j.file_id IS NOT NULL
    UNION SELECT r.file_id FROM roster_imports r WHERE r.class_id = p_class AND r.org_id = p_org AND r.file_id IS NOT NULL) x;

  -- Children before parents (the foreign keys without a cascade).
  DELETE FROM absence_justifications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM participation_marks WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_records WHERE class_id = p_class AND org_id = p_org;
  -- Attempts take their questions and answers; assessments their items,
  -- extensions, grades and overrides.
  DELETE FROM attempts WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_overrides WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grades WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM assessments WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_categories WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_publications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_entries WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_imports WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_sessions WHERE class_id = p_class AND org_id = p_org;
  -- Members take their groups, notes, progress and extensions.
  DELETE FROM class_members WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM class_groups WHERE class_id = p_class AND org_id = p_org;
  -- The class takes its sections' releases.
  DELETE FROM classes WHERE id = p_class AND org_id = p_org;

  -- Its stored events: the class topic (sessions and quizzes push on the
  -- staff channels, never stored; a student's user: events stay theirs).
  DELETE FROM events WHERE topic = 'class:' || p_class;
  DELETE FROM topic_seq WHERE topic = 'class:' || p_class;

  RETURN QUERY SELECT true, NULL::text;
  -- Its files, when nothing else points to them.
  RETURN QUERY
  DELETE FROM files f
  WHERE f.id = ANY (v_files) AND f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
  RETURNING true, f.object_key;
END
$$;
-- +goose StatementEnd

DROP TABLE lab_exercises;
DROP TABLE labs;
