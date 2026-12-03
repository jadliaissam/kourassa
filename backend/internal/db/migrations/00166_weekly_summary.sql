-- The weekly summary email (UX12-T07s, docs/plans/UX.md decision 14,
-- docs/specs/notifications.md "Weekly summary"): a professor's opt-in email
-- on Monday from 07:00 in each org's zone, one per org and week.
--
-- notification_prefs gets the category 'weekly_summary' (off by default, as
-- every category: ROADMAP 2.9 rule 12). weekly_summary_sends is the sent
-- marker, one row per org and professor with the last week sent (the
-- Monday's date in the org's zone): the sweeper's claim is an upsert that
-- only moves week_start forward, in the transaction that queues the email,
-- so a restart or a second instance never sends a week twice. One row per
-- pair, so nothing to prune. Org RLS; the definer app_weekly_summary_due
-- lists, across orgs, the pairs due now (ids and the week only).
-- A deleted account or org takes its rows (ON DELETE CASCADE).
--
-- Widens a check, adds a table and a function: the old binary never writes
-- the new category nor reads the table. Additive.

-- +goose Up
ALTER TABLE notification_prefs DROP CONSTRAINT notification_prefs_category_check;
ALTER TABLE notification_prefs ADD CONSTRAINT notification_prefs_category_check
  CHECK (category IN ('announcements', 'grades', 'absence', 'activity', 'join_requests', 'join_decisions', 'purge_notices', 'weekly_summary'));

CREATE TABLE weekly_summary_sends (
  org_id     uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  week_start date NOT NULL,
  sent_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (org_id, account_id)
);
CREATE INDEX weekly_summary_sends_account_idx ON weekly_summary_sends (account_id);
SELECT app_enable_org_rls('weekly_summary_sends');
-- The definer reads the markers as the table's owner (FORCE RLS); like
-- prefs_lookup (00084), this keeps it working if the owner is ever a plain
-- role. It never applies to kourassa_app.
CREATE POLICY weekly_summary_lookup ON weekly_summary_sends FOR SELECT TO CURRENT_USER USING (true);
GRANT SELECT, INSERT ON weekly_summary_sends TO kourassa_app;
GRANT UPDATE (week_start, sent_at) ON weekly_summary_sends TO kourassa_app;

-- The (org, professor) pairs due at p_now: the professor's weekly_summary
-- switch on (a row: the default is off), the account active, the membership
-- active, the org not archived, Monday from 07:00 in the org's zone, and no
-- marker for this week (week_start, the Monday's local date). Keyset after
-- (p_after_org, p_after_account), at most 1,000 rows. Ids and dates only.
-- +goose StatementBegin
CREATE FUNCTION app_weekly_summary_due(p_now timestamptz, p_after_org uuid, p_after_account uuid, p_limit integer)
RETURNS TABLE (org_id uuid, account_id uuid, week_start date)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT x.org_id, x.account_id, x.local_day
  FROM (
    SELECT m.org_id, m.professor_id AS account_id, (p_now AT TIME ZONE o.timezone) AS local_now,
           (p_now AT TIME ZONE o.timezone)::date AS local_day
    FROM notification_prefs p
    JOIN accounts a ON a.id = p.account_id AND a.kind = 'professor' AND a.status = 'active'
    JOIN org_memberships m ON m.professor_id = a.id AND m.status = 'active'
    JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
    WHERE p.category = 'weekly_summary' AND p.email
      AND (m.org_id, m.professor_id) > (coalesce(p_after_org, '00000000-0000-0000-0000-000000000000'::uuid),
                                        coalesce(p_after_account, '00000000-0000-0000-0000-000000000000'::uuid))
  ) x
  LEFT JOIN weekly_summary_sends w ON w.org_id = x.org_id AND w.account_id = x.account_id
  WHERE extract(isodow FROM x.local_now) = 1 AND x.local_now::time >= time '07:00'
    AND (w.week_start IS NULL OR w.week_start < x.local_day)
  ORDER BY x.org_id, x.account_id
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_weekly_summary_due(timestamptz, uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_weekly_summary_due(timestamptz, uuid, uuid, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_weekly_summary_due(timestamptz, uuid, uuid, integer);
DROP TABLE weekly_summary_sends;
DELETE FROM notification_prefs WHERE category = 'weekly_summary';
ALTER TABLE notification_prefs DROP CONSTRAINT notification_prefs_category_check;
ALTER TABLE notification_prefs ADD CONSTRAINT notification_prefs_category_check
  CHECK (category IN ('announcements', 'grades', 'absence', 'activity', 'join_requests', 'join_decisions', 'purge_notices'));
