# Files service (M0-T21)

Code: `backend/internal/files` (`store.go`: `Store` + the S3/SigV4 implementation; `files.go`: routes, purposes, limits), logo routes in `backend/internal/orgs`, migration `00013_files.sql`, queries `internal/db/queries/files.sql`; web `web/src/api/files.ts`, logo card in `web/src/pages/OrgPage.tsx`; CSP in `web/nginx/security.conf`.

## Design
- File bytes never pass through the API. `POST /app/files` checks the purpose, the caller and the limits, records a `files` row and returns a **presigned PUT**; the browser sends the bytes straight to the bucket. Downloads are a `302` from `GET /app/files/{id}` (after authorization) to a **presigned GET** that expires after 5 minutes.
- **Storage:** any S3-compatible bucket `kourassa-files`: Cloudflare R2 (the target, gate G6), MinIO on CapRover (`https://kourassa-minio.captain-3.duckdns.org`, production storage until R2 exists), MinIO in development (`docker-compose.dev.yml`; `make db-up` creates the bucket). One `Store` interface, one implementation (`files.S3`): path-style URLs (`<endpoint>/<bucket>/<key>`), AWS Signature V4 in query-string form, no SDK dependency (the signer is checked against the AWS documentation's example signature).
- **Limits are enforced by the storage.** Presigned PUT cannot carry a POST policy's `content-length-range`, so the upload signs `content-length` (the exact size the client declared) and `content-type` (derived by the server from the extension) as SigV4 signed headers. The storage recomputes the signature from the headers actually sent: a body of any other length, or another `Content-Type`, gets `403 SignatureDoesNotMatch` and nothing is stored. `internal/files/store_test.go` proves it against MinIO (one byte more, one byte less, another type, a type with parameters; and an expired or tampered GET URL). For any other storage this is an assumption until the same tests pass against it: see the hard gate below.
- Object keys are server-made (`orgs/<org_id>/<file_id>`, later `professors/<account_id>/<file_id>`); the user's file name is stored in the row only and returned as `Content-Disposition` (images and PDF `inline`, everything else `attachment`; ASCII fallback plus `filename*=UTF-8''…`).
- **Not configured:** until `S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY_ID` and `S3_SECRET_ACCESS_KEY` are all set (a value starting with `CHANGE_ME` counts as unset), the API starts normally and `POST /app/files`, `GET /app/files/{id}` answer `503 files_not_configured` (the logo card shows a message). Setting only some of the four fails startup.

## Data
`files(id, owner_kind[org|professor], org_id NULL, owner_id, purpose, object_key UNIQUE, name, mime, size, sha256 NULL, ref_count, uploaded_at NULL, created_at)`.
- `owner_kind` says whom the file counts against: an org (`org_id` set; CHECK) or a professor (`org_id` NULL: course materials belong to the professor). `owner_id` is the uploading account.
- A row is created when the upload is signed; `uploaded_at` is set when a consumer first takes the file after checking the object in the bucket (size and type equal to the signed ones, `CheckUploaded`). Only uploaded files are downloadable and counted.
- `ref_count` counts the rows pointing at the file (`orgs.logo_file_id` now). Files at 0 (a replaced logo) and signed uploads that never arrived are deleted after a day (Unreferenced org files, M3-T19e).
- `sha256` is reserved (nullable, unused): R2 support for a signed checksum header is not relied on.
- `orgs.logo_file_id` and `accounts.photo_file_id` now have foreign keys to `files`.
- **RLS** (enabled and forced): `org_isolation` (`org_id = app_org_id()`), `owner_isolation` (`org_id IS NULL AND owner_id = app_account_id()`), `admin_read` (SELECT only, `app_role() = 'platform_admin'`: usage per org and per professor, ROADMAP 2.3). Admin writes happen in the URL org's scope (`app.org_id` set), like academic years. `kourassa_app` has `SELECT, INSERT` and `UPDATE (ref_count, uploaded_at)` only; no DELETE (the retention job will get its own grant).

## Limits
| Source | Size | Types |
|---|---|---|
| Env (defaults) | `UPLOAD_MAX_BYTES` (default 25 MiB, max 1 GiB) | `UPLOAD_TYPES` (default `pdf, doc, docx, xls, xlsx, ppt, pptx, odt, ods, odp, rtf, txt, csv, md, png, jpg, jpeg, gif, webp, zip, 7z, rar, tar, gz`; no video) |
| Org override (org settings, M0-T10) | `orgs.upload_max_bytes` | `orgs.upload_types` |
| Org logo | min(org/env size, 2 MiB) | `png, jpg, jpeg, webp` (fixed; no SVG, it can carry script) |
| Chat attachment (M8-T03a) | min(org/env size, 10 MiB) | the org's (or env) types |

The type is the file name's extension (lowercased); its `Content-Type` comes from a fixed table in `files.go` (unknown extensions: `application/octet-stream`). Professor files (later) use the env limits.

## API
| Route | Access | Behaviour |
|---|---|---|
| `POST /app/files` `{purpose, org_id?, name, size}` | Self + per-purpose check | `201 {file: {id, purpose, name, mime, size, url, created_at}, upload: {method: "PUT", url, headers: {"Content-Type"}, expires_at}}`. The upload URL lives 15 minutes; send `headers` verbatim (the browser adds `Content-Length` from the body). Purpose `org_logo`: platform admin only (`403` otherwise), `org_id` required (unknown org `404`). |
| `GET /app/files/{id}` | Self + per-file check | `302` to a presigned GET (5 minutes), `Cache-Control: private, max-age=60`. Org files: members of the active org; `org_logo` also the platform admin. Professor files: the owner. Another tenant's file, an unknown id or a file not uploaded yet: `404`. |
| Purpose `roster` (M1-T08) | Professor | CSV or XLSX up to 2 MiB in the active org; readable by the uploader only; the API reads it back with `Store.Open` to parse it (docs/specs/roster.md). |
| Purpose `profile_photo` (M1-T07a) | Student | png/jpg/jpeg/webp up to 1 MiB in the active org (resized to 256 px WebP, or JPEG, by the browser first); readable by the student, and by the org's professors while it is referenced (`ref_count > 0`), `404` for classmates; set with `PUT /app/me/photo` (docs/specs/profiles.md). |
| Purpose `chat_attachment` (M8-T03a) | Academic | `{purpose, channel_id, name, size}`: a file for a chat message, org-owned, in the active org; the org's types, min(org size, 10 MiB). `channel_id` is required (`400 invalid_channel_id`) and must be a channel the caller may send in now: readable by them (`404 not_found` otherwise), its switch on (`403 chat_disabled`, the owner too), the class not read-only (`409 class_read_only`); impersonation `403 read_only_impersonation`, the admin `403`. Sent once with `file_id` on a message; read only through that live message by whoever may read its channel, `404` for everyone else, the uploader included before the send and after the delete (docs/specs/chat.md, "Attachments (M8-T03a)"). |
| `GET /app/admin/files/usage` | Platform | `{orgs: [{org_id, files, bytes}], professors: [{account_id, files, bytes}]}`, uploaded files only, largest first, at most 1000 each. Works without storage configured. |
| `PUT /app/admin/orgs/{id}/logo` `{file_id}` | Platform | The file must be an `org_logo` file of this org (`400 invalid_file_id`) and be in the bucket (`409 upload_missing`, `409 upload_mismatch`). An archived org gets `409 org_archived` (here and when signing an `org_logo` upload), like a new invite: restore it first. Takes a reference, releases the previous logo's. Setting the current logo again changes nothing. `200 {org}`. |
| `DELETE /app/admin/orgs/{id}/logo` | Platform | Idempotent; releases the reference; allowed on an archived org. `200 {org}`. |

Errors of `POST /app/files`: `400 invalid_purpose`, `invalid_org_id`, `invalid_name` (1–255 characters after dropping any path, no control characters), `invalid_size`, `type_not_allowed`, `file_too_large`; `409 org_archived`; `503 files_not_configured`. Read-only impersonation cannot sign (`403 read_only_impersonation`) nor reach the admin logo routes; it can read the org's logo. The web shows `upload_refused` when the bucket answers an error.

## Audit
`org.logo_set` and `org.logo_removed` (`org_id`/`target_id` the org, meta `{file_id}`). Signing an upload is not audited (nothing is in use until a consumer takes it).

## Web
- Org settings page (`/admin/orgs/$orgId`): a "Logo" card above the form, saved immediately (not part of Save): preview (`<img src="/app/files/{id}">`) or placeholder, Choose/Replace, Remove, hint, the org's storage used. Type and size (empty and too large) are checked in the browser first (same rules as the server), then sign → PUT to the bucket (`credentials: 'omit'`) → set. Every server code above has a message in fr and ar.
- `Org` now carries `logo_file_id`.
- **CSP:** the web image's `FILES_ORIGIN` env (the bucket origin, same as the API's `S3_ENDPOINT`) is added to `img-src` and `connect-src`. Empty by default.

