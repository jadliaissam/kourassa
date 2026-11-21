-- The class overview (UX2-T01s, docs/specs/class-overview.md): the join
-- code's age and how often it was used, for the join card.
--
-- join_code_created_at: when the current code was made (the class's creation,
--   or its last regeneration: POST /app/classes/{id}/join-code sets it).
-- join_code_uses: how many joins the current code brought. A use is a join
--   that creates a pending or active membership (a new member, or a rejected
--   student asking again); a repeated tap, a pending request approved later
--   and a pending student let in by auto-approval are not uses again. The
--   join flow (the student's scope) increments it while it holds the class
--   row's lock; a regeneration resets it.
--
-- Backfill, one pass per table (no per-class correlated scans): the code's
-- date is the class's latest regeneration in the audit log
-- (class.join_code_regenerated), else its creation; the uses are the
-- memberships (any status) whose joined_at is not before that date. An
-- approximation of the live counter (a re-ask moved joined_at; deleted
-- members are gone). Additive: older binaries never read the columns. Down
-- drops them.

-- +goose Up
ALTER TABLE classes
  ADD COLUMN join_code_created_at timestamptz DEFAULT now(),
  ADD COLUMN join_code_uses integer NOT NULL DEFAULT 0 CHECK (join_code_uses >= 0);

UPDATE classes SET join_code_created_at = created_at;
UPDATE classes c SET join_code_created_at = r.at
FROM (SELECT target_id, max(at) AS at FROM audit_log WHERE action = 'class.join_code_regenerated' AND target_id IS NOT NULL GROUP BY target_id) r
WHERE r.target_id = c.id;
UPDATE classes c SET join_code_uses = u.n
FROM (SELECT m.class_id, count(*) AS n FROM class_members m JOIN classes k ON k.id = m.class_id AND k.org_id = m.org_id
      WHERE m.joined_at >= k.join_code_created_at GROUP BY m.class_id) u
WHERE u.class_id = c.id;

ALTER TABLE classes ALTER COLUMN join_code_created_at SET NOT NULL;

-- The owner's regeneration resets both; a join (any student of the org, in
-- the join transaction, with the class locked) adds one.
GRANT UPDATE (join_code_created_at, join_code_uses) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (join_code_created_at, join_code_uses) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN join_code_uses, DROP COLUMN join_code_created_at;
