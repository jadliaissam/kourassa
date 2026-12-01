# Student profile and institutional identity (M1-T07a)

Code: `backend/internal/profiles`, migration `00023_student_profiles.sql`, queries `internal/db/queries/profiles.sql`, template `internal/mailer/templates/institutional_email`; files purpose `profile_photo` in `internal/files`; web `web/src/auth/profile-api.ts`, `web/src/api/resize-image.ts`, `web/src/pages/StudentProfile.tsx` (on the Me tab, `/account`).

Rules (ROADMAP 2.4, PLAN Rounds 39 and 40): a student may add an Apogee/CNE ID and an institutional email at any time. The institutional email is verified by a code and is **never a login identifier** (login reads `accounts.email` only). Verified institutional emails are unique per org. Roster matching (M1-T09) confirms an ID; once confirmed, a change needs the professor's review.

## Data
- Name, phone and photo stay on `accounts` (`display_name`, `phone`, `photo_file_id`). Names (N-T01s, `docs/plans/NAMES.md`): `display_name` is the Latin-script name (required); `display_name_ar` the Arabic-script name (optional, migration 00157: `CHECK` 1–200 characters, an Arabic letter, no ASCII letter; `UPDATE` granted to `kourassa_app`). Only the account holder writes them (here, at signup and at invite acceptance).
- `student_profiles(account_id PK, org_id, institutional_id, institutional_id_confirmed_at, institutional_email, institutional_email_verified_at, updated_at)`, created on the first identity write. The ID is stored without spaces in upper case, 1 to 32 letters and digits (CHECK). `institutional_id_confirmed_at` is set by M1-T09 (a confirmed roster match or an approved review). The unique index `(org_id, lower(institutional_email)) WHERE institutional_email_verified_at IS NOT NULL` holds even where RLS hides the other student's row.
- `institutional_email_codes(id, org_id, account_id, email, code_hash, attempts, expires_at, used_at, created_at)`: a 6-digit code (SHA-256 of account, address and code), 30 minutes, 5 wrong tries (then no longer pending); a new code spends the old ones; at most 10 codes a day per student.
- `identity_reviews(id, org_id, account_id, old_institutional_id, new_institutional_id NULL = removal, status pending|approved|rejected|withdrawn, decided_by, decided_at, created_at)`: one pending request per student (partial unique index); asking again for another value replaces it (the same value again changes nothing). A withdrawal records the student as `decided_by`; only `approved` and `rejected` are the professor's.
- RLS: org isolation on the three tables plus a restrictive policy so a student's scope reaches only its own rows. `kourassa_app` has no DELETE on them.

