-- The gradebook's rules of UX11-T01s (docs/specs/gradebook.md, "Excluded
-- from the averages" and "Manual columns, automatically").
--
-- assessments.excluded_from_average: the professor leaves a column out of
-- the averages and the final; its cells are still shown. A constant default:
-- no table rewrite.
--
-- assessments.grades_auto_at: when the automatic release checks a draft
-- manual column of a class in auto mode. Set by the writes that may complete
-- the column (to now + 10 minutes, so a grade is never sent while it is
-- typed), cleared by the check, a publication or a withdrawal. Null for
-- every existing row: nothing is published by this migration.
--
-- app_due_grade_publications (00058) now also returns the classes in auto
-- mode with an armed column due. Same signature, same grants.

-- +goose Up
ALTER TABLE assessments ADD COLUMN excluded_from_average boolean NOT NULL DEFAULT false;
ALTER TABLE assessments ADD COLUMN grades_auto_at timestamptz;
GRANT UPDATE (excluded_from_average, grades_auto_at) ON assessments TO kourassa_app;
-- The sweeper's index on grades_auto_at is 00163 (built concurrently).

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_due_grade_publications(p_now timestamptz, p_limit integer)
RETURNS TABLE (org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT d.org_id, d.class_id FROM (
    SELECT c.org_id, c.id AS class_id
    FROM assessments a
    JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id AND c.grade_release = 'auto' AND c.archived_at IS NULL
    WHERE a.kind = 'quiz' AND a.state <> 'draft' AND a.grades_published_at IS NULL AND NOT a.grades_withheld
      -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
      AND (a.state = 'closed' OR a.closes_at <= least(p_now, now() + interval '1 minute'))
      AND NOT EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state <> 'scored')
      -- A student with extra time may still start until the close plus their extension.
      AND NOT EXISTS (SELECT 1 FROM assessment_extensions e WHERE e.assessment_id = a.id AND e.org_id = a.org_id AND a.state <> 'closed'
                      AND a.closes_at + e.extension_s * interval '1 second' > least(p_now, now() + interval '1 minute'))
    UNION
    -- A draft manual column armed for its check (UX11-T01s).
    SELECT c.org_id, c.id
    FROM assessments a
    JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id AND c.grade_release = 'auto' AND c.archived_at IS NULL
    WHERE a.grades_auto_at <= least(p_now, now() + interval '1 minute')
      AND a.kind = 'manual' AND a.grades_published_at IS NULL AND NOT a.grades_withheld
  ) d
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_due_grade_publications(p_now timestamptz, p_limit integer)
RETURNS TABLE (org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT c.org_id, c.id
  FROM assessments a
  JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id AND c.grade_release = 'auto' AND c.archived_at IS NULL
  WHERE a.kind = 'quiz' AND a.state <> 'draft' AND a.grades_published_at IS NULL AND NOT a.grades_withheld
    AND (a.state = 'closed' OR a.closes_at <= least(p_now, now() + interval '1 minute'))
    AND NOT EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state <> 'scored')
    AND NOT EXISTS (SELECT 1 FROM assessment_extensions e WHERE e.assessment_id = a.id AND e.org_id = a.org_id AND a.state <> 'closed'
                    AND a.closes_at + e.extension_s * interval '1 second' > least(p_now, now() + interval '1 minute'))
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
ALTER TABLE assessments DROP COLUMN grades_auto_at;
ALTER TABLE assessments DROP COLUMN excluded_from_average;