## Configuration the owner applies
The API needs the four `S3_*` values; the browser talks to the storage directly, so the web image needs its origin (`FILES_ORIGIN`, for the CSP) and the storage needs a CORS rule for the site. `S3_ENDPOINT` is an origin only (scheme and host, no path, no bucket); the API lowercases it and drops a default port, and `FILES_ORIGIN` must be the same string.

### MinIO on CapRover (current production storage)
- **API (`kourassa-api`):** `S3_ENDPOINT=https://kourassa-minio.captain-3.duckdns.org`, `S3_BUCKET=kourassa-files`, `S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY` of the **scoped user** `kourassa-api` (a policy limited to `kourassa-files`: get, put, head; **never the root key**). `S3_REGION` unset (`auto`); if `MINIO_REGION` is ever set on the MinIO server, `S3_REGION` must equal it (MinIO then refuses other regions in the signature).
- **Web (`kourassa-web`):** `FILES_ORIGIN=https://kourassa-minio.captain-3.duckdns.org`.
- **CORS:** MinIO's is server-wide, not per bucket: `MINIO_API_CORS_ALLOW_ORIGIN=https://kourassa-web.captain-3.duckdns.org` (comma-separate the final domain when it is bought).
- **Bucket private:** no anonymous policy (`mc anonymous get <alias>/kourassa-files` says `private`); every read goes through a presigned URL.
- **CapRover's nginx in front of MinIO:** the `Host` header must reach MinIO unchanged (CapRover's default `proxy_set_header Host $host`; a rewritten host breaks every signature), path-style requests (the default; no virtual-host buckets), and `client_max_body_size` at least `UPLOAD_MAX_BYTES` (25 MiB by default, or the largest org override), or nginx answers 413 before MinIO sees the upload. HTTPS on, WebSocket support not needed.

