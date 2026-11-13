-- The purge of archived classes (M3-T19c). An archived class has purge_at a
-- year after its archiving (M1-T22). The sweeper task classes.purge_due:
--   1. 30 days before purge_at, prompts the class's owner to export it (an
--      email; purge_notice_at records it, emailed or not);
--   2. at purge_at, and never sooner than 30 days after that notice, deletes
--      the class and everything of it through app_purge_class, in one
--      transaction; the class's files (justifications, roster imports) leave
--      the bucket through files.delete_object jobs queued in it.
-- Unarchiving clears purge_at and the notice. Spec: docs/specs/classes.md
-- (Purge). Additive: a column, functions and policies; older binaries never
-- call them, and their archive query leaves the new column as it is.

-- +goose Up
ALTER TABLE classes ADD COLUMN purge_notice_at timestamptz;
GRANT UPDATE (purge_notice_at) ON classes TO kourassa_app;
-- The sweeper's look-ups: archived classes only.
CREATE INDEX classes_purge_idx ON classes (purge_at) WHERE archived_at IS NOT NULL;

-- Archived classes whose purge is 30 days away or less and whose owner was
-- not prompted yet for this archiving (a notice older than archived_at is
-- an earlier archiving's), ids and orgs only.
-- +goose StatementBegin
CREATE FUNCTION app_classes_due_purge_notice(p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id FROM classes c
  WHERE c.archived_at IS NOT NULL AND c.purge_at IS NOT NULL
    AND (c.purge_notice_at IS NULL OR c.purge_notice_at < c.archived_at)
    AND c.purge_at <= now() + interval '30 days'
  ORDER BY c.purge_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_classes_due_purge_notice(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_classes_due_purge_notice(integer) TO kourassa_app;

-- Archived classes due: purge_at passed, the owner prompted for this
-- archiving 30 days ago or more (ids and orgs only).
-- +goose StatementBegin
CREATE FUNCTION app_classes_due_purge(p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id FROM classes c
  WHERE c.archived_at IS NOT NULL AND c.purge_at <= now()
    AND c.purge_notice_at >= c.archived_at AND c.purge_notice_at <= now() - interval '30 days'
  ORDER BY c.purge_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_classes_due_purge(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_classes_due_purge(integer) TO kourassa_app;

-- app_purge_class deletes a due class and everything of it, in one
-- transaction. It returns one row (purged, NULL) and then a row (purged,
-- key) per file object it deleted (the caller queues files.delete_object
-- for each, in the same transaction); no row at all when the class is not
-- (or no longer) due: unarchived meanwhile, or already purged. The conditions are checked here, on the
-- database's clock, under the class's row lock.
--   - Kept: the course (the professor's), the students' accounts, the audit
--     log (ids and numbers only), the questions bank.
--   - Deleted: members, groups, notes, roster, attendance, justifications,
--     participation, quizzes and their attempts, the gradebook, the releases
--     of course sections, the class's stored events, and the files the class
--     held (justifications, roster imports) when nothing else points to them.
-- +goose StatementBegin
CREATE FUNCTION app_purge_class(p_class uuid, p_org uuid)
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
REVOKE ALL ON FUNCTION app_purge_class(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_class(uuid, uuid) TO kourassa_app;

-- The definers work as the table owner (FORCE RLS on these tables); like
-- purge_student (00031), these keep them working if the owner is ever a
-- plain role. They never apply to kourassa_app.
CREATE POLICY purge_class ON classes TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON absence_justifications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON participation_marks TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON attendance_records TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON attempts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON attempt_questions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON attempt_answers TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON grade_overrides TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON grades TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assessments TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assessment_items TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assessment_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON grade_categories TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON grade_publications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON roster_entries TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON roster_imports TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON attendance_sessions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON class_members TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON member_groups TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON member_notes TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON item_progress TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON class_groups TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON class_section_release TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON feedback FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY purge_class ON course_files FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY purge_class ON course_files;
DROP POLICY purge_class ON feedback;
DROP POLICY purge_class ON files;
DROP POLICY purge_class ON class_section_release;
DROP POLICY purge_class ON class_groups;
DROP POLICY purge_class ON item_progress;
DROP POLICY purge_class ON member_notes;
DROP POLICY purge_class ON member_groups;
DROP POLICY purge_class ON class_members;
DROP POLICY purge_class ON attendance_sessions;
DROP POLICY purge_class ON roster_imports;
DROP POLICY purge_class ON roster_entries;
DROP POLICY purge_class ON grade_publications;
DROP POLICY purge_class ON grade_categories;
DROP POLICY purge_class ON assessment_extensions;
DROP POLICY purge_class ON assessment_items;
DROP POLICY purge_class ON assessments;
DROP POLICY purge_class ON grades;
DROP POLICY purge_class ON grade_overrides;
DROP POLICY purge_class ON attempt_answers;
DROP POLICY purge_class ON attempt_questions;
DROP POLICY purge_class ON attempts;
DROP POLICY purge_class ON attendance_records;
DROP POLICY purge_class ON participation_marks;
DROP POLICY purge_class ON absence_justifications;
DROP POLICY purge_class ON classes;
DROP FUNCTION app_purge_class(uuid, uuid);
DROP FUNCTION app_classes_due_purge(integer);
DROP FUNCTION app_classes_due_purge_notice(integer);
DROP INDEX classes_purge_idx;
ALTER TABLE classes DROP COLUMN purge_notice_at;
