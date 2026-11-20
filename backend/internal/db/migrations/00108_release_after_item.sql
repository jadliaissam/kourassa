-- Progress-prerequisite release (M10-T06a): a section or chapter of a class's
-- course may open per student, once that student has marked one chosen item
-- (of an earlier section, checked by the API) done, optionally not before a
-- date too (opens_at). app_section_visible stays the one rule: it gains a
-- member argument; the four-argument form is the class-wide answer (member
-- NULL), where an after_item section is never visible. The prerequisite's
-- own section must be released to the whole class (visible or scheduled, its
-- parent too): the rule checks it at read time with the class-wide answer, so
-- a stale done mark never opens anything and the rule never recurses deeper.
-- Deleting the prerequisite item (or its section) deletes the release row:
-- the section goes back to hidden (no row = hidden). Spec:
-- docs/specs/materials.md ("After an item").

-- +goose Up
ALTER TABLE class_section_release
  ADD COLUMN prerequisite_item_id uuid REFERENCES course_items (id) ON DELETE CASCADE;
ALTER TABLE class_section_release DROP CONSTRAINT class_section_release_mode_check;
ALTER TABLE class_section_release DROP CONSTRAINT class_section_release_check;
ALTER TABLE class_section_release
  ADD CONSTRAINT class_section_release_mode_check CHECK (mode IN ('visible', 'scheduled', 'after_item')),
  ADD CONSTRAINT class_section_release_check CHECK (
    (mode = 'visible' AND opens_at IS NULL)
    OR (mode = 'scheduled' AND opens_at IS NOT NULL)
    OR mode = 'after_item'),
  ADD CONSTRAINT class_section_release_prerequisite_check CHECK ((mode = 'after_item') = (prerequisite_item_id IS NOT NULL));
CREATE INDEX class_section_release_prerequisite_idx ON class_section_release (prerequisite_item_id) WHERE prerequisite_item_id IS NOT NULL;
CREATE INDEX class_section_release_after_due_idx ON class_section_release (opens_at) WHERE mode = 'after_item' AND released_at IS NULL AND opens_at IS NOT NULL;
GRANT UPDATE (prerequisite_item_id) ON class_section_release TO kourassa_app;

-- The definers read a student's done marks as the table owner (FORCE RLS),
-- as release_lookup (00040) does for the release rows.
CREATE POLICY release_lookup ON item_progress FOR SELECT TO CURRENT_USER USING (true);

-- Whether a section (or chapter) of the class's course is visible at p_now
-- to the class member p_member (NULL: to the whole class). Each of the
-- section and, for a chapter, its parent must be open: visible; scheduled and
-- its date passed; or after_item for a member who marked the prerequisite
-- done, its date (if any) passed, and the prerequisite's section visible to
-- the whole class (the class-wide answer, which never looks at progress).
-- +goose StatementBegin
CREATE FUNCTION app_section_visible(p_class uuid, p_org uuid, p_section uuid, p_now timestamptz, p_member uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM course_sections s
    JOIN classes c ON c.id = p_class AND c.org_id = p_org AND c.course_id = s.course_id
    WHERE s.id = p_section
      AND NOT EXISTS (
        SELECT 1 FROM unnest(ARRAY[s.id, s.parent_id]) AS x (id)
        WHERE x.id IS NOT NULL AND NOT EXISTS (
          SELECT 1 FROM class_section_release r
          WHERE r.class_id = c.id AND r.org_id = c.org_id AND r.section_id = x.id
            AND (r.mode = 'visible'
              OR (r.mode = 'scheduled' AND r.opens_at <= p_now)
              OR (r.mode = 'after_item' AND p_member IS NOT NULL
                AND (r.opens_at IS NULL OR r.opens_at <= p_now)
                AND EXISTS (
                  SELECT 1 FROM item_progress p
                  WHERE p.member_id = p_member AND p.class_id = c.id AND p.org_id = c.org_id
                    AND p.item_id = r.prerequisite_item_id)
                AND EXISTS (
                  SELECT 1 FROM course_items i
                  WHERE i.id = r.prerequisite_item_id AND i.course_id = c.course_id
                    -- The class-wide answer (00040's signature, redefined
                    -- below to call this one with no member): one level.
                    AND app_section_visible(c.id, c.org_id, i.section_id, p_now)))))))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz, uuid) TO kourassa_app;

-- The class-wide answer: the same rule for no member (after_item closed).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_section_visible(p_class uuid, p_org uuid, p_section uuid, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT app_section_visible(p_class, p_org, p_section, p_now, NULL::uuid)
$$;
-- +goose StatementEnd

-- The student reader (00041): the rule for the reading member.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_materials(p_class uuid, p_org uuid, p_account uuid, p_now timestamptz)
RETURNS TABLE (section_id uuid, parent_id uuid, section_title text, section_position integer, depth smallint,
               item_id uuid, kind text, item_title text, url text, file_id uuid, file_name text, file_mime text, file_size bigint, item_position integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.parent_id, s.title, s.position, s.depth,
         i.id, i.kind, i.title, i.url, i.file_id, f.name, f.mime, f.size, i.position
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_sections s ON s.course_id = c.course_id
  LEFT JOIN course_items i ON i.section_id = s.id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now, m.id)
  ORDER BY s.depth, s.position, s.id, i.position, i.id
  LIMIT 20000
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_item(p_class uuid, p_org uuid, p_account uuid, p_item uuid, p_now timestamptz)
RETURNS TABLE (item_id uuid, section_id uuid, section_title text, kind text, title text, body_md text, url text,
               file_id uuid, file_name text, file_mime text, file_size bigint, member_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, s.id, s.title, i.kind, i.title, i.body_md, i.url, i.file_id, f.name, f.mime, f.size, m.id
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_items i ON i.course_id = c.course_id AND i.id = p_item
  JOIN course_sections s ON s.id = i.section_id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now, m.id)
$$;
-- +goose StatementEnd

-- 00080's body, the released-item branch evaluated for the reading member.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      JOIN courses co ON co.id = c.course_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active'
        AND (position('/app/files/' || f.id::text IN co.syllabus_md) > 0
          OR EXISTS (
            SELECT 1 FROM course_items i
            WHERE i.course_id = c.course_id
              AND (i.file_id = f.id OR (i.kind = 'page' AND position('/app/files/' || f.id::text IN i.body_md) > 0))
              AND app_section_visible(c.id, c.org_id, i.section_id, now(), m.id))
          -- M3-T07: an image of a question's prompt, while the student is
          -- taking an attempt (in progress, before its deadline) of a quiz
          -- of this class that holds the question.
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state = 'in_progress' AND t.deadline_at > now()
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0)
          -- M5-T06: and while the quiz's review is open, through a submitted
          -- attempt of the student holding the question.
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state IN ('submitted', 'scored', 'grading')
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0
              AND app_quiz_review_open(t.assessment_id, t.org_id, now()))))
