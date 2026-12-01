-- Shown names in Arabic (N-T02s, docs/plans/NAMES.md decisions 5 and 6).
-- The org's student look-ups in the Arabic interface: SearchOrgActiveStudentsAr and
-- SearchOrgActiveStudentsForPhdAr sort by the shown name, which in Arabic is
-- app_name(display_name, display_name_ar) = coalesce(display_name_ar,
-- display_name). app_name reads app.locale and cannot be indexed; this
-- expression can. Same partial WHERE as accounts_org_active_students_idx
-- (00139), which keeps serving the French order.

-- +goose Up
CREATE INDEX accounts_org_active_students_ar_idx
  ON accounts (org_id, lower(coalesce(display_name_ar, display_name)), id)
  WHERE org_id IS NOT NULL AND kind = 'student' AND status = 'active';

-- The join and signup pages show the class teacher in the visitor's language
-- (decision 5). The body of 00153; only the name column changes.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_class_by_join_code(p_code text)
RETURNS TABLE (class_id uuid, org_id uuid, class_title text, org_name text, professor_name text,
               org_logo_file_id uuid, org_banner_file_id uuid, class_banner_file_id uuid,
               course_owner_id uuid, course_banner_file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, c.title, o.name, app_name(a.display_name, a.display_name_ar),
         o.logo_file_id, o.banner_file_id, c.banner_file_id, co.owner_id, co.banner_file_id
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN accounts a ON a.id = c.owner_id
  JOIN courses co ON co.id = c.course_id
  WHERE c.join_code = upper(p_code) AND c.join_enabled AND c.archived_at IS NULL AND o.archived_at IS NULL
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_class_by_join_code(p_code text)
RETURNS TABLE (class_id uuid, org_id uuid, class_title text, org_name text, professor_name text,
               org_logo_file_id uuid, org_banner_file_id uuid, class_banner_file_id uuid,
               course_owner_id uuid, course_banner_file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, c.title, o.name, a.display_name,
         o.logo_file_id, o.banner_file_id, c.banner_file_id, co.owner_id, co.banner_file_id
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN accounts a ON a.id = c.owner_id
  JOIN courses co ON co.id = c.course_id
  WHERE c.join_code = upper(p_code) AND c.join_enabled AND c.archived_at IS NULL AND o.archived_at IS NULL
$$;
-- +goose StatementEnd

DROP INDEX accounts_org_active_students_ar_idx;
