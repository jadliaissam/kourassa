-- Course sharing with named professors (M10-T04a, decision 10). The owner of
-- a course shares it with a professor who belongs to an org the owner also
-- belongs to, with one role:
--   read  the course, its outline and items, its bank, its files;
--   copy  the same here (copying into one's own courses is M10-T04b);
--   edit  also changes the syllabus, the outline, the items and the bank.
-- Nobody but the owner deletes the course (no one can), changes its title,
-- description or language, or changes who it is shared with. Classes and
-- quizzes stay their owner's: a co-editor's change to a question reaches only
-- attempts started later (the attempt's snapshot).
--
-- Access is live: every policy below asks app_shared_courses(), which reads
-- the share row and requires that the collaborator and the owner both hold an
-- active membership in one org that is not archived, and that both accounts
-- are active. Removing the share, a membership or an org's use ends the access
-- in the next statement. The owner's own policies (owner_isolation) are
-- unchanged; these are extra permissive policies, so they only ever widen the
-- collaborator's reach to the shared courses' rows. Spec: docs/specs/courses.md
-- ("Sharing (M10-T04a)"), docs/specs/db-tenancy.md.

-- +goose Up
CREATE TABLE course_collaborators (
  course_id    uuid NOT NULL,
  -- The course's owner, so the owner's RLS needs no join (and the share
  -- follows the course: (course_id, owner_id) references it).
  owner_id     uuid NOT NULL,
  professor_id uuid NOT NULL REFERENCES accounts (id),
  role         text NOT NULL CHECK (role IN ('read', 'copy', 'edit')),
  created_by   uuid NOT NULL REFERENCES accounts (id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (course_id, professor_id),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id),
  CHECK (professor_id <> owner_id)
);
-- "Shared with me", and the policies' look-up by the collaborator.
CREATE INDEX course_collaborators_professor_idx ON course_collaborators (professor_id, course_id);

ALTER TABLE course_collaborators ENABLE ROW LEVEL SECURITY;
ALTER TABLE course_collaborators FORCE ROW LEVEL SECURITY;
-- The owner reads and writes the shares of their courses; a collaborator
-- reads their own share rows (their role), nothing else.
CREATE POLICY owner_isolation ON course_collaborators TO kourassa_app
  USING (owner_id = app_account_id()) WITH CHECK (owner_id = app_account_id());
CREATE POLICY collaborator_read ON course_collaborators FOR SELECT TO kourassa_app
  USING (professor_id = app_account_id());
GRANT SELECT, INSERT, DELETE ON course_collaborators TO kourassa_app;
GRANT UPDATE (role, updated_at) ON course_collaborators TO kourassa_app;

-- Whether two professors hold an active membership in one org that is not
-- archived (both accounts active). Internal: only the definers below call it
-- (no EXECUTE for kourassa_app, so a request cannot ask it about any pair).
-- +goose StatementBegin
CREATE FUNCTION app_professors_share_org(p_a uuid, p_b uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM org_memberships ma
    JOIN org_memberships mb ON mb.org_id = ma.org_id AND mb.professor_id = p_b AND mb.status = 'active'
    JOIN orgs o ON o.id = ma.org_id AND o.archived_at IS NULL
    JOIN accounts aa ON aa.id = p_a AND aa.kind = 'professor' AND aa.status = 'active'
    JOIN accounts ab ON ab.id = p_b AND ab.kind = 'professor' AND ab.status = 'active'
    WHERE ma.professor_id = p_a AND ma.status = 'active')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_professors_share_org(uuid, uuid) FROM PUBLIC;

-- The courses shared with the transaction's account (app_account_id(), a
-- professor scope), every role, or edit only when p_edit. The policies ask it
-- through an uncorrelated sub-select, so it runs once per statement.
-- +goose StatementBegin
CREATE FUNCTION app_shared_courses(p_edit boolean)
RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT cc.course_id FROM course_collaborators cc
  WHERE cc.professor_id = app_account_id() AND app_role() = 'professor'
    AND (NOT p_edit OR cc.role = 'edit')
    AND app_professors_share_org(cc.owner_id, cc.professor_id)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_shared_courses(boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_shared_courses(boolean) TO kourassa_app;

-- Whether p_professor is a colleague of the transaction's account: another
-- professor who shares an active org with them (sharing a course, the list's
-- "suspended" mark).
-- +goose StatementBegin
CREATE FUNCTION app_colleague(p_professor uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT app_role() = 'professor' AND p_professor <> app_account_id()
    AND app_professors_share_org(app_account_id(), p_professor)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_colleague(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_colleague(uuid) TO kourassa_app;

-- The colleague with this email (no row otherwise): a professor of an org the
-- transaction's account belongs to. Anyone else, an unknown address, a
-- student and the caller themselves give the same empty answer, so the share
-- form cannot tell whether an address has an account in another org.
-- +goose StatementBegin
CREATE FUNCTION app_find_colleague(p_email text)
RETURNS TABLE (id uuid, display_name text, email text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.display_name, a.email FROM accounts a
  WHERE a.org_id IS NULL AND a.kind = 'professor' AND lower(a.email) = lower(p_email)
    AND app_colleague(a.id)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_find_colleague(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_find_colleague(text) TO kourassa_app;

-- The classes reading a course its editor changed (content.updated, as
-- app_course_class_ids does for the owner, 00043): IDs only, and only for an
-- edit collaborator of the course.
-- +goose StatementBegin
CREATE FUNCTION app_shared_course_class_ids(p_course uuid)
RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id FROM classes c
  JOIN courses co ON co.id = c.course_id AND co.owner_id = c.owner_id
  WHERE c.course_id = p_course AND p_course IN (SELECT app_shared_courses(true))
  ORDER BY c.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_shared_course_class_ids(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_shared_course_class_ids(uuid) TO kourassa_app;

-- The definers read these as the table owner (FORCE RLS); like the other
-- *_lookup policies, these keep them working if the owner is ever a plain
-- role (accounts, org_memberships, classes and courses already have one).
CREATE POLICY share_lookup ON course_collaborators FOR SELECT TO CURRENT_USER USING (true);

-- The collaborators' policies. Reads: every role. Writes: edit only, and only
-- what the content needs (the course row for its lock and the syllabus; the
-- column grants are unchanged, and the API keeps the title, description and
-- language the owner's). A share never reaches classes, quizzes, attempts,
-- rubrics or AI drafts: they keep their own policies.
CREATE POLICY collaborator_read ON courses FOR SELECT TO kourassa_app
  USING (id IN (SELECT app_shared_courses(false)));
CREATE POLICY collaborator_edit ON courses FOR UPDATE TO kourassa_app
  USING (id IN (SELECT app_shared_courses(true))) WITH CHECK (id IN (SELECT app_shared_courses(true)));

CREATE POLICY collaborator_read ON course_sections FOR SELECT TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(false)));
CREATE POLICY collaborator_insert ON course_sections FOR INSERT TO kourassa_app
  WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_update ON course_sections FOR UPDATE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true))) WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_delete ON course_sections FOR DELETE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true)));

