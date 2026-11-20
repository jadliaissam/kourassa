-- Transparent at-risk flags (M11-T03a). Spec: docs/specs/early-warning.md;
-- plan docs/plans/M11.md, decisions 7-9.
--
--   class_risk            a class's switch and rule thresholds, one row per
--                         class, read and written by the class's owner only.
--                         No row is the default: off, the default rules (in
--                         code, internal/risk). Flags are never stored: they
--                         are derived from the class's records on every read.
--   member_flag_snoozes   the professor's snooze of one member's flag of one
--                         rule until a time, with an optional note; the
--                         class's owner only; goes with the membership.
-- Additive: two tables and their policies.

-- +goose Up
CREATE TABLE class_risk (
  class_id   uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  enabled    boolean NOT NULL DEFAULT false,
  -- {rule: {on, thresholds...}} (the API validates; a read takes the
  -- defaults for anything odd).
  rules      jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'object'),
  -- The professor who saved last (an account id; the audit log has the rest).
  updated_by uuid NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('class_risk');
-- Only the class's owner reads or writes its row: a student's or another
-- professor's scope in the same org sees nothing and is refused.
CREATE POLICY class_risk_owner_select ON class_risk AS RESTRICTIVE FOR SELECT TO kourassa_app
  USING (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_risk.class_id AND c.org_id = class_risk.org_id AND c.owner_id = app_account_id()));
CREATE POLICY class_risk_owner_insert ON class_risk AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_risk.class_id AND c.org_id = class_risk.org_id AND c.owner_id = app_account_id()));
CREATE POLICY class_risk_owner_update ON class_risk AS RESTRICTIVE FOR UPDATE TO kourassa_app
  USING (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_risk.class_id AND c.org_id = class_risk.org_id AND c.owner_id = app_account_id()))
  WITH CHECK (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_risk.class_id AND c.org_id = class_risk.org_id AND c.owner_id = app_account_id()));
-- Never deleted by a request (off is a switch); class_id and org_id never change.
GRANT SELECT, INSERT ON class_risk TO kourassa_app;
GRANT UPDATE (enabled, rules, updated_by, updated_at) ON class_risk TO kourassa_app;

CREATE TABLE member_flag_snoozes (
  member_id  uuid NOT NULL,
  class_id   uuid NOT NULL,
  org_id     uuid NOT NULL,
  rule       text NOT NULL CHECK (rule IN ('absences', 'deadlines', 'grades', 'silence')),
  until      timestamptz NOT NULL,
  note       text CHECK (note IS NULL OR char_length(note) BETWEEN 1 AND 500),
  -- The professor who snoozed (an account id; the audit log has the rest).
  snoozed_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (member_id, rule),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX member_flag_snoozes_class_idx ON member_flag_snoozes (class_id, member_id);
SELECT app_enable_org_rls('member_flag_snoozes');
-- The class's owner only, for every command (a student never sees a snooze,
-- which would tell them they were flagged).
CREATE POLICY member_flag_snoozes_owner ON member_flag_snoozes AS RESTRICTIVE TO kourassa_app
  USING (EXISTS (SELECT 1 FROM classes c WHERE c.id = member_flag_snoozes.class_id AND c.org_id = member_flag_snoozes.org_id AND c.owner_id = app_account_id()))
  WITH CHECK (EXISTS (SELECT 1 FROM classes c WHERE c.id = member_flag_snoozes.class_id AND c.org_id = member_flag_snoozes.org_id AND c.owner_id = app_account_id()));
GRANT SELECT, INSERT, DELETE ON member_flag_snoozes TO kourassa_app;
GRANT UPDATE (until, note, snoozed_by, created_at) ON member_flag_snoozes TO kourassa_app;
-- The definers (member delete, class purge) under the forced RLS, as their
-- other tables (00061, 00114, 00117).
CREATE POLICY purge_class ON member_flag_snoozes TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON member_flag_snoozes TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP TABLE member_flag_snoozes;
DROP TABLE class_risk;
