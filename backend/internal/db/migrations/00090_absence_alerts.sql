-- Absence alerts (M7-T07a). A class's owner sets absence_limit, a count of
-- unexcused absences (1 to 50; NULL, the default, is off). A student's
-- count is their absent records over the class's closed sessions (excused,
-- late and present do not count), as the stats count them. The warning
-- level is limit - 1 (only when the limit is 2 or more), the limit level is
-- the limit. absence_alerts holds one row per member and level reached:
-- a level fires (its notifications are written) when the count reaches it
-- and no row exists (INSERT ... ON CONFLICT DO NOTHING RETURNING, so two
-- writes racing tell once); a count below a level deletes its row (it is
-- re-armed, silently). Turning the limit off deletes the class's rows.
-- Evaluated in the transaction of every write that changes a count:
-- internal/absence. Spec: docs/specs/attendance.md ("Absence alerts
-- (M7-T07)").
--
-- RLS: the standard org policy; the owner and member filters are in the
-- queries. Data rights (M7 decision 11): a class purge takes the rows (ON
-- DELETE CASCADE from the class and from the member), and a student's
-- deletion too: account_id cascades from the account, which
-- app_purge_student deletes after moving the memberships to the "former"
-- account (the rows keep the deleted account's id until then).
--
-- Additive: a nullable column and a table; older binaries never read them.

-- +goose Up
ALTER TABLE classes ADD COLUMN absence_limit smallint CHECK (absence_limit BETWEEN 1 AND 50);
GRANT UPDATE (absence_limit) ON classes TO kourassa_app;

CREATE TABLE absence_alerts (
  member_id  uuid NOT NULL,
  level      text NOT NULL CHECK (level IN ('warning', 'limit')),
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (member_id, level),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- Turning the limit off, a class's purge.
CREATE INDEX absence_alerts_class_idx ON absence_alerts (class_id);
-- A student's deletion (the account's cascade).
CREATE INDEX absence_alerts_account_idx ON absence_alerts (account_id);
SELECT app_enable_org_rls('absence_alerts');
-- Rows are written and deleted, never changed.
GRANT SELECT, INSERT, DELETE ON absence_alerts TO kourassa_app;

-- +goose Down
DROP TABLE absence_alerts;
REVOKE UPDATE (absence_limit) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN absence_limit;