### Cloudflare R2 (gate G6, the target)
1. **R2 bucket** `kourassa-files` (private, the default) and an **API token** with *Object Read & Write* on that bucket only.
2. **API (`kourassa-api`):** `S3_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com`, `S3_BUCKET=kourassa-files`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`. `S3_REGION` unset (`auto`).
3. **Web (`kourassa-web`):** `FILES_ORIGIN=https://<account-id>.r2.cloudflarestorage.com`.
4. **Bucket CORS policy** (R2 → bucket → Settings → CORS policy):
   ```json
   [
     {
       "AllowedOrigins": ["https://kourassa-web.captain-3.duckdns.org"],
       "AllowedMethods": ["PUT", "GET", "HEAD"],
       "AllowedHeaders": ["content-type"],
       "ExposeHeaders": ["ETag"],
       "MaxAgeSeconds": 3600
     }
   ]
   ```
5. **Hard gate before production moves to R2:** run the storage tests against R2 and require them to pass:
   `S3_TEST_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com S3_TEST_BUCKET=kourassa-files S3_TEST_ACCESS_KEY_ID=… S3_TEST_SECRET_ACCESS_KEY=… go test ./internal/files -run 'Presigned' -v` (from `backend/`; writes a few small objects under `t/`; with `S3_TEST_BUCKET` set the bucket is not created). If R2 does not check the signed `content-length`, the size limit would only be checked by the browser and the API's declared size, and any client could store larger objects: do not switch until it passes (or the design changes, e.g. a size check before taking the file plus deletion of oversized objects). Run the same command once against the CapRover MinIO too.

## Tests
- `internal/files/store_test.go`: AWS signature example; storage refuses other size/type; GET works, expires, refuses tampering (MinIO; `S3_TEST_ENDPOINT`, set by `make backend-test` and the CI backend job, which starts MinIO; skipped locally when unset, fatal in CI).
- `internal/files/files_test.go`: the logo journey (sign, refused oversize body, upload, set, download as admin/professor/student, IDOR from the other org, usage, replace, remove, audit), limits incl. the org override, `503` when not configured, access rules.
- `internal/db/rls_test.go`: cross-tenant case for org files; professor-file and admin-read policies; column grants.
- `internal/files/files_test.go` also covers the archived-org refusal and impersonation (read allowed, writes refused).
- `e2e/tests/logo.spec.ts`: upload, display (image loaded from the bucket), remove, on the fixed `e2e-org`; skipped while the deployment answers `503 files_not_configured`. Each run leaves one small unreferenced object in the bucket.

## Justifications (M1-T21)
Purpose `justification`: a student's absence justification (PDF, PNG, JPG, WebP; 5 MB at most), in the active org. Read by the student who uploaded it and by the professor who owns the class of the justification that references it (checked in `HandleDownload` through `absence_justifications`); never by the org's other professors or the platform admin. See `docs/specs/attendance.md` (Absence justifications).

