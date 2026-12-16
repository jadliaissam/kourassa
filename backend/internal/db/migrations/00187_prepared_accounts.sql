-- Prepared student accounts (PA-T01s, docs/specs/roster.md "Accounts for
-- the list's remaining students"). A professor creates a student account
-- from an unclaimed row of the official list (name and email; the ID when
-- the row has one), so marks and attendance can be recorded for a student
-- who has not signed up. The account has no password and no email is sent:
-- its holder sets one with "forgot password" on the list's address (or
-- signs in with Google on it), which proves the address and claims it.
--
-- accounts.prepared_at: when a professor prepared the account (NULL for an
-- account its student made). Set at insert only: no UPDATE grant, so it
-- never changes. An account is still unclaimed while it has no password,
-- no Google identity and an unproven address; a professor of the class may
-- then merge it into the student's own account (studentmerge).

-- +goose Up
ALTER TABLE accounts ADD COLUMN prepared_at timestamptz;

-- +goose Down
ALTER TABLE accounts DROP COLUMN prepared_at;
