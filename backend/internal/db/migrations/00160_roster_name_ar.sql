-- Official lists in Latin and Arabic script (N-T05s, docs/plans/NAMES.md
-- decision 10). A roster entry keeps its name (the file's Latin-script name
-- columns, as before) and gains an optional Arabic-script name, written by
-- the import only (a mapped Arabic column). The check is the one of
-- accounts.display_name_ar (00157); the server's validation (package names)
-- is the stricter rule. Org RLS already covers the table (00017).
-- Additive. Down drops the column (its grant goes with it).

-- +goose Up
ALTER TABLE roster_entries ADD COLUMN name_ar text
  CONSTRAINT roster_entries_name_ar_check CHECK (
    length(name_ar) BETWEEN 1 AND 200
    AND name_ar ~ '[ؠ-ؿف-يٮ-ٯٱ-ۓەۮ-ۯۺ-ۼۿݐ-ݿࢠ-ࣉ]'
    AND name_ar !~ '[A-Za-z]');
GRANT UPDATE (name_ar) ON roster_entries TO kourassa_app;

-- +goose Down
ALTER TABLE roster_entries DROP COLUMN name_ar;
