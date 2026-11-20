-- Course sharing across orgs (owner, 2026-11-20): a course is shared with any
-- active professor account on the platform, not only one who belongs to an
-- org the owner also belongs to (00109). Courses are professor-owned and have
-- no org (db-tenancy.md), so org membership never gave the access; only the
-- look-up and the "live" check asked for it.
--
-- app_professors_share_org keeps its name so the definers that call it
-- (app_shared_courses, app_colleague, therefore app_find_colleague and every
-- collaborator policy) stay as they are; it now answers whether both accounts
-- are active professors. Org memberships and archived orgs no longer matter:
-- the access ends with the share row, or with either account's deactivation.
--
-- Trade-off recorded with the owner's request: the look-up answers for any
-- professor's email, so it can tell whether an address has a professor
-- account on the platform (and shows the display name). Students are never
-- found; the route stays behind the course's owner check. It has no rate
-- limit of its own (none was added with this change): a limit on the look-up
-- is the follow-up if enumeration of professor addresses becomes a concern.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_professors_share_org(p_a uuid, p_b uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM accounts aa, accounts ab
    WHERE aa.id = p_a AND aa.kind = 'professor' AND aa.status = 'active'
      AND ab.id = p_b AND ab.kind = 'professor' AND ab.status = 'active')
$$;
-- +goose StatementEnd

-- +goose Down
-- Back to 00109's rule. Shares across orgs written meanwhile stay in the
-- table and give no access until the two professors share an org again.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_professors_share_org(p_a uuid, p_b uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM org_memberships ma
    JOIN org_memberships mb ON mb.org_id = ma.org_id AND mb.professor_id = p_b AND mb.status = 'active'
    JOIN orgs o ON o.id = ma.org_id AND o.archived_at IS NULL
    JOIN accounts aa ON aa.id = p_a AND aa.kind = 'professor' AND aa.status = 'active'
    JOIN accounts ab ON ab.id = p_b AND ab.kind = 'professor' AND ab.status = 'active'
    WHERE ma.professor_id = p_a AND ma.status = 'active')
$$;
-- +goose StatementEnd
