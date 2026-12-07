-- A student's profile and institutional identity (M1-T07a): every query
-- names org_id.

-- The profile, with the account's name, phone and photo and the open review.
-- name: GetStudentProfile :one
SELECT a.id, a.display_name, a.display_name_ar, a.first_name, a.last_name, a.first_name_ar, a.last_name_ar, a.phone, a.photo_file_id, a.email,
       p.institutional_id, p.institutional_id_confirmed_at, p.institutional_email, p.institutional_email_verified_at,
       coalesce((SELECT c.email FROM institutional_email_codes c
                 WHERE c.account_id = a.id AND c.org_id = a.org_id AND c.used_at IS NULL AND c.expires_at > now() AND c.attempts < 5
                 ORDER BY c.created_at DESC LIMIT 1), '')::text AS pending_email,
       r.id AS review_id, r.new_institutional_id AS review_new_id, r.created_at AS review_created_at,
       o.timezone AS org_timezone
FROM accounts a
JOIN orgs o ON o.id = a.org_id
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = a.org_id
LEFT JOIN identity_reviews r ON r.account_id = a.id AND r.org_id = a.org_id AND r.status = 'pending'
WHERE a.id = @account_id AND a.org_id = @org_id;

-- The student's profile row, created when missing, locked for a change.
-- name: EnsureStudentProfile :exec
INSERT INTO student_profiles (account_id, org_id) VALUES (@account_id, @org_id)
ON CONFLICT (account_id) DO NOTHING;

-- name: LockStudentProfile :one
SELECT * FROM student_profiles WHERE account_id = @account_id AND org_id = @org_id FOR UPDATE;

-- name: SetStudentContact :one
UPDATE accounts SET display_name = @display_name, display_name_ar = sqlc.narg(display_name_ar), phone = sqlc.narg(phone),
       first_name = sqlc.narg(first_name), last_name = sqlc.narg(last_name),
       first_name_ar = sqlc.narg(first_name_ar), last_name_ar = sqlc.narg(last_name_ar)
WHERE id = @id AND org_id = @org_id
RETURNING *;

-- name: SetStudentPhoto :exec
UPDATE accounts SET photo_file_id = sqlc.narg(photo_file_id)
WHERE id = @id AND org_id = @org_id;

-- name: GetStudentPhotoForUpdate :one
SELECT photo_file_id FROM accounts WHERE id = @id AND org_id = @org_id FOR UPDATE;

-- name: SetInstitutionalID :exec
UPDATE student_profiles SET institutional_id = sqlc.narg(institutional_id), updated_at = now()
WHERE account_id = @account_id AND org_id = @org_id;

-- Opens (or replaces the value of) the student's review request.
-- name: UpsertIdentityReview :one
INSERT INTO identity_reviews (id, org_id, account_id, old_institutional_id, new_institutional_id)
VALUES (@id, @org_id, @account_id, @old_institutional_id, sqlc.narg(new_institutional_id))
ON CONFLICT (account_id) WHERE status = 'pending'
DO UPDATE SET new_institutional_id = EXCLUDED.new_institutional_id, created_at = now()
RETURNING *;

-- Back to the confirmed value: the open request is withdrawn.
-- name: WithdrawIdentityReview :execrows
UPDATE identity_reviews SET status = 'withdrawn', decided_by = @account_id, decided_at = now()
WHERE account_id = @account_id AND org_id = @org_id AND status = 'pending';

-- name: SetInstitutionalEmail :exec
UPDATE student_profiles SET institutional_email = sqlc.narg(institutional_email),
       institutional_email_verified_at = sqlc.narg(verified_at), updated_at = now()
WHERE account_id = @account_id AND org_id = @org_id;

-- name: SpendInstitutionalEmailCodes :exec
UPDATE institutional_email_codes SET used_at = now()
WHERE account_id = @account_id AND org_id = @org_id AND used_at IS NULL;

-- name: CreateInstitutionalEmailCode :exec
INSERT INTO institutional_email_codes (id, org_id, account_id, email, code_hash, expires_at)
VALUES (@id, @org_id, @account_id, @email, @code_hash, @expires_at);

-- name: RecentInstitutionalEmailCode :one
SELECT EXISTS (SELECT 1 FROM institutional_email_codes
               WHERE account_id = @account_id AND org_id = @org_id AND created_at > @since::timestamptz);

-- name: InstitutionalEmailAttemptsSince :one
SELECT coalesce(sum(attempts), 0)::integer FROM institutional_email_codes
WHERE account_id = @account_id AND org_id = @org_id AND created_at > @since::timestamptz;

-- name: OpenInstitutionalEmailCodeForUpdate :one
SELECT * FROM institutional_email_codes
WHERE account_id = @account_id AND org_id = @org_id AND used_at IS NULL AND expires_at > @now::timestamptz
ORDER BY created_at DESC LIMIT 1
FOR UPDATE;

-- name: CountInstitutionalEmailAttempt :exec
UPDATE institutional_email_codes SET attempts = attempts + 1 WHERE id = @id AND org_id = @org_id;

-- name: InstitutionalEmailCodesSince :one
SELECT count(*)::integer FROM institutional_email_codes
WHERE account_id = @account_id AND org_id = @org_id AND created_at > @since::timestamptz;

-- The new value of the student's open review (ErrNoRows: none).
-- name: OpenIdentityReview :one
SELECT new_institutional_id FROM identity_reviews
WHERE account_id = @account_id AND org_id = @org_id AND status = 'pending';