CREATE POLICY collaborator_read ON course_items FOR SELECT TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(false)));
CREATE POLICY collaborator_insert ON course_items FOR INSERT TO kourassa_app
  WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_update ON course_items FOR UPDATE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true))) WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_delete ON course_items FOR DELETE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true)));

CREATE POLICY collaborator_read ON questions FOR SELECT TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(false)));
CREATE POLICY collaborator_insert ON questions FOR INSERT TO kourassa_app
  WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_update ON questions FOR UPDATE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true))) WITH CHECK (course_id IN (SELECT app_shared_courses(true)));
CREATE POLICY collaborator_delete ON questions FOR DELETE TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(true)));

-- Files: read only (uploads, links and their release stay the owner's; an
-- editor's change that leaves a file unused is released by the hourly
-- cleanup, courses.clean_orphan_files).
CREATE POLICY collaborator_read ON course_files FOR SELECT TO kourassa_app
  USING (course_id IN (SELECT app_shared_courses(false)));
CREATE POLICY collaborator_read ON files FOR SELECT TO kourassa_app
  USING (org_id IS NULL AND purpose = 'course_file'
    AND id IN (SELECT cf.file_id FROM course_files cf WHERE cf.course_id IN (SELECT app_shared_courses(false))));

-- +goose Down
DROP POLICY collaborator_read ON files;
DROP POLICY collaborator_read ON course_files;
DROP POLICY collaborator_delete ON questions;
DROP POLICY collaborator_update ON questions;
DROP POLICY collaborator_insert ON questions;
DROP POLICY collaborator_read ON questions;
DROP POLICY collaborator_delete ON course_items;
DROP POLICY collaborator_update ON course_items;
DROP POLICY collaborator_insert ON course_items;
DROP POLICY collaborator_read ON course_items;
DROP POLICY collaborator_delete ON course_sections;
DROP POLICY collaborator_update ON course_sections;
DROP POLICY collaborator_insert ON course_sections;
DROP POLICY collaborator_read ON course_sections;
DROP POLICY collaborator_edit ON courses;
DROP POLICY collaborator_read ON courses;
DROP FUNCTION app_shared_course_class_ids(uuid);
DROP FUNCTION app_find_colleague(text);
DROP FUNCTION app_colleague(uuid);
DROP FUNCTION app_shared_courses(boolean);
DROP FUNCTION app_professors_share_org(uuid, uuid);
DROP TABLE course_collaborators;
