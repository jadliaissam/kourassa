-- Engagement points (M11-T01a): a class's switch, its leaderboard switch
-- (used by M11-T02) and its rules, one row per class, written by the class's
-- owner. No row is the default: off, no leaderboard, the preset rules (in
-- code, internal/engagement). Points are never stored: they are derived from
-- the class's records on every read (M11 decision 3). Org RLS; the writes are
-- the owner's only (a restrictive policy, on top of the owner filter of the
-- query). The class's purge takes the row through the cascade. Spec:
-- docs/specs/engagement.md. Additive.

-- +goose Up
CREATE TABLE class_engagement (
  class_id    uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  enabled     boolean NOT NULL DEFAULT false,
  leaderboard boolean NOT NULL DEFAULT false,
  -- {event: points}, every event of the catalogue, integers 0 to 100 (the
  -- API validates; a read takes 0 for anything else).
  rules       jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'object'),
  -- The professor who saved last (an account id; the audit log has the rest).
  updated_by  uuid NOT NULL,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('class_engagement');
-- Only the class's owner writes its row (a student's or another professor's
-- scope in the same org is refused by the database too).
CREATE POLICY class_engagement_owner_insert ON class_engagement AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_engagement.class_id AND c.org_id = class_engagement.org_id AND c.owner_id = app_account_id()));
CREATE POLICY class_engagement_owner_update ON class_engagement AS RESTRICTIVE FOR UPDATE TO kourassa_app
  USING (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_engagement.class_id AND c.org_id = class_engagement.org_id AND c.owner_id = app_account_id()))
  WITH CHECK (EXISTS (SELECT 1 FROM classes c WHERE c.id = class_engagement.class_id AND c.org_id = class_engagement.org_id AND c.owner_id = app_account_id()));
-- Never deleted by a request (off is a switch); class_id and org_id never change.
GRANT SELECT, INSERT ON class_engagement TO kourassa_app;
GRANT UPDATE (enabled, leaderboard, rules, updated_by, updated_at) ON class_engagement TO kourassa_app;

-- +goose Down
DROP TABLE class_engagement;
