-- Live lab tools (UX10-T02s). Spec: docs/specs/labs.md "Live lab tools
-- (UX10-T02s)".
--
-- labs.auto_release_percent: a live lab's threshold (null: off): the server
-- releases the next exercise once that share of the room answered the
-- previous one. A nullable column without a default: no table rewrite.
--
-- lab_help_requests: a student's help request in a live lab, open, taken by
-- the professor ("Je viens"), then closed (resolved, withdrawn, or with the
-- lab). One pending (open or taken) request per student and lab: the
-- partial unique index. The rows go with the lab (a draft's deletion, the
-- class's purge), the exercise and the membership (ON DELETE CASCADE: a
-- member's deletion takes them); a merge moves the membership they hang
-- from; a student's purge keeps them with the "former" member, as the lab
-- answers. The indexes serve the queue (lab_id, state), the student's own
-- requests and the cascades (lab_id, member_id; exercise_id).
--
-- taken_by: the professor's account (an account id, as
-- assignment_annotations.author_id; the audit log has the rest).
--
-- RLS: the org policy. Additive: a new table and a nullable column; older
-- binaries never read them.

-- +goose Up
ALTER TABLE labs ADD COLUMN auto_release_percent smallint CHECK (auto_release_percent BETWEEN 1 AND 100);
GRANT UPDATE (auto_release_percent) ON labs TO kourassa_app;

CREATE TABLE lab_help_requests (
  id            uuid PRIMARY KEY,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  lab_id        uuid NOT NULL,
  member_id     uuid NOT NULL,
  exercise_id   uuid,
  note          text NOT NULL DEFAULT '' CHECK (length(note) <= 280),
  state         text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'taken', 'closed')),
  taken_by      uuid,
  taken_at      timestamptz,
  closed_at     timestamptz,
  closed_reason text CHECK (closed_reason IN ('resolved', 'withdrawn', 'lab_closed')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (state <> 'open' OR (taken_by IS NULL AND closed_at IS NULL)),
  CHECK ((taken_by IS NULL) = (taken_at IS NULL)),
  CHECK ((state = 'closed') = (closed_at IS NOT NULL AND closed_reason IS NOT NULL)),
  CHECK ((closed_at IS NULL) = (closed_reason IS NULL)),
  CHECK (state <> 'taken' OR taken_by IS NOT NULL),
  FOREIGN KEY (lab_id, class_id, org_id) REFERENCES labs (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (exercise_id, lab_id, org_id) REFERENCES lab_exercises (id, lab_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX lab_help_requests_pending_idx ON lab_help_requests (lab_id, member_id) WHERE state IN ('open', 'taken');
CREATE INDEX lab_help_requests_lab_idx ON lab_help_requests (lab_id, member_id, created_at);
CREATE INDEX lab_help_requests_queue_idx ON lab_help_requests (lab_id, created_at) WHERE state IN ('open', 'taken');
CREATE INDEX lab_help_requests_member_idx ON lab_help_requests (member_id);
CREATE INDEX lab_help_requests_exercise_idx ON lab_help_requests (exercise_id) WHERE exercise_id IS NOT NULL;
CREATE INDEX class_members_account_org_idx ON class_members (account_id, org_id);
SELECT app_enable_org_rls('lab_help_requests');
-- No org, class, lab, member, exercise or note change.
GRANT SELECT, INSERT ON lab_help_requests TO kourassa_app;
GRANT UPDATE (state, taken_by, taken_at, closed_at, closed_reason) ON lab_help_requests TO kourassa_app;

-- +goose Down
DROP INDEX class_members_account_org_idx;
DROP TABLE lab_help_requests;
ALTER TABLE labs DROP COLUMN auto_release_percent;
