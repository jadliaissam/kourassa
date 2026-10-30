-- Files service (ROADMAP M0-T21). Design: docs/specs/files.md.
--
-- One row per uploaded object in the files bucket. owner_kind says whom the
-- file is counted against: an org (org_id set: org logo, later class files)
-- or a professor (org_id NULL: course materials, which belong to the
-- professor, not to an org). owner_id is the uploading account in both cases.
-- uploaded_at is set once the object is checked in the bucket (a row is
-- created when the upload is signed, before the browser sends the bytes).
-- ref_count counts the rows that point at the file (orgs.logo_file_id now,
-- items and attachments later); unreferenced files are purged by a later
-- retention job.
--
-- RLS: org files follow the standard org rule; professor files the owner
-- rule. The platform admin reads every row (usage per org and per professor,
-- ROADMAP 2.3 "usage"); its writes stay in the URL-org scope of the admin
-- routes, like academic years.

-- +goose Up
CREATE TABLE files (
  id          uuid PRIMARY KEY,
  owner_kind  text NOT NULL CHECK (owner_kind IN ('org', 'professor')),
  org_id      uuid REFERENCES orgs (id),
  owner_id    uuid NOT NULL REFERENCES accounts (id),
  purpose     text NOT NULL CHECK (purpose ~ '^[a-z][a-z0-9_]{0,39}$'),
  object_key  text NOT NULL UNIQUE,
  name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
  mime        text NOT NULL CHECK (length(mime) BETWEEN 3 AND 255),
  size        bigint NOT NULL CHECK (size > 0),
  sha256      bytea CHECK (length(sha256) = 32),
  ref_count   integer NOT NULL DEFAULT 0 CHECK (ref_count >= 0),
  uploaded_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK ((owner_kind = 'org') = (org_id IS NOT NULL))
);
CREATE INDEX files_org_idx ON files (org_id) WHERE org_id IS NOT NULL;
CREATE INDEX files_owner_idx ON files (owner_id) WHERE org_id IS NULL;

ALTER TABLE files ENABLE ROW LEVEL SECURITY;
ALTER TABLE files FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON files TO kourassa_app
  USING (org_id = app_org_id())
  WITH CHECK (org_id = app_org_id());
CREATE POLICY owner_isolation ON files TO kourassa_app
  USING (org_id IS NULL AND owner_id = app_account_id())
  WITH CHECK (org_id IS NULL AND owner_id = app_account_id());
CREATE POLICY admin_read ON files FOR SELECT TO kourassa_app
  USING (app_role() = 'platform_admin');

-- Rows are never edited except for the reference count and the upload check,
-- and never deleted by requests (the later retention job gets its own grant).
GRANT SELECT, INSERT ON files TO kourassa_app;
GRANT UPDATE (ref_count, uploaded_at) ON files TO kourassa_app;

-- The columns waiting for this table (migration 00002).
ALTER TABLE orgs ADD CONSTRAINT orgs_logo_file_id_fkey FOREIGN KEY (logo_file_id) REFERENCES files (id);
ALTER TABLE accounts ADD CONSTRAINT accounts_photo_file_id_fkey FOREIGN KEY (photo_file_id) REFERENCES files (id);

-- +goose Down
ALTER TABLE accounts DROP CONSTRAINT accounts_photo_file_id_fkey;
ALTER TABLE orgs DROP CONSTRAINT orgs_logo_file_id_fkey;
DROP TABLE files;
