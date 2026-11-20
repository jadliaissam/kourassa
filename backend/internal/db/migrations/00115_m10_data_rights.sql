-- M10 data rights (M10-T08a). Spec: docs/specs/data-rights.md ("M10
-- (M10-T08a)").
--
-- The student's export gains her item progress: the course items she marked
-- done in her classes (M2), which since M10-T06 open a section released
-- "after an item". Course items are the professor's (owner RLS): a student's
-- scope cannot read their titles, so a definer reads them, for the
-- transaction's own account only (as app_export_rubrics, 00081), through the
-- lookup policies the release definers already use (00108: item_progress and
-- course_items; classes and class_members: check_in_lookup and
-- course_file_lookup). Ids never leave it: the class's current title, the
-- item's current title, when marked done.
--
-- Nothing else changes. The audit (data-rights.md "M10") found the purges
-- already right for M10's data: a drawn question (attempt_questions.pool_id)
-- and the answers of the new kinds stay with the "former" member like every
-- answer; item progress stays with the "former" member like the attempts;
-- draws and their candidates go with the class (cascade from assessments,
-- the purge_class policies of 00103); course_collaborators are professors'
-- rows that no student or class purge reaches (NO ACTION, proven by
-- TestStudentPurgeCoversEveryAccountReference).
-- Additive: one new function; the down migration drops it.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_export_item_progress(p_org uuid, p_account uuid, p_limit integer)
RETURNS TABLE (class_title text, item_title text, done_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.title, i.title, p.done_at
  FROM class_members m
  JOIN item_progress p ON p.member_id = m.id AND p.class_id = m.class_id AND p.org_id = m.org_id
  JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
  JOIN course_items i ON i.id = p.item_id AND i.course_id = c.course_id
  WHERE m.org_id = p_org AND m.account_id = p_account AND p_account = app_account_id()
  ORDER BY p.done_at, c.id, i.id
  LIMIT least(greatest(p_limit, 0), 10001)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_export_item_progress(uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_export_item_progress(uuid, uuid, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_export_item_progress(uuid, uuid, integer);
