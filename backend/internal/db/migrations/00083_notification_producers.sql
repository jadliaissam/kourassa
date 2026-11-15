-- The remaining student notifications (M7-T01c). Spec:
-- docs/specs/notifications.md.
--
-- labs.opened_notified_at: when the lab's "lab.opened" notification went to
-- the students (NULL: not yet). A lab is told once, when its students first
-- see it: opened by hand (a normal lab with no opening date or one past, a
-- live lab whose session is open), its opening date coming (the sweeper,
-- labs.announce_openings), or its session opening (attendance). The labs
-- already seen before this migration count as told (no burst of old news).
--
-- app_due_lab_openings: the sweeper's look-up across orgs (ids only).
-- app_release_notice: a released section's labels and whether the class's
-- students see it now (the sweeper runs with no account: course_sections
-- has owner RLS).
-- Additive.

-- +goose Up
ALTER TABLE labs ADD COLUMN opened_notified_at timestamptz;
GRANT UPDATE (opened_notified_at) ON labs TO kourassa_app;
UPDATE labs l SET opened_notified_at = now()
WHERE l.state <> 'draft'
  AND NOT (l.state = 'open' AND (
    (l.kind = 'normal' AND l.opens_at > now())
    OR (l.kind = 'live' AND EXISTS (
      SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = l.org_id AND s.status = 'planned'))));
CREATE INDEX labs_opening_idx ON labs (opens_at) WHERE state = 'open' AND kind = 'normal' AND opened_notified_at IS NULL AND opens_at IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION app_due_lab_openings(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT l.id, l.org_id, l.class_id FROM labs l
  WHERE l.state = 'open' AND l.kind = 'normal' AND l.opened_notified_at IS NULL AND l.opens_at IS NOT NULL
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND l.opens_at <= least(p_now, now() + interval '1 minute')
  ORDER BY l.opens_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_lab_openings(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_lab_openings(timestamptz, integer) TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_release_notice(p_class uuid, p_org uuid, p_section uuid, p_now timestamptz)
RETURNS TABLE (class_title text, section_title text, visible boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.title, s.title, app_section_visible(c.id, c.org_id, s.id, p_now)
  FROM classes c
  JOIN course_sections s ON s.id = p_section AND s.course_id = c.course_id
  WHERE c.id = p_class AND c.org_id = p_org
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_release_notice(uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_release_notice(uuid, uuid, uuid, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_release_notice(uuid, uuid, uuid, timestamptz);
DROP FUNCTION app_due_lab_openings(timestamptz, integer);
DROP INDEX labs_opening_idx;
REVOKE UPDATE (opened_notified_at) ON labs FROM kourassa_app;
ALTER TABLE labs DROP COLUMN opened_notified_at;
