-- Tenancy foundation: the request role, the scope accessors and the RLS
-- helpers every later migration uses. See docs/specs/db-tenancy.md.
--
-- Migrations run as the connecting user (the schema owner; the Postgres
-- superuser in production), which bypasses RLS. Request transactions switch to
-- kourassa_app (db.InTx), which is subject to every policy.

-- +goose Up

-- Roles are cluster-wide: the role may already exist (another database in the
-- same cluster, e.g. per-test databases, or a concurrent migration there).
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'kourassa_app') THEN
    CREATE ROLE kourassa_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
  END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
  NULL; -- created concurrently by another migration in this cluster
END
$$;
-- +goose StatementEnd

-- SET ROLE needs membership unless the migrating user is a superuser (it is in
-- production; this keeps a non-superuser owner working too).
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT pg_has_role(current_user, 'kourassa_app', 'MEMBER') THEN
    EXECUTE format('GRANT kourassa_app TO %I', current_user);
  END IF;
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO kourassa_app;

-- Scope accessors. db.InTx sets the settings with set_config(..., true)
-- (transaction-local). Unset or empty means NULL, and NULL never equals a
-- column, so a transaction without a scope sees no tenant rows.
CREATE FUNCTION app_org_id() RETURNS uuid
  LANGUAGE sql STABLE PARALLEL SAFE
  RETURN nullif(current_setting('app.org_id', true), '')::uuid;

CREATE FUNCTION app_account_id() RETURNS uuid
  LANGUAGE sql STABLE PARALLEL SAFE
  RETURN nullif(current_setting('app.account_id', true), '')::uuid;

CREATE FUNCTION app_role() RETURNS text
  LANGUAGE sql STABLE PARALLEL SAFE
  RETURN nullif(current_setting('app.role', true), '');

-- app_enable_org_rls(tbl): the standard policy for an org-scoped table (one
-- with an org_id column): the request role sees and writes only rows of the
-- transaction's org. FORCE also subjects a non-superuser owner to RLS.
--   SELECT app_enable_org_rls('classes');
-- +goose StatementBegin
CREATE FUNCTION app_enable_org_rls(tbl regclass) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
  EXECUTE format(
    'CREATE POLICY org_isolation ON %s TO kourassa_app '
    'USING (org_id = app_org_id()) WITH CHECK (org_id = app_org_id())', tbl);
END
$$;
-- +goose StatementEnd

-- app_enable_owner_rls(tbl): the standard policy for a professor-owned table
-- (owner_id column, no org_id): only the owning account sees and writes its
-- rows. Students reach such content through server-side class checks, never
-- through this policy.
--   SELECT app_enable_owner_rls('courses');
-- +goose StatementBegin
CREATE FUNCTION app_enable_owner_rls(tbl regclass) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
  EXECUTE format(
    'CREATE POLICY owner_isolation ON %s TO kourassa_app '
    'USING (owner_id = app_account_id()) WITH CHECK (owner_id = app_account_id())', tbl);
END
$$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION app_enable_org_rls(regclass), app_enable_owner_rls(regclass) FROM PUBLIC;

-- +goose Down
DROP FUNCTION app_enable_owner_rls(regclass);
DROP FUNCTION app_enable_org_rls(regclass);
DROP FUNCTION app_role();
DROP FUNCTION app_account_id();
DROP FUNCTION app_org_id();
REVOKE USAGE ON SCHEMA public FROM kourassa_app;
-- The role is cluster-wide and may serve other databases; it is not dropped.
