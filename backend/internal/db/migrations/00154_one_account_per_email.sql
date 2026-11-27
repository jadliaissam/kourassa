-- One account per email (A-T01s): an address belongs to exactly one account,
-- platform admin, professor or student, across all institutions. The index
-- refuses to build over duplicates: a database that has them must be reset
-- first. Spec: docs/specs/auth.md.

-- +goose Up
CREATE UNIQUE INDEX accounts_email_key ON accounts (lower(email));
-- The new index serves the student lookup by address.
DROP INDEX accounts_student_email_idx;

-- An invitation must refuse a student's address, and no request scope sees
-- the students of every institution. It answers yes or no only.
-- +goose StatementBegin
CREATE FUNCTION app_email_is_student(p_email text)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM accounts a WHERE lower(a.email) = lower(p_email) AND a.kind = 'student')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_email_is_student(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_email_is_student(text) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_email_is_student(text);
CREATE INDEX accounts_student_email_idx ON accounts (lower(email)) WHERE org_id IS NOT NULL;
DROP INDEX accounts_email_key;
