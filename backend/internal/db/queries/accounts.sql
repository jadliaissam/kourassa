-- name: CreateAccount :one
INSERT INTO accounts (id, kind, org_id, email, display_name)
VALUES (@id, @kind, sqlc.narg(org_id), @email, @display_name)
RETURNING *;

-- locale NULL keeps the column default (fr).
-- name: CreatePasswordAccount :one
-- The name parts (NM-T01s) are NULL when the client sent the full names only.
INSERT INTO accounts (id, kind, org_id, email, email_verified_at, password_hash, display_name, display_name_ar, locale,
                      first_name, last_name, first_name_ar, last_name_ar)
VALUES (@id, @kind, sqlc.narg(org_id), @email, sqlc.narg(email_verified_at), @password_hash, @display_name,
        sqlc.narg(display_name_ar), coalesce(sqlc.narg(locale)::text, 'fr'),
        sqlc.narg(first_name), sqlc.narg(last_name), sqlc.narg(first_name_ar), sqlc.narg(last_name_ar))
RETURNING *;

-- name: GetAccount :one
-- scope-exempt: by primary key; RLS limits it to the scope (global rows, the scoped org, the account itself)
SELECT * FROM accounts WHERE id = @id;

-- Professors and platform admins (org_id NULL). RLS lets these rows through
-- without a scope, which is what login needs.
-- name: GetGlobalAccountByEmail :one
SELECT * FROM accounts WHERE org_id IS NULL AND lower(email) = lower(@email);

-- name: GetGlobalAccountByGoogleSub :one
SELECT * FROM accounts WHERE org_id IS NULL AND google_sub = @google_sub::text;

-- Links a Google identity once: an account already linked is not touched.
-- name: LinkAccountGoogle :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself
UPDATE accounts SET google_sub = @google_sub::text WHERE id = @id AND google_sub IS NULL;

-- name: TouchAccountLastSeen :exec
-- scope-exempt: by primary key; the update policy limits it to the account itself or the scoped org
UPDATE accounts SET last_seen_at = @at WHERE id = @id;

-- name: SetAccountPassword :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET password_hash = @password_hash WHERE id = @id;

-- Session start: the account's status under a share lock, so a concurrent
-- deactivation (which updates the row) is ordered before or after it.
-- FOR NO KEY UPDATE, not FOR SHARE: the same transaction then updates the
-- row (last_seen_at), and two share holders upgrading at once deadlock (two
-- sign-ins of one account at the same moment). Concurrent sign-ins now take
-- turns; a deactivation still waits for them, and they for it.
-- name: LockAccountStatus :one
-- scope-exempt: by primary key, the session's own account (RLS: account_update via app_account_id)
SELECT status FROM accounts WHERE id = @id FOR NO KEY UPDATE;

-- The account's language and theme (M1-T07b): saved on the account, applied
-- at every sign-in. A NULL argument keeps the value.
-- name: SetAccountPreferences :one
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET locale = coalesce(sqlc.narg(locale), locale), theme = coalesce(sqlc.narg(theme), theme), prefs_saved_at = now()
WHERE id = @id
RETURNING locale, theme;

-- The four class sections the professor pins on the phone (UX2-T04). Not a
-- language/theme save: prefs_saved_at stays as it is.
-- name: SetAccountPinnedClassSections :one
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET pinned_class_sections = @sections::text[]
WHERE id = @id
RETURNING pinned_class_sections;

-- The account has the Android app (docs/specs/mobile.md "Install prompt"):
-- set once (the first date stays), or cleared.
-- name: SetAccountAppInstalled :one
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET app_installed_at = CASE WHEN @installed::bool THEN coalesce(app_installed_at, now()) END
WHERE id = @id
RETURNING app_installed_at;

-- A professor's own names (UX12-T07s; docs/plans/NAMES.md decision 3): the
-- Latin-script name and the optional Arabic-script one, with their parts
-- (NM-T01s; NULL when unset). Global accounts only.
-- name: SetProfessorNames :one
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET display_name = @display_name, display_name_ar = sqlc.narg(display_name_ar),
       first_name = sqlc.narg(first_name), last_name = sqlc.narg(last_name),
       first_name_ar = sqlc.narg(first_name_ar), last_name_ar = sqlc.narg(last_name_ar)
WHERE id = @id AND kind = 'professor' AND org_id IS NULL
RETURNING display_name, display_name_ar, first_name, last_name, first_name_ar, last_name_ar;

-- The password change (M1-T07b): only if the hash is still the one the
-- current password was checked against (a reset in between wins).
-- name: ChangeAccountPassword :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET password_hash = @new_hash WHERE id = @id AND password_hash = @old_hash;

-- Unlinks Google only while a password remains: an account keeps a way in.
-- name: UnlinkAccountGoogle :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself
UPDATE accounts SET google_sub = NULL WHERE id = @id AND google_sub IS NOT NULL AND password_hash IS NOT NULL;

-- name: SetFirstAccountPassword :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself
UPDATE accounts SET password_hash = @password_hash WHERE id = @id AND password_hash IS NULL;

-- An address never confirmed, now proven by Google: a password set by whoever
-- signed up with it is dropped.
-- name: ClaimUnverifiedAccount :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself
UPDATE accounts SET password_hash = NULL, email_verified_at = @now WHERE id = @id AND email_verified_at IS NULL;

-- A reset of an address never confirmed also drops its Google identity.
-- name: DropUnverifiedAccountGoogle :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself
UPDATE accounts SET google_sub = NULL WHERE id = @id AND google_sub IS NOT NULL AND email_verified_at IS NULL;