## API (Student, active org)
| Route | Behaviour |
|---|---|
| `GET /app/me/profile` | `{profile: {display_name, display_name_ar, name_review, email, phone, photo_file_id, institutional_id, institutional_id_confirmed, institutional_email, pending_email, review, timezone}}`; `review` is `{new_institutional_id, created_at}` or null; `timezone` is the IANA zone of the student's org (M7-T09: the web shows the student's own dates in it). `display_name_ar` is null when unset; `name_review` is true when `display_name` holds an Arabic letter (a name from before the two fields: the page asks for the Latin name). |
| `PUT /app/me/profile` `{display_name, display_name_ar?, phone}` | Names by package `names` (NFC, trimmed, inner white space collapsed, at most 200 code points; control, bidi-format and zero-width characters refused): `display_name` Latin letters with their combining marks, space, `-`, `'`, `’`, `.`, at least one letter, full-width forms, `ª`, `º` and U+034F refused (`400 invalid_name` empty, too long or a hidden character; `name_not_latin` any other character, a digit or another script); checked only when it differs from the stored name, so an older name with Arabic letters does not block a phone change; `display_name_ar` Arabic letters (exactly the ranges of the database `CHECK`; no presentation forms) and marks, space, `-`, tatweel removed, at least one Arabic letter (`400 invalid_name_ar`, also for a value that is not a string or null; `name_ar_not_arabic`); absent keeps the stored one, `""` or `null` clears it. Phone optional, 6–20 digits, spaces, dots, dashes or brackets with an optional leading `+` (`""` removes it). `400 invalid_phone`. |
| `PUT /app/me/photo` `{file_id}` / `DELETE /app/me/photo` | A `profile_photo` file the student uploaded (`400 invalid_file_id`), present in the bucket (`409 upload_missing`, `upload_mismatch`). Takes a reference and releases the previous photo's; delete is idempotent. |
| `PUT /app/me/institutional-id` `{institutional_id}` | Unconfirmed: saved (`""` removes it). Confirmed: a different value (or `""`) opens or updates the review and the confirmed value stays; the confirmed value again withdraws the review. `400 invalid_institutional_id`. |
| `POST /app/me/institutional-email` `{email}` | `202 {profile}` with `pending_email`; sends the code (template `institutional_email`, the account's language). 1 per minute (`429 rate_limited`, `Retry-After`) and 10 per day (`429 codes_exhausted`). `400 invalid_email`. A verified address stays until the new one is confirmed. |
| `POST /app/me/institutional-email/verify` `{code}` | The pending address becomes the verified one. `400 wrong_code` (counts), `410 verify_expired`, `429 verify_locked` (20 wrong codes a day), `409 institutional_email_taken`. |
| `DELETE /app/me/institutional-email/pending` | Cancels the pending code; the verified address stays. |
| `DELETE /app/me/institutional-email` | Removes the verified address and any pending code. |

Every route answers `{profile}`. Professors and the admin get `403`; an impersonation reads and cannot write.

Audit (org set, target the account): `student.profile_updated` (meta `fields`: the names of the changed fields among `display_name`, `display_name_ar`, `phone`), `student.photo_set` (meta file_id), `student.photo_removed`, `student.institutional_id_set` (meta removed), `student.identity_review_requested` (meta review), `student.identity_review_withdrawn`, `student.institutional_email_verified`, `student.institutional_email_removed`. No personal values in the meta.

## Photo
Purpose `profile_photo` (`docs/specs/files.md`): students only, png/jpg/jpeg/webp, at most 1 MiB. The picker takes any image the browser can decode; `resize-image.ts` scales it to 256 px on its longer side and re-encodes it as WebP (ROADMAP 2.4), or as JPEG on white where the browser has no WebP encoder (Safari), which also drops the camera metadata. Readable by the student, and by the org's professors while it is the student's photo (a replaced or removed photo has no reference left and answers `404` to them); classmates and other orgs get `404`. Unreferenced objects stay in the bucket until the retention job (ROADMAP M3).

## Web
The Me tab (`/account` in the student shell) shows, above the devices: a Profile card (photo or initials, Ajouter/Changer/Retirer, name, phone, Enregistrer) and an Institutional identity card (the ID with "Confirmé par votre professeur" or the pending review; the institutional email: address → "Envoyer un code" → code → Vérifier, with Renvoyer and Annuler; once verified, Changer and Retirer).

## Not here
- The professor's view of reviews and their approval, and the roster match that confirms an ID: M1-T09 (`docs/specs/roster.md`, Matching).
- Password change, language and theme saved on the account, linked Google: M1-T07b.

## Tests
- `internal/profiles/profiles_test.go`: `TestProfileNames` (N-T01s: each script's errors, both saved, cleared when absent, `name_review`, the audit's `fields`, impersonation refused); journey (contact, ID normalization, code throttle, wrong and spaced codes, cancel keeps the verified address, audits, access), the institutional email is not a login (`TestInstitutionalEmailIsNotALogin`), unique per org (`TestInstitutionalEmailUniquePerOrg`), confirmed ID → review (`TestConfirmedIDChangeOpensReview`), photo (who signs, types and size, missing upload, another's file, references, who reads).
- `internal/db/rls_test.go`: the three tables in the cross-tenant harness.
- `web/src/pages/StudentProfile.test.tsx`; e2e `students.spec.ts` sets the ID and verifies an institutional email with the emailed code.
