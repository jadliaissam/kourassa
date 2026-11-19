-- AI caps and usage (M9-T06a, M9 decision 9). Spec: docs/specs/ai.md
-- ("Caps and usage").
--
-- org_ai_budgets: the platform admin's monthly token budget for the org's
-- key (org RLS; no row = 0 = the org key serves no request). One row per org.
--
-- price_in_per_mtok / price_out_per_mtok on both key tables: an optional
-- price per million input / output tokens (USD) the key's owner enters, so
-- the usage pages can show an estimate. No price list is shipped.
--
-- app_org_ai_usage: the org key's usage across professors (ai_requests is
-- owner RLS) for one org and period, grouped by professor and provider. It
-- answers only for the org of the caller's scope (app.org_id) and raises
-- otherwise (fails closed), so a professor counting the budget or an admin
-- in the org's scope reads that org only. Ids and numbers only. It checks
-- the org, not the role: a non-admin caller (the professor's budget check)
-- must expose only the sum, never the per-professor rows.
--
-- Data rights: no student data. Budgets stay with the org (orgs are
-- archived, never deleted); updated_by is cleared if that admin goes.
-- Additive: a new table, nullable columns and a function.

-- +goose Up
CREATE TABLE org_ai_budgets (
  org_id         uuid PRIMARY KEY REFERENCES orgs (id),
  monthly_tokens bigint NOT NULL DEFAULT 0 CHECK (monthly_tokens BETWEEN 0 AND 1000000000000),
  updated_by     uuid REFERENCES accounts (id) ON DELETE SET NULL,
  updated_at     timestamptz NOT NULL DEFAULT now()
);
SELECT app_enable_org_rls('org_ai_budgets');
GRANT SELECT, INSERT ON org_ai_budgets TO kourassa_app;
GRANT UPDATE (monthly_tokens, updated_by, updated_at) ON org_ai_budgets TO kourassa_app;

ALTER TABLE professor_ai_keys
  ADD COLUMN price_in_per_mtok numeric(10, 4) CHECK (price_in_per_mtok IS NULL OR price_in_per_mtok BETWEEN 0 AND 100000),
  ADD COLUMN price_out_per_mtok numeric(10, 4) CHECK (price_out_per_mtok IS NULL OR price_out_per_mtok BETWEEN 0 AND 100000);
GRANT UPDATE (price_in_per_mtok, price_out_per_mtok) ON professor_ai_keys TO kourassa_app;
ALTER TABLE org_ai_keys
  ADD COLUMN price_in_per_mtok numeric(10, 4) CHECK (price_in_per_mtok IS NULL OR price_in_per_mtok BETWEEN 0 AND 100000),
  ADD COLUMN price_out_per_mtok numeric(10, 4) CHECK (price_out_per_mtok IS NULL OR price_out_per_mtok BETWEEN 0 AND 100000);
GRANT UPDATE (price_in_per_mtok, price_out_per_mtok) ON org_ai_keys TO kourassa_app;

-- The org key's requests by org and time (the budget and the admin's usage).
CREATE INDEX ai_requests_key_org_idx ON ai_requests (key_org_id, created_at) WHERE key_org_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION app_org_ai_usage(p_org uuid, p_from timestamptz, p_to timestamptz)
RETURNS TABLE (owner_id uuid, provider text, requests integer, tokens_in bigint, tokens_out bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
#variable_conflict use_column
BEGIN
  -- Fails closed: a caller outside the org's scope gets an error, never an
  -- empty (budget-passing) answer.
  IF p_org IS NULL OR p_org IS DISTINCT FROM app_org_id() THEN
    RAISE EXCEPTION 'app_org_ai_usage: not in the org''s scope' USING ERRCODE = '42501';
  END IF;
  RETURN QUERY
  SELECT r.owner_id, r.provider, count(*)::integer, sum(r.tokens_in)::bigint, sum(r.tokens_out)::bigint
  FROM ai_requests r
  WHERE r.key_org_id = p_org AND r.created_at >= p_from AND r.created_at < p_to
  GROUP BY r.owner_id, r.provider
  ORDER BY r.owner_id, r.provider;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_org_ai_usage(uuid, timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_org_ai_usage(uuid, timestamptz, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_org_ai_usage(uuid, timestamptz, timestamptz);
DROP INDEX ai_requests_key_org_idx;
REVOKE UPDATE (price_in_per_mtok, price_out_per_mtok) ON org_ai_keys FROM kourassa_app;
ALTER TABLE org_ai_keys DROP COLUMN price_out_per_mtok, DROP COLUMN price_in_per_mtok;
REVOKE UPDATE (price_in_per_mtok, price_out_per_mtok) ON professor_ai_keys FROM kourassa_app;
ALTER TABLE professor_ai_keys DROP COLUMN price_out_per_mtok, DROP COLUMN price_in_per_mtok;
DROP TABLE org_ai_budgets;
