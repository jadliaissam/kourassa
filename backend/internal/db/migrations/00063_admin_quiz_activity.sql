-- The admin home's quiz counters (M3-T21): quizzes open now, quiz attempts
-- started this week, grade publications this week, across orgs. Numbers
-- only, through one SECURITY DEFINER function, like app_admin_activity
-- (00033): the platform admin's scope reads no org's rows. Spec:
-- docs/specs/admin-home.md. Additive.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_admin_quiz_activity(p_since timestamptz)
RETURNS TABLE (quizzes_open bigint, attempts_week bigint, publications_week bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT
    (SELECT count(*) FROM assessments a JOIN orgs o ON o.id = a.org_id
      WHERE a.kind = 'quiz' AND a.state IN ('scheduled', 'open') AND a.opens_at <= now() AND a.closes_at > now()
        AND o.archived_at IS NULL),
    (SELECT count(*) FROM attempts t WHERE t.started_at >= p_since),
    (SELECT count(*) FROM grade_publications p WHERE p.created_at >= p_since)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_admin_quiz_activity(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_admin_quiz_activity(timestamptz) TO kourassa_app;

-- The definer works as the table owner (FORCE RLS on these tables); the
-- purge_class policies (00061) already let it read assessments, attempts
-- and grade_publications.

-- +goose Down
DROP FUNCTION app_admin_quiz_activity(timestamptz);