$$;
-- +goose StatementEnd

-- The sweeper's batch for after_item releases with a "not before" date that
-- passed and has not been stamped (released_at): the students who already
-- marked the prerequisite done get their content.released then (ids only).
-- +goose StatementBegin
CREATE FUNCTION app_due_after_item_releases(p_now timestamptz, p_limit integer)
RETURNS TABLE (class_id uuid, org_id uuid, section_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT r.class_id, r.org_id, r.section_id FROM class_section_release r
  WHERE r.mode = 'after_item' AND r.released_at IS NULL AND r.opens_at IS NOT NULL
    AND r.opens_at <= least(p_now, now() + interval '1 minute')
  ORDER BY r.opens_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_after_item_releases(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_after_item_releases(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_after_item_releases(timestamptz, integer);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      JOIN courses co ON co.id = c.course_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active'
        AND (position('/app/files/' || f.id::text IN co.syllabus_md) > 0
          OR EXISTS (
            SELECT 1 FROM course_items i
            WHERE i.course_id = c.course_id
              AND (i.file_id = f.id OR (i.kind = 'page' AND position('/app/files/' || f.id::text IN i.body_md) > 0))
              AND app_section_visible(c.id, c.org_id, i.section_id, now()))
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state = 'in_progress' AND t.deadline_at > now()
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0)
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state IN ('submitted', 'scored', 'grading')
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0
              AND app_quiz_review_open(t.assessment_id, t.org_id, now()))))
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_item(p_class uuid, p_org uuid, p_account uuid, p_item uuid, p_now timestamptz)
RETURNS TABLE (item_id uuid, section_id uuid, section_title text, kind text, title text, body_md text, url text,
               file_id uuid, file_name text, file_mime text, file_size bigint, member_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, s.id, s.title, i.kind, i.title, i.body_md, i.url, i.file_id, f.name, f.mime, f.size, m.id
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_items i ON i.course_id = c.course_id AND i.id = p_item
  JOIN course_sections s ON s.id = i.section_id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now)
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_materials(p_class uuid, p_org uuid, p_account uuid, p_now timestamptz)
RETURNS TABLE (section_id uuid, parent_id uuid, section_title text, section_position integer, depth smallint,
               item_id uuid, kind text, item_title text, url text, file_id uuid, file_name text, file_mime text, file_size bigint, item_position integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.parent_id, s.title, s.position, s.depth,
         i.id, i.kind, i.title, i.url, i.file_id, f.name, f.mime, f.size, i.position
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_sections s ON s.course_id = c.course_id
  LEFT JOIN course_items i ON i.section_id = s.id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now)
  ORDER BY s.depth, s.position, s.id, i.position, i.id
  LIMIT 20000
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_section_visible(p_class uuid, p_org uuid, p_section uuid, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM course_sections s
    JOIN classes c ON c.id = p_class AND c.org_id = p_org AND c.course_id = s.course_id
    JOIN class_section_release r ON r.class_id = c.id AND r.org_id = c.org_id AND r.section_id = s.id
                                AND (r.mode = 'visible' OR r.opens_at <= p_now)
    WHERE s.id = p_section
      AND (s.parent_id IS NULL OR EXISTS (
        SELECT 1 FROM class_section_release rp
        WHERE rp.class_id = c.id AND rp.org_id = c.org_id AND rp.section_id = s.parent_id
          AND (rp.mode = 'visible' OR rp.opens_at <= p_now))))
$$;
-- +goose StatementEnd
DROP FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz, uuid);
DROP POLICY release_lookup ON item_progress;
DELETE FROM class_section_release WHERE mode = 'after_item';
DROP INDEX class_section_release_after_due_idx;
DROP INDEX class_section_release_prerequisite_idx;
ALTER TABLE class_section_release DROP CONSTRAINT class_section_release_prerequisite_check;
ALTER TABLE class_section_release DROP CONSTRAINT class_section_release_check;
ALTER TABLE class_section_release DROP CONSTRAINT class_section_release_mode_check;
ALTER TABLE class_section_release
  ADD CONSTRAINT class_section_release_mode_check CHECK (mode IN ('visible', 'scheduled')),
  ADD CONSTRAINT class_section_release_check CHECK ((mode = 'scheduled') = (opens_at IS NOT NULL));
ALTER TABLE class_section_release DROP COLUMN prerequisite_item_id;
