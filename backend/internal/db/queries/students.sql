-- Student accounts (M1-T04a): signup, email verification, login lookup.

-- The class a join code opens (SECURITY DEFINER, migration 00021).
-- name: ClassByJoinCode :one
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id, d.class_title::text AS class_title,
       d.org_name::text AS org_name, d.professor_name::text AS professor_name,
       -- The media ids (MD-T01s, migration 00153), empty for none.
       coalesce(d.org_logo_file_id::text, '')::text AS org_logo_file_id,
       coalesce(d.org_banner_file_id::text, '')::text AS org_banner_file_id,
       coalesce(d.class_banner_file_id::text, '')::text AS class_banner_file_id,
       d.course_owner_id::uuid AS course_owner_id,
       coalesce(d.course_banner_file_id::text, '')::text AS course_banner_file_id
FROM app_class_by_join_code(@code::text) AS d (class_id, org_id, class_title, org_name, professor_name,
  org_logo_file_id, org_banner_file_id, class_banner_file_id, course_owner_id, course_banner_file_id);

-- The student accounts of an address across orgs (SECURITY DEFINER, 00021).
-- name: StudentLogins :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.org_name::text AS org_name,
       coalesce(d.password_hash, '')::text AS password_hash, d.status::text AS status
FROM app_student_logins(@email::text) AS d (id, org_id, org_name, password_hash, status);

-- name: CreateEmailVerification :one
INSERT INTO email_verifications (id, account_id, code_hash, token_hash, expires_at)
VALUES (@id, @account_id, @code_hash, @token_hash, @expires_at)
RETURNING *;

-- A new code spends the open ones; so does a successful verification.
-- name: SpendEmailVerifications :exec
UPDATE email_verifications SET used_at = @now WHERE account_id = @account_id AND used_at IS NULL;

-- The resend throttle: was a code sent since @since?
-- name: RecentEmailVerification :one
SELECT EXISTS (SELECT 1 FROM email_verifications WHERE account_id = @account_id AND created_at > @since) AS recent;

-- The account's open code, locked (attempts are counted).
-- name: OpenEmailVerificationForUpdate :one
SELECT * FROM email_verifications
WHERE account_id = @account_id AND used_at IS NULL AND expires_at > @now
ORDER BY created_at DESC LIMIT 1 FOR UPDATE;

-- Wrong codes of the account since @since, across its codes (the daily cap).
-- name: EmailVerificationAttemptsSince :one
SELECT coalesce(sum(attempts), 0)::integer FROM email_verifications WHERE account_id = @account_id AND created_at > @since;

-- name: CountEmailVerificationAttempt :exec
UPDATE email_verifications SET attempts = attempts + 1 WHERE id = @id;

-- name: EmailVerificationByToken :one
SELECT * FROM email_verifications WHERE token_hash = @token_hash;

-- name: EmailVerificationByTokenForUpdate :one
SELECT * FROM email_verifications WHERE token_hash = @token_hash FOR UPDATE;

-- name: MarkEmailVerified :one
-- scope-exempt: by primary key, in the account's own scope (account_update policy)
UPDATE accounts SET email_verified_at = coalesce(email_verified_at, @now) WHERE id = @id
RETURNING *;

-- Housekeeping (sweeper): a day after expiry nothing reads them.
-- name: DeleteOldEmailVerifications :execrows
DELETE FROM email_verifications WHERE expires_at < @before;
