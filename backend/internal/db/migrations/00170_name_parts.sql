-- First and last names (NM-T01s; owner request 2026-12-07, docs/plans/NAMES.md
-- decision 1): an account's name in four parts, the Latin-script first and
-- last names and the Arabic-script ones (optional, both or neither).
-- display_name and display_name_ar stay: every writer stores the composed
-- full names "{first} {last}" with the parts in the same statement, so every
-- read, sort, search and export keeps working on them. Existing accounts keep
-- their full names only: the parts are NULL until the holder saves the name
-- again (no split is guessed here).
--
-- The database checks each part's length, the Arabic parts' script (as
-- accounts_display_name_ar_check) and that both parts of a script are set
-- together. It does not check the composition: an older binary (rollback)
-- may still change a full name alone; the server then answers without the
-- parts that no longer compose it (names.Stored.Checked).
--
-- RLS: the accounts policies are unchanged; the request role may update the
-- four columns, like display_name and display_name_ar (written only by the
-- holder's own routes). Additive: four nullable columns.

-- +goose Up
-- The Arabic-script rule of accounts_display_name_ar_check (00157) for the
-- Arabic parts: a letter in the same code point ranges (given here as
-- numbers) and no ASCII letter.
-- +goose StatementBegin
CREATE FUNCTION app_arabic_name_ok(p text) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT p ~ (SELECT '[' || string_agg(chr(lo) || '-' || chr(hi), '') || ']'
              FROM (VALUES (1568, 1599), (1601, 1610), (1646, 1647), (1649, 1747), (1749, 1749),
                           (1774, 1775), (1786, 1788), (1791, 1791), (1872, 1919), (2208, 2249)) r(lo, hi))
     AND p !~ '[A-Za-z]'
$$;
-- +goose StatementEnd
ALTER TABLE accounts
  ADD COLUMN first_name text CONSTRAINT accounts_first_name_check CHECK (length(first_name) BETWEEN 1 AND 100),
  ADD COLUMN last_name text CONSTRAINT accounts_last_name_check CHECK (length(last_name) BETWEEN 1 AND 100),
  ADD COLUMN first_name_ar text CONSTRAINT accounts_first_name_ar_check CHECK (
    length(first_name_ar) BETWEEN 1 AND 100 AND app_arabic_name_ok(first_name_ar)),
  ADD COLUMN last_name_ar text CONSTRAINT accounts_last_name_ar_check CHECK (
    length(last_name_ar) BETWEEN 1 AND 100 AND app_arabic_name_ok(last_name_ar)),
  ADD CONSTRAINT accounts_name_parts_check CHECK ((first_name IS NULL) = (last_name IS NULL)),
  ADD CONSTRAINT accounts_name_parts_ar_check CHECK ((first_name_ar IS NULL) = (last_name_ar IS NULL));
GRANT UPDATE (first_name, last_name, first_name_ar, last_name_ar) ON accounts TO kourassa_app;

-- +goose Down
REVOKE UPDATE (first_name, last_name, first_name_ar, last_name_ar) ON accounts FROM kourassa_app;
ALTER TABLE accounts
  DROP COLUMN first_name,
  DROP COLUMN last_name,
  DROP COLUMN first_name_ar,
  DROP COLUMN last_name_ar;
DROP FUNCTION app_arabic_name_ok(text);
