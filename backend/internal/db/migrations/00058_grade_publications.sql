-- Publishing grades (M3-T16). A gradebook column's grades are a draft until
-- they are published: assessments.grades_published_at says when they were.
-- Students see nothing of a column before (docs/specs/gradebook.md,
-- Publishing). grade_publications keeps each publish action: who (null: the
-- automatic release of a class in auto mode), which columns, how many
-- students were told. Org-scoped like the class (org RLS). A withdrawal is
-- in the audit log only.

-- +goose Up
ALTER TABLE assessments ADD COLUMN grades_published_at timestamptz;
-- A professor may withdraw a publication at any time (owner, 2026-11-12):
-- the column is a draft again, and the automatic release leaves it alone
-- until the professor publishes it again.
ALTER TABLE assessments ADD COLUMN grades_withheld boolean NOT NULL DEFAULT false;
GRANT UPDATE (grades_published_at, grades_withheld) ON assessments TO kourassa_app;
-- Until now a class in auto mode showed a quiz's score as soon as it existed
-- (M3-T09): what students already see stays visible. A quiz already closed
-- in such a class is published here too, silently: otherwise the first
-- automatic release would email whole classes about old quizzes.
UPDATE assessments a SET grades_published_at = now()
FROM classes c
WHERE c.id = a.class_id AND c.org_id = a.org_id AND c.grade_release = 'auto' AND a.kind = 'quiz' AND a.state <> 'draft'
  AND (a.state = 'closed' OR a.closes_at <= now()
       OR EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state = 'scored'));
-- The automatic release's look-up: closed quizzes not published yet.
CREATE INDEX assessments_unpublished_idx ON assessments (closes_at) WHERE kind = 'quiz' AND state <> 'draft' AND grades_published_at IS NULL AND NOT grades_withheld;

CREATE TABLE grade_publications (
  id             uuid PRIMARY KEY,
  org_id         uuid NOT NULL,
  class_id       uuid NOT NULL,
  assessment_ids uuid[] NOT NULL CHECK (cardinality(assessment_ids) BETWEEN 1 AND 600),
  -- Null: the automatic release.
  published_by   uuid REFERENCES accounts (id),
  -- The students told (an event each; an email each when the org sends them).
  students       integer NOT NULL CHECK (students >= 0),
  emails         integer NOT NULL CHECK (emails >= 0),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id)
);
CREATE INDEX grade_publications_class_idx ON grade_publications (class_id, created_at DESC);
SELECT app_enable_org_rls('grade_publications');
-- A record: written once.
GRANT SELECT, INSERT ON grade_publications TO kourassa_app;

-- The sweeper's look-up across orgs (ids only): the classes in auto mode
-- with a quiz to release: closed, every extension over, every attempt
-- scored, not published.
-- +goose StatementBegin
CREATE FUNCTION app_due_grade_publications(p_now timestamptz, p_limit integer)
RETURNS TABLE (org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT c.org_id, c.id
  FROM assessments a
  JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id AND c.grade_release = 'auto' AND c.archived_at IS NULL
  WHERE a.kind = 'quiz' AND a.state <> 'draft' AND a.grades_published_at IS NULL AND NOT a.grades_withheld
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND (a.state = 'closed' OR a.closes_at <= least(p_now, now() + interval '1 minute'))
    AND NOT EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state <> 'scored')
    -- A student with extra time may still start until the close plus their extension.
    AND NOT EXISTS (SELECT 1 FROM assessment_extensions e WHERE e.assessment_id = a.id AND e.org_id = a.org_id AND a.state <> 'closed'
                    AND a.closes_at + e.extension_s * interval '1 second' > least(p_now, now() + interval '1 minute'))
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_grade_publications(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_grade_publications(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_grade_publications(timestamptz, integer);
DROP TABLE grade_publications;
DROP INDEX assessments_unpublished_idx;
ALTER TABLE assessments DROP COLUMN grades_withheld;
ALTER TABLE assessments DROP COLUMN grades_published_at;
