-- Roster invitations (UX4-T03s, docs/specs/roster.md "Import v2"). One row per
-- invitation email an import queued for a new entry: the dedup key (an entry
-- is invited once, ever: its primary key) and the base of the professor's
-- daily allowance (1 000 invitations per rolling 24 hours; the jobs table
-- cannot count them, a finished job is deleted).
-- Org RLS. Additive. Ids only, no personal data. entry_id and class_id carry no
-- foreign key on purpose: a class purge deletes roster_entries and classes
-- from definers that would otherwise have to delete these rows first (and
-- FORCE row-level security stops a cascade), and the rows matter for 24 hours
-- only. sent_by is a professor (not a student: purge and merge leave it).

-- +goose Up
CREATE TABLE roster_invites (
  entry_id   uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  import_id  uuid NOT NULL,
  sent_by    uuid NOT NULL REFERENCES accounts (id),
  created_at timestamptz NOT NULL DEFAULT now()
);
-- The daily allowance: one professor's invitations since a time.
CREATE INDEX roster_invites_sender_idx ON roster_invites (sent_by, created_at);

SELECT app_enable_org_rls('roster_invites');
GRANT SELECT, INSERT ON roster_invites TO kourassa_app;

-- +goose Down
DROP TABLE roster_invites;
