-- Lab files (M4-T01b): a lab's materials (lab_files) and an exercise given
-- as a file (lab_exercises.file_id), org files of purpose lab_file. The two
-- functions that delete files learn the new references: the class purge
-- (M3-T19c) takes a class's lab files with it, and the unreferenced-file
-- cleanup (M3-T19e) keeps a file a lab or an exercise still points to.
-- Spec: docs/specs/labs.md (Files). Additive.

-- +goose Up
CREATE TABLE lab_files (
  lab_id     uuid NOT NULL,
  file_id    uuid NOT NULL REFERENCES files (id),
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (lab_id, file_id),
  FOREIGN KEY (lab_id, class_id, org_id) REFERENCES labs (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX lab_files_file_idx ON lab_files (file_id);
SELECT app_enable_org_rls('lab_files');
GRANT SELECT, INSERT, DELETE ON lab_files TO kourassa_app;

ALTER TABLE lab_exercises ADD COLUMN file_id uuid REFERENCES files (id);
CREATE INDEX lab_exercises_file_idx ON lab_exercises (file_id) WHERE file_id IS NOT NULL;
GRANT UPDATE (file_id) ON lab_exercises TO kourassa_app;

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
    UNION SELECT r.file_id FROM roster_imports r WHERE r.class_id = p_class AND r.org_id = p_org AND r.file_id IS NOT NULL
    UNION SELECT lf.file_id FROM lab_files lf WHERE lf.class_id = p_class AND lf.org_id = p_org
    UNION SELECT le.file_id FROM lab_exercises le WHERE le.class_id = p_class AND le.org_id = p_org AND le.file_id IS NOT NULL) x;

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
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
  RETURNING true, f.object_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_unreferenced_file(p_file uuid, p_org uuid, p_before timestamptz)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_key text;
BEGIN
  SELECT f.object_key INTO v_key FROM files f
  WHERE f.id = p_file AND f.org_id = p_org AND f.created_at < least(p_before, now())
  FOR UPDATE;
  IF NOT FOUND
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

CREATE POLICY purge_class ON lab_files TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY purge_class ON lab_files;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_unreferenced_file(p_file uuid, p_org uuid, p_before timestamptz)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_key text;
BEGIN
  SELECT f.object_key INTO v_key FROM files f
  WHERE f.id = p_file AND f.org_id = p_org AND f.created_at < least(p_before, now())
  FOR UPDATE;
  IF NOT FOUND
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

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

DROP INDEX lab_exercises_file_idx;
ALTER TABLE lab_exercises DROP COLUMN file_id;
DROP TABLE lab_files;
