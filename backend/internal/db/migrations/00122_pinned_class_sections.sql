-- The four class sections a professor pins in the phone class home's section
-- nav (UX2-T04, docs/specs/class-overview.md "Pinned sections"): a per-account
-- preference, so it follows the professor to every device. NULL (every
-- account before this, and one that never chose) means the web's default
-- four. The ids are checked by the handler against the class tabs; the CHECK
-- only keeps the shape (exactly four). Not part of prefs_saved_at: choosing
-- the sections says nothing about the language or theme. RLS is the account
-- table's (account_update: the account itself); additive, older binaries
-- never read the column. Down drops it.

-- +goose Up
ALTER TABLE accounts ADD COLUMN pinned_class_sections text[] CHECK (pinned_class_sections IS NULL OR cardinality(pinned_class_sections) = 4);
GRANT UPDATE (pinned_class_sections) ON accounts TO kourassa_app;

-- +goose Down
REVOKE UPDATE (pinned_class_sections) ON accounts FROM kourassa_app;
ALTER TABLE accounts DROP COLUMN pinned_class_sections;
