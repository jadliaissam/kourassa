-- Roster imports (M1-T08). Org-scoped (org RLS). An import holds the parsed
-- sheet (headers and cells, capped by the parser) until the professor commits
-- a column mapping; committed rows become roster_entries, which M1-T09
-- matches to students (claimed_by).

-- +goose Up
CREATE TABLE roster_imports (
  id           uuid PRIMARY KEY,
  org_id       uuid NOT NULL,
  class_id     uuid NOT NULL,
  file_id      uuid NOT NULL REFERENCES files (id),
  created_by   uuid NOT NULL REFERENCES accounts (id),
  state        text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'committed', 'discarded')),
  headers      jsonb NOT NULL,
  rows         jsonb NOT NULL,
  mapping      jsonb,
  summary      jsonb,
  created_at   timestamptz NOT NULL DEFAULT now(),
  committed_at timestamptz,
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  UNIQUE (id, class_id, org_id)
);
CREATE INDEX roster_imports_class_idx ON roster_imports (class_id, created_at DESC);

CREATE TABLE roster_entries (
  id               uuid PRIMARY KEY,
  org_id           uuid NOT NULL,
  class_id         uuid NOT NULL,
  import_id        uuid,
  institutional_id text CHECK (length(institutional_id) BETWEEN 1 AND 32),
  name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  email            text CHECK (length(email) BETWEEN 3 AND 254),
  group_ids        uuid[] NOT NULL DEFAULT '{}',
  claimed_by       uuid,
  state            text NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'removed')),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  CHECK (institutional_id IS NOT NULL OR email IS NOT NULL),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  FOREIGN KEY (import_id, class_id, org_id) REFERENCES roster_imports (id, class_id, org_id),
  FOREIGN KEY (claimed_by, class_id, org_id) REFERENCES class_members (id, class_id, org_id)
);
-- One entry per institutional ID, and per email, in a class; one claim per member.
CREATE UNIQUE INDEX roster_entries_id_uniq ON roster_entries (class_id, institutional_id) WHERE institutional_id IS NOT NULL;
CREATE UNIQUE INDEX roster_entries_email_uniq ON roster_entries (class_id, lower(email)) WHERE email IS NOT NULL;
CREATE UNIQUE INDEX roster_entries_claim_uniq ON roster_entries (claimed_by) WHERE claimed_by IS NOT NULL;

SELECT app_enable_org_rls('roster_imports');
SELECT app_enable_org_rls('roster_entries');

GRANT SELECT, INSERT ON roster_imports TO kourassa_app;
GRANT UPDATE (state, mapping, summary, committed_at) ON roster_imports TO kourassa_app;
GRANT SELECT, INSERT ON roster_entries TO kourassa_app;
GRANT UPDATE (import_id, institutional_id, name, email, group_ids, claimed_by, state, updated_at) ON roster_entries TO kourassa_app;

-- +goose Down
DROP TABLE roster_entries;
DROP TABLE roster_imports;