## Course files (M2-T04)
- Purpose `course_file`: **professor-owned** (`owner_kind = professor`, no org, object key `professors/{owner}/{id}`). A course uses it as a file item, or as an image in a page or the syllabus. They count in the professor's usage (the admin home and `GET /app/admin/files/usage`) once checked in.
- `course_files (course_id, owner_id, file_id)` (migration 00037, owner RLS) links a file to each course that uses it. `files.ref_count` counts those links, so a section copied to another course (M2-T09) shares the object.
  - Copying sections (M2-T09, `docs/specs/courses.md`) links the target course to every file the copied items use (file items, and images shown in copied pages), one more reference per newly linked course. The object is never duplicated.
- **Upload** (courses routes, not `POST /app/files`):
  1. `POST /app/courses/{id}/files {name, size, image?}` → `201 {file, upload}`. The limits are the env ones (`UPLOAD_MAX_BYTES`, `UPLOAD_TYPES`); an image takes the raster types and 10 MB.
  2. The browser sends the bytes to the bucket.
  3. `POST /app/courses/{id}/files/{fid}/confirm` → `200 {file}`. It checks the object (size and type as signed; `409 upload_missing` / `upload_mismatch`), marks it uploaded and links it to the course once (`ref_count + 1`, audit `course.file_added` `{file, bytes}`). It is idempotent, and an impersonation is refused.
- **Download** `GET /app/files/{id}` is allowed for:
  - the owner;
  - a **student who is an active member of a class of a course that uses the file**, in their active org. Professor files are invisible to students under RLS, so `app_course_file_for_student(file, account, org)` (SECURITY DEFINER, uploaded course files only) decides, and the API presigns from its row.
  - a **professor the course is shared with** (M10-T04a, any role, while the share is active): RLS shows them the row (`collaborator_read` on `files`, a professor `course_file` linked to a shared course) and `SharedCourseFileReader` checks the link to a course shared with them;
  - Anyone else gets `404`: another professor, a student outside the class, a removed member, another org's student. From M2-T06 the release settings narrow the students' access.
- Uploads (sign and confirm) are the owner's only (`403` for a collaborator). An edit collaborator's change that leaves a file unused does not release it: the hourly cleanup below does, in the owner's scope (`docs/specs/courses.md`, "Sharing with named professors").
- Tests: `internal/files/course_files_test.go` `TestCourseFiles` covers sign, confirm before and after the upload, idempotence and the reference count, image types, file items, the readers (the owner and a member get a presigned URL; an outsider, another professor and a removed member get 404), and the usage.

## Files of a copy from a shared course (M10-T04b)
Migration `00111_course_copy_shared.sql`; code `internal/courses/copy.go` (`copyFiles`), `internal/files/delete_job.go`; queries `course_copy.sql` (`SourceFileObjects`, `LockFileObjects`, `AdoptSourceFiles`, `OwnFilesByObject`).
- **One row per owner, one object shared.** A professor who copies sections or questions from a course shared with them (`docs/specs/courses.md`, "Copying from a shared course") gets **their own `files` row** for each source file the copies use: the same `object_key`, name, type, size and checksum, `owner_id` = the copier, uploaded at the copy. No bytes are copied. `object_key` is unique per owner (`UNIQUE (object_key, owner_id)`), so a professor holds at most one row per object, and a second copy reuses it.
- The copier's rows behave as their uploads: `course_files` links and `ref_count` per course of theirs, release and the hourly cleanup in their scope, their usage figure (professors have no storage quota; the usage counts the row's size).
- **The object stays while any row names it.** `files.delete_object` checks `app_file_object_in_use(key)` (SECURITY DEFINER, yes/no only) under a transaction advisory lock on the key and deletes the object only when no row is left, before releasing the lock. A copy takes the same locks (`LockFileObjects`, in key order) before it reads the source rows again and adds the copier's: either the copy sees the source row gone (`409 file_gone`, nothing written) or the job sees the copier's row and keeps the object.
- A copied page or prompt naming a source file outside the copy's mapping (edited mid-copy) is refused (`409 invalid_selection`, `docs/specs/courses.md`), so no copier's text keeps the owner's file id.
- Down migration fails while two rows share an object (they must go first, or a copier would lose files); roll it back only with the code, since `files.delete_object` calls `app_file_object_in_use`.
- Tests: `internal/files/course_copy_share_test.go`, `course_copy_share_more_test.go` (MinIO; the delete job directly, the reverse-direction reuse of the owner's row).

## Deleting files (owner, Round 102)
- **"Deleting a file deletes the real file in the bucket."** A course lets go of a file it no longer uses (`courses/release.go`):
  - when its file item is deleted, or the section or chapter holding it;
  - when a deleted page showed it as an image;
  - when it is taken out of a page's or the syllabus' **saved** text.
- "No longer uses" means no item of the course points to the file, and no page's text or the syllabus shows `/app/files/{id}`. The course's `course_files` link goes and `ref_count` drops (audit `course.file_removed` `{file, deleted}`).
- When no course uses the file any more, its row is deleted and a **`files.delete_object` job** is queued in the same transaction. The worker removes the object from the bucket and retries a failure (a missing object is fine), so the object goes exactly when the row does.
- A file another course still uses (a copied section, M2-T09) stays. An image uploaded into a draft that was never saved is not touched, since candidates come only from saved text and deleted items. Such an orphan link is left for the M3-T19 retention job.
- Migration 00039: `kourassa_app` may delete `course_files` rows, and only its own professor files with no reference left (a restrictive policy).
- **Classes and orgs (owner, Round 102):** a class's **definitive deletion** deletes the files tied to it from the bucket (its students' justifications, its roster imports). An org's definitive deletion deletes all its files (logo, photos, rosters, justifications, screenshots). **Archiving deletes nothing.** The class purge does it (M3-T19c, `docs/specs/classes.md`, Purge); no task deletes an org.
- Tests: `internal/files/course_files_test.go` `TestCourseFileDeletion` uses MinIO. It covers a file still used by another item kept, then its last item's delete removing the row, queuing the job and removing the object; an image taken out of a saved page; a page deleted with its image; an unsaved image kept; a section deleted with its chapter's file; an image taken out of the syllabus.

