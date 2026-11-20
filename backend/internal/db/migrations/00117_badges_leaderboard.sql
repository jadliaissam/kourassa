-- Badges and the leaderboard opt-in (M11-T02a). Spec: docs/specs/engagement.md
-- ("Badges", "Leaderboard"); plan docs/plans/M11.md, decisions 5, 6 and 9.
--
--   member_badges                 a member's earned badges, one row per badge
--                                 (the catalogue in code, internal/engagement),
--                                 written by the sweep only, deleted by the
--                                 class's owner (the removal route) or with
--                                 the membership (cascade).
--   class_members.leaderboard_optin  the student's own consent to appear on the
--                                 class's leaderboard, false by default; only
--                                 the member's own student scope changes it
--                                 (a trigger), a definer (later data-rights
--                                 steps) too.
--   app_engagement_classes(lim)   the sweep's list: classes with engagement on
--                                 that accept changes (definer, ids only).
--   app_engagement_sections(class, org, now)  each active member's visible
--                                 sections with their item and done counts,
--                                 for the reader badge (definer: course rows are
--                                 the professor's; callable in the sweep's
--                                 scope only, no account set).
-- Additive: a table, a column with a default, functions and policies.

-- +goose Up
CREATE TABLE member_badges (
  member_id uuid NOT NULL,
  class_id  uuid NOT NULL,
  org_id    uuid NOT NULL,
  badge     text NOT NULL CHECK (badge IN ('first_checkin', 'steady_5', 'quiz_ace', 'on_time_3', 'reader', 'participant')),
  earned_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (member_id, badge),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX member_badges_class_idx ON member_badges (class_id, member_id);
SELECT app_enable_org_rls('member_badges');
-- A student's scope reads only its own memberships' badges (as item_progress).
CREATE POLICY member_badges_own ON member_badges AS RESTRICTIVE FOR SELECT TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR member_id IN (SELECT m.id FROM class_members m WHERE m.account_id = app_account_id()));
-- Awarded by the sweep only: its scope has an org and no account.
CREATE POLICY member_badges_sweep_insert ON member_badges AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (app_account_id() IS NULL);
-- Removed by the class's owner only.
CREATE POLICY member_badges_owner_delete ON member_badges AS RESTRICTIVE FOR DELETE TO kourassa_app
  USING (EXISTS (SELECT 1 FROM classes c WHERE c.id = member_badges.class_id AND c.org_id = member_badges.org_id AND c.owner_id = app_account_id()));
-- Never updated: a badge is earned at a time and kept, or removed.
GRANT SELECT, INSERT, DELETE ON member_badges TO kourassa_app;
-- The definers (member delete, class purge) under the forced RLS, as their
-- other tables (00061, 00114).
CREATE POLICY purge_class ON member_badges TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON member_badges TO CURRENT_USER USING (true) WITH CHECK (true);
-- The sweep's class list reads the switches as the owner.
CREATE POLICY engagement_lookup ON class_engagement FOR SELECT TO CURRENT_USER USING (true);

ALTER TABLE class_members ADD COLUMN leaderboard_optin boolean NOT NULL DEFAULT false;
GRANT UPDATE (leaderboard_optin) ON class_members TO kourassa_app;
-- The request role changes the opt-in only in the member's own student scope
-- (class_members_student_own_update keeps a student to her own rows; this
-- keeps a professor's scope from opting a student in or out). A definer
-- (the table owner) is not the request role and passes.
-- +goose StatementBegin
CREATE FUNCTION app_leaderboard_optin_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.leaderboard_optin IS DISTINCT FROM OLD.leaderboard_optin AND current_user = 'kourassa_app'
     AND (app_role() IS DISTINCT FROM 'student' OR OLD.account_id IS DISTINCT FROM app_account_id()) THEN
    RAISE EXCEPTION 'leaderboard_optin is changed by the student only' USING ERRCODE = '42501';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER class_members_leaderboard_optin_guard BEFORE UPDATE OF leaderboard_optin ON class_members
  FOR EACH ROW EXECUTE FUNCTION app_leaderboard_optin_guard();

-- The classes the badge sweep visits: engagement on, the class, its org and
-- its owner accepting changes (an archived class earns nothing new). Ids
-- only, in a stable order, bounded.
-- +goose StatementBegin
CREATE FUNCTION app_engagement_classes(p_limit integer)
RETURNS TABLE (class_id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT e.class_id, e.org_id FROM class_engagement e
  JOIN classes c ON c.id = e.class_id AND c.org_id = e.org_id AND c.archived_at IS NULL
  JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
  JOIN accounts a ON a.id = c.owner_id AND a.status = 'active'
  WHERE e.enabled
  ORDER BY e.class_id
  LIMIT least(greatest(p_limit, 0), 5000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_engagement_classes(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_engagement_classes(integer) TO kourassa_app;

-- Each active member's sections (and chapters) of the class's course visible
-- to that member at p_now (app_section_visible, the reader's rule), with the
-- number of items directly in it and how many of those the member marked
-- done. An empty section has items 0. Only in the sweep's scope: the org of
-- the transaction and no account. Note: signup, invite acceptance and the leaderboard read also run in an org-only scope, so this marker is a guard
-- in depth, not an exclusive proof; no request code inserts into member_badges or calls this function (reviewed, M11-T02a).
-- +goose StatementBegin
CREATE FUNCTION app_engagement_sections(p_class uuid, p_org uuid, p_now timestamptz)
RETURNS TABLE (member_id uuid, section_id uuid, items integer, done integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  WITH v AS (
    SELECT m.id AS member_id, s.id AS section_id
    FROM classes c
    JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.status = 'active'
    JOIN course_sections s ON s.course_id = c.course_id
    WHERE c.id = p_class AND c.org_id = p_org AND p_org = app_org_id() AND app_account_id() IS NULL
      AND app_section_visible(c.id, c.org_id, s.id, p_now, m.id)
  )
  SELECT v.member_id, v.section_id,
         (SELECT count(*) FROM course_items i WHERE i.section_id = v.section_id)::integer,
         (SELECT count(*) FROM course_items i
          JOIN item_progress p ON p.item_id = i.id AND p.member_id = v.member_id AND p.class_id = p_class AND p.org_id = p_org
          WHERE i.section_id = v.section_id)::integer
  FROM v
  ORDER BY v.member_id, v.section_id
  LIMIT 200000
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_engagement_sections(uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_engagement_sections(uuid, uuid, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_engagement_sections(uuid, uuid, timestamptz);
DROP FUNCTION app_engagement_classes(integer);
DROP TRIGGER class_members_leaderboard_optin_guard ON class_members;
DROP FUNCTION app_leaderboard_optin_guard();
REVOKE UPDATE (leaderboard_optin) ON class_members FROM kourassa_app;
ALTER TABLE class_members DROP COLUMN leaderboard_optin;
DROP POLICY engagement_lookup ON class_engagement;
DROP TABLE member_badges;
