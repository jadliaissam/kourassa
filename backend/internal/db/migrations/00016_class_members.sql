-- Groups and members of a class (M1-T03). Org-scoped (org RLS). A member is
-- an account of the class's org (students; ta reserved); joining (M1-T05) and
-- the roster import (M1-T08) create them. A member is in at most one group of
-- each kind (cours, td, tp): member_groups is keyed (member_id, kind), and its
-- composite foreign keys keep the member, the group and the kind in one class.

-- +goose Up
CREATE TABLE class_groups (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('cours', 'td', 'tp')),
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  UNIQUE (class_id, kind, name),
  UNIQUE (id, class_id, org_id, kind)
);

CREATE TABLE class_members (
  id             uuid PRIMARY KEY,
  org_id         uuid NOT NULL,
  class_id       uuid NOT NULL,
  account_id     uuid NOT NULL REFERENCES accounts (id),
  role           text NOT NULL DEFAULT 'student' CHECK (role IN ('student')),
  status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'removed')),
  professor_note text CHECK (length(professor_note) <= 500),
  joined_at      timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  UNIQUE (class_id, account_id),
  UNIQUE (id, class_id, org_id)
);
-- A student's classes (topics, M1-T06).
CREATE INDEX class_members_account_idx ON class_members (account_id) WHERE status = 'active';

CREATE TABLE member_groups (
  member_id uuid NOT NULL,
  group_id  uuid NOT NULL,
  class_id  uuid NOT NULL,
  org_id    uuid NOT NULL,
  kind      text NOT NULL,
  PRIMARY KEY (member_id, kind),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (group_id, class_id, org_id, kind) REFERENCES class_groups (id, class_id, org_id, kind) ON DELETE CASCADE
);
CREATE INDEX member_groups_group_idx ON member_groups (group_id);

SELECT app_enable_org_rls('class_groups');
SELECT app_enable_org_rls('class_members');
SELECT app_enable_org_rls('member_groups');

GRANT SELECT, INSERT, DELETE ON class_groups TO kourassa_app;
GRANT UPDATE (name) ON class_groups TO kourassa_app;
-- Members are never deleted by requests: removal is a status.
GRANT SELECT, INSERT ON class_members TO kourassa_app;
GRANT UPDATE (status, professor_note, updated_at) ON class_members TO kourassa_app;
GRANT SELECT, INSERT, DELETE ON member_groups TO kourassa_app;
GRANT UPDATE (group_id) ON member_groups TO kourassa_app;

-- +goose Down
DROP TABLE member_groups;
DROP TABLE class_members;
DROP TABLE class_groups;
