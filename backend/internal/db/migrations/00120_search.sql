-- Global search (UX1-T02s, docs/specs/search.md): the folding and ranking
-- the professor's search matches with, in one place for every column and for
-- the query itself.
--   app_fold(text)              lower case, accents and ligatures dropped
--                               (unaccent), Arabic marks, tatweel and
--                               zero-width characters dropped,
--                               runs of white space made one, trimmed
--   app_match_rank(col, q)      0 col starts with q, 1 a word of col starts
--                               with q, 2 col contains q, NULL no match; both
--                               arguments already folded
-- No LIKE: strpos and starts_with take no pattern, so "%", "_" and "\" in the
-- query are ordinary characters. No trigram index: every read starts from the
-- owner's classes (classes_owner_idx) and the sets it scans are one
-- professor's, so the planner has no use for one (spec, "Cost").
-- unaccent is a trusted extension (PostgreSQL 13+), created like btree_gist
-- (00006). Additive. Down drops the two functions and leaves the extension.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;

-- +goose StatementBegin
CREATE FUNCTION app_fold(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT SET search_path = pg_catalog, public AS $$
  SELECT btrim(regexp_replace(
    lower(public.unaccent('public.unaccent'::regdictionary, regexp_replace(t, '[\u064B-\u065F\u0670\u0640\u200B-\u200F\u2060\uFEFF]', '', 'g'))),
    '\s+', ' ', 'g'))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_match_rank(col text, q text) RETURNS integer
LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, public AS $$
  SELECT CASE
    WHEN col IS NULL OR q IS NULL OR q = '' THEN NULL
    WHEN starts_with(col, q) THEN 0
    WHEN strpos(' ' || translate(col, '.-_@''/,', '       '), ' ' || translate(q, '.-_@''/,', '       ')) > 0 THEN 1
    WHEN strpos(col, q) > 0 THEN 2
  END
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_match_rank(text, text);
DROP FUNCTION app_fold(text);
