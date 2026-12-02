-- Names in search and on identity screens (N-T03s, docs/plans/NAMES.md
-- decisions 8 and 9).
--   app_fold(text)            the body of 00120 with one more step first: the
--                             Arabic letter variants folded one character to
--                             one (translate): the alef forms أ إ آ ٱ to ا,
--                             the hamza seats ؤ to و and ئ to ي, ى and the
--                             Persian ی to ي, the Persian ک to ك, ة to ه.
--                             Tashkeel, tatweel and zero-width characters are
--                             still dropped. One character to one, so the
--                             chat highlighter (one fold per character) keeps
--                             its offsets. Titles and chat messages fold the
--                             same way (intended).
--   app_alt_name(fr, ar)      the version of a name that app_name does not
--                             show (NULL when the account has no Arabic
--                             name): the Latin one in the Arabic interface,
--                             the Arabic one in the French one. STABLE, no
--                             SET clause, like app_name (00157), so it inlines.
--   app_find_colleague(email) the body of 00109; the name is the shown one
--                             (app_name), as GetColleague.
-- No index, constraint or generated column uses app_fold (checked in
-- pg_depend; search.md "Cost": the search folds the rows it scans), so
-- redefining this IMMUTABLE function rebuilds nothing.
-- Additive. Down restores the two earlier bodies and drops app_alt_name.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_fold(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT SET search_path = pg_catalog, public AS $$
  SELECT btrim(regexp_replace(
    lower(public.unaccent('public.unaccent'::regdictionary, regexp_replace(
      translate(t, U&'\0623\0625\0622\0671\0624\0626\0649\06CC\06A9\0629', U&'\0627\0627\0627\0627\0648\064A\064A\064A\0643\0647'),
      '[ً-ٰٟـ​-‏⁠﻿]', '', 'g'))),
    '\s+', ' ', 'g'))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_alt_name(p_fr text, p_ar text) RETURNS text
LANGUAGE sql STABLE PARALLEL SAFE AS $$
  SELECT CASE WHEN p_ar IS NULL THEN NULL
              WHEN pg_catalog.current_setting('app.locale', true) = 'ar' THEN p_fr
              ELSE p_ar END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_find_colleague(p_email text)
RETURNS TABLE (id uuid, display_name text, email text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, app_name(a.display_name, a.display_name_ar), a.email FROM accounts a
  WHERE a.org_id IS NULL AND a.kind = 'professor' AND lower(a.email) = lower(p_email)
    AND app_colleague(a.id)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_find_colleague(p_email text)
RETURNS TABLE (id uuid, display_name text, email text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.display_name, a.email FROM accounts a
  WHERE a.org_id IS NULL AND a.kind = 'professor' AND lower(a.email) = lower(p_email)
    AND app_colleague(a.id)
$$;
-- +goose StatementEnd

DROP FUNCTION app_alt_name(text, text);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_fold(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT SET search_path = pg_catalog, public AS $$
  SELECT btrim(regexp_replace(
    lower(public.unaccent('public.unaccent'::regdictionary, regexp_replace(t, '[ً-ٰٟـ​-‏⁠﻿]', '', 'g'))),
    '\s+', ' ', 'g'))
$$;
-- +goose StatementEnd