## Unreferenced org files (M3-T19e)
Code: `internal/files/cleanup.go` (`CleanUnreferenced`), migration `00062_unreferenced_files.sql` (definers `app_unreferenced_org_files`, ids and orgs only, and `app_delete_unreferenced_file`; indexes on the references).
- The sweeper task `files.clean_unreferenced` (hourly, `files.CleanEvery`) deletes each **org file** (`org_id` set) that nothing points to any more and that is older than 24 h (`files.UnreferencedGrace`: an upload is signed before the form that uses it is sent): a replaced logo or profile photo; a roster, a justification's file or a feedback screenshot uploaded and never used.
- "Points to": `orgs.logo_file_id`, `accounts.photo_file_id`, `roster_imports.file_id`, `absence_justifications.file_id`, `feedback.file_id`, `course_files.file_id`, and since M4 `lab_files.file_id`, `lab_exercises.file_id`, `lab_revision_files.file_id`, since M5 `assignment_revision_files.file_id`, since M8-T03a `chat_messages.file_id` (00093). Every file reference is a foreign key, so these are all of them; a table added later with a file reference must be added to both functions.
- Each file in its org's scope and its own transaction: `app_delete_unreferenced_file` checks it again under the file's row lock (a consumer that took it first keeps it; one taking it after fails on the missing row) and returns its key; a `files.delete_object` job is queued in the same transaction. Audit `file.removed` (no actor, the file's org, `{reason: "unreferenced"}`).
- Professors' course files are not touched here (their own cleanup, below).
- Open (review, accepted for now): a consumer using a file signed more than 24 h earlier may lose the race to the cleanup and get a 500 rather than `invalid_file_id`; a discarded roster import keeps its file (the import row still points to it) until the class is purged; the hourly scan reads every org file and its references (fine at pilot size).
- Tests: `internal/files/cleanup_test.go` (`TestUnreferencedOrgFiles`, MinIO: a replaced logo and another org's roster never imported deleted with their objects, audited in their orgs; the current logo, a student's photo, a recent upload and a course file kept; a feedback screenshot in use kept; a file taken between the listing and the delete kept by the re-check; the set of foreign keys to `files` is exactly the six the functions check; a second run does nothing).

## Unused course files (owner, Round 102)

Images uploaded into a page or the syllabus that is never saved are cleaned
up. The sweeper task `courses.clean_orphan_files` runs hourly
(`courses.CleanEvery`). After a 24 h grace (`courses.OrphanGrace`, enough for
a draft), it handles two cases, each in its owner's scope:

- A course's file link that no item and no saved page or syllabus text of
  that course uses is released like any unused file: the link goes, and once
  no course uses the file its row goes and `files.delete_object` removes the
  object.
- An upload signed but never confirmed is deleted, and its object is queued
  for deletion too.

Both cases are audited without an actor (`course.file_removed`,
`course.upload_abandoned`).
