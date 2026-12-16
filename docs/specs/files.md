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
| Org logo | min(org/env size, 512 KiB) (2 MiB before MD-T01s) | `png, jpg, jpeg, webp` (fixed; no SVG, it can carry script); decoded at set (Logos and banners below) |
| Logos and banners (MD-T01s) | logo min(org/env size, 512 KiB), banner min(org/env size, 1 MiB) | `png, jpg, jpeg, webp` (fixed, whatever `upload_types`) |
| Chat attachment (M8-T03a) | min(org/env size, 10 MiB) | the org's (or env) types |

The type is the file name's extension (lowercased); its `Content-Type` comes from a fixed table in `files.go` (unknown extensions: `application/octet-stream`). Professor files (later) use the env limits.

## API
| Route | Access | Behaviour |
|---|---|---|
| `POST /app/files` `{purpose, org_id?, name, size}` | Self + per-purpose check | `201 {file: {id, purpose, name, mime, size, url, created_at}, upload: {method: "PUT", url, headers: {"Content-Type"}, expires_at}}`. The upload URL lives 15 minutes; send `headers` verbatim (the browser adds `Content-Length` from the body). Purpose `org_logo`: platform admin only (`403` otherwise), `org_id` required (unknown org `404`). |
| `GET /app/files/{id}` | Self + per-file check | `302` to a presigned GET (5 minutes), `Cache-Control: private, max-age=60`. Org files: members of the active org; `org_logo` also the platform admin. Professor files: the owner. Another tenant's file, an unknown id or a file not uploaded yet: `404`. |
| Purpose `roster` (M1-T08) | Professor | CSV or XLSX up to 2 MiB in the active org; readable by the uploader only; the API reads it back with `Store.Open` to parse it (docs/specs/roster.md). |
| Purpose `roster_photo` | Professor | PNG, JPEG or WebP up to 10 MiB in the active org; readable by the uploader only; the AI worker reads it back to copy a printed class list (docs/specs/ai.md "Class list from a photo"). Nothing points to it, so the unreferenced cleanup deletes it after 24 h. |
| Purpose `profile_photo` (M1-T07a) | Student | png/jpg/jpeg/webp up to 1 MiB in the active org (resized to 256 px WebP, or JPEG, by the browser first); readable by the student, and by the org's professors while it is referenced (`ref_count > 0`), `404` for classmates; set with `PUT /app/me/photo` (docs/specs/profiles.md). |
| Purpose `chat_attachment` (M8-T03a) | Academic | `{purpose, channel_id, name, size}`: a file for a chat message, org-owned, in the active org; the org's types, min(org size, 10 MiB). `channel_id` is required (`400 invalid_channel_id`) and must be a channel the caller may send in now: readable by them (`404 not_found` otherwise), its switch on (`403 chat_disabled`, the owner too), the class not read-only (`409 class_read_only`); impersonation `403 read_only_impersonation`, the admin `403`. Sent once with `file_id` on a message; read only through that live message by whoever may read its channel, `404` for everyone else, the uploader included before the send and after the delete (docs/specs/chat.md, "Attachments (M8-T03a)"). |
| `GET /app/admin/files/usage` | Platform | `{orgs: [{org_id, files, bytes}], professors: [{account_id, files, bytes}]}`, uploaded files only, largest first, at most 1000 each. Works without storage configured. |
| `PUT /app/admin/orgs/{id}/logo` `{file_id}` | Platform | The file must be an `org_logo` file of this org (`400 invalid_file_id`) and be in the bucket (`409 upload_missing`, `409 upload_mismatch`). An archived org gets `409 org_archived` (here and when signing an `org_logo` upload), like a new invite: restore it first. Takes a reference, releases the previous logo's. Setting the current logo again changes nothing. `200 {org}`. |
| `DELETE /app/admin/orgs/{id}/logo` | Platform | Idempotent; releases the reference; allowed on an archived org. `200 {org}`. |

Errors of `POST /app/files`: `400 invalid_purpose`, `invalid_org_id`, `invalid_name` (1–255 characters after dropping any path, no control characters), `invalid_size`, `type_not_allowed`, `file_too_large`; `409 org_archived`; `503 files_not_configured`. Read-only impersonation cannot sign (`403 read_only_impersonation`) nor reach the admin logo routes; it can read the org's logo. The web shows `upload_refused` when the bucket answers an error.

## Audit
`org.logo_set` and `org.logo_removed` (`org_id`/`target_id` the org, meta `{file_id}`). Signing an upload is not audited (nothing is in use until a consumer takes it).

## Web
- **Logo and banner settings (MD-T02):** one card per slot (`ui/MediaCard`, lazy chunks only), saved as soon as an image is picked: the org page (above the form, with the org's storage used), the course page (content tab, after the syllabus; read-only previews for collaborators) and the class's Réglages tab (without its own image, the course's shows as "Logo du cours" / "Bannière du cours" with a link to the course; a read-only class and an archived org only allow removal). The browser processes the picked image first (`api/media-image.ts`): any image it decodes except SVG and GIF, refused over 20 MB before decoding; a logo fits inside 512 × 512 uncropped (WebP, else PNG, never flattened; under 64 px on its shorter side refused); a banner is centre-cropped to 3:1, at most 1500 × 500 and at least 900 × 300 (WebP, else JPEG on white). A result over the slot's size is shrunk (logo) or re-encoded at a lower quality (banner). Previews use the answer's `logo_url` / `banner_url`. Every code has a message in fr and ar.
- **Logo and banner display (MD-T03):** `ui/MediaImage` (in the app shell): decorative (`alt=""`), the box reserved before loading, `loading="lazy"` in lists, logos on a white bordered tile in both themes, banners 3:1 (4:1 on the student's class cards) at most 160 px high on phones; on a load error the image hides and the query that answered its URL is read again once (a fresh URL), then the empty state (nothing, or the header's building icon). Surfaces: the professor header's org button and switcher (`logo_url` of `GET /app/me/orgs`); the student header (the org's logo only: no student answer carries the org's name) and home (org banner, each card's class banner and logo); the student class page (logo beside the title; banner on the overview tab, or the page of a pending member); the professor's classes list and class page (banner on Aperçu); both course lists and the course page (banner on the content tab); the admin orgs list; join and signup (org logo, banner); invite acceptance (org logo and banner); the projector (org logo, class logo) and the sign-in sheet (org logo). The projector reads `GET /app/classes/{id}` for the class logo.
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
   `S3_TEST_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com S3_TEST_BUCKET=kourassa-files S3_TEST_ACCESS_KEY_ID=… S3_TEST_SECRET_ACCESS_KEY=… go test ./internal/files -run 'Presigned' -v` (from `backend/`; writes a few small objects under `t/`; with `S3_TEST_BUCKET` set the bucket is not created). If R2 does not check the signed `content-length`, the size limit would only be checked by the browser and the API's declared size, and any client could store larger objects: do not switch until it passes (or the design changes, e.g. a size check before taking the file plus deletion of oversized objects). Since MD-T01s the run also checks the logos' and banners' hour-bucketed GET with `response-cache-control` (`TestPresignedMediaGet`). Run the same command once against the CapRover MinIO too.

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
- "Points to": `orgs.logo_file_id`, `accounts.photo_file_id`, `roster_imports.file_id`, `absence_justifications.file_id`, `feedback.file_id`, `course_files.file_id`, and since M4 `lab_files.file_id`, `lab_exercises.file_id`, `lab_revision_files.file_id`, since M5 `assignment_revision_files.file_id`, since M8-T03a `chat_messages.file_id` (00093), since MD-T01s `orgs.banner_file_id`, `courses.logo_file_id`, `courses.banner_file_id`, `classes.logo_file_id`, `classes.banner_file_id` (00153). Every file reference is a foreign key, so these are all of them; a table added later with a file reference must be added to both functions.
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

From MD-T01s the second case also covers a course logo or banner upload
(`course_logo`, `course_banner`) signed and never set on a course.

## Logos and banners (MD-T01s)
Plan: `docs/plans/MEDIA.md` (decisions 1–13). Migration `00153_media.sql`; code `internal/files/media.go` (purposes, limits, image check, URLs, the class fallback), `internal/orgs` (banner), `internal/courses/media.go`, `internal/classes/media.go`; queries `orgs.sql`, `courses.sql`, `classes.sql`, `join.sql`, `students.sql`, `course_files.sql`.

### Data
- Six slots, each optional: `orgs.logo_file_id` (M0-T21) and `orgs.banner_file_id`, `courses.logo_file_id`, `courses.banner_file_id`, `classes.logo_file_id`, `classes.banner_file_id`. Nullable, foreign keys to `files` (added `NOT VALID`, then validated), partial indexes `WHERE … IS NOT NULL`. `kourassa_app` gets `UPDATE (logo_file_id, banner_file_id)` on `courses` and `classes` (it has `UPDATE` on all of `orgs`).
- Purposes and owners: `org_logo`, `org_banner` (org files, `orgs/{org}/{id}`, uploaded by the platform admin); `course_logo`, `course_banner` (professor files, `professors/{owner}/{id}`, the course's owner); `class_logo`, `class_banner` (org files of the class's org, uploaded by the class's owner). A slot holds only an uploaded file of its purpose, of the org (org), of the course's owner (course) or of the class's org uploaded by the class's owner (class), checked when it is set and again under the entity's row lock. `ref_count` counts the slots that point at the file.
- **Upload key and shown key.** A media upload is signed for `<its key>.upload` (the browser's presigned PUT covers that key only, for 15 minutes). When a slot takes the file, the server writes the bytes it checked to the file's own key (`orgs/{org}/{id}`, `professors/{owner}/{id}`), which no presigned PUT ever covers, points the row at it (`object_key`, `UPDATE` granted for this) and queues the upload key's object for deletion (`files.delete_object`). Sending other bytes with a still-valid PUT afterwards changes nothing that is shown; a PUT after that deletion leaves an orphan object that no row names (storage only, never served). An org logo set before MD-T01s already sits at its own key.
- Shown keys are always the server-made ones above, so a URL is signed from the slot's file id and the entity's org or course owner, without reading the `files` row (a collaborator or a student cannot read it under RLS anyway).
- Media are never copied: section and question copies, copies from a shared course and new classes do not take them.

### Limits and the image check
| Slot | Size (signed) | Checked at set |
|---|---|---|
| Logo | at most 512 KiB | each side 32–512 px |
| Banner | at most 1 MiB | width 900–1500 px, width / height within 1 % of 3 |

Types: `png`, `jpg`, `jpeg`, `webp` only (no SVG: script; no GIF: animation and size), whatever the org's `upload_types`. The browser resizes and re-encodes first (MD-T02); the server does not re-encode (Go has no WebP encoder), so a file sent around the browser keeps its metadata (staff's own, accepted).

The check runs whenever a slot takes a file that is not already in it: setting the slot's current file again skips it; a file set before MD-T01s (an org logo) is checked when it is set again into an empty slot or in place of another. After `CheckUploaded`, the API reads the object (at most its signed size, at most 1 MiB) and decodes it: the **header first** (`image.DecodeConfig`), so out-of-bounds dimensions are refused before any pixel is decoded (no decompression bomb), then the whole image. For a WebP, whose `DecodeConfig` reports the VP8X canvas, the API also reads the first VP8 or VP8L frame header: a frame whose size differs from the canvas, an animation or a file without a frame is refused before any decode. Formats: PNG, JPEG, WebP (`golang.org/x/image/webp`). Errors: `400 invalid_image` (not a PNG, JPEG or WebP image, a corrupt one, a WebP whose canvas and frame differ, or a format other than its extension's: HTML bytes named `.png`, a JPEG named `.png`), `400 image_dimensions` (outside the bounds above).

### Routes
| Route | Access | Behaviour |
|---|---|---|
| `POST /app/files` `{purpose: "org_banner", org_id, name, size}` | Platform | As `org_logo`: `201 {file, upload}`; `404` unknown org, `409 org_archived`. |
| `PUT /app/admin/orgs/{id}/banner` `{file_id}` | Platform | The logo's rules: an `org_banner` file of this org (`400 invalid_file_id`), in the bucket (`409 upload_missing`, `upload_mismatch`), the image check, `409 org_archived`. The same file again changes nothing. `200 {org}`. |
| `DELETE /app/admin/orgs/{id}/banner` | Platform | Idempotent, allowed on an archived org. `200 {org}`. |
| `POST /app/courses/{id}/media/{slot}/upload` `{name, size}` | Professor, the course's owner | `slot` is `logo` or `banner` (anything else `404 not_found`). `201 {file, upload}` (file purpose `course_<slot>`). A collaborator of any role `403 forbidden`; another professor or an unknown course `404 not_found`. |
| `PUT /app/courses/{id}/media/{slot}` `{file_id}` | Professor, owner | `file_id` is the owner's `course_<slot>` file (`400 invalid_file_id`); bucket and image checks. The previous file is released. The same file again changes nothing. `200 {course}` (as `GET /app/courses/{id}`'s course, without the counters). |
| `DELETE /app/courses/{id}/media/{slot}` | Professor, owner | Idempotent. `200 {course}`. |
| `POST /app/classes/{id}/media/{slot}/upload` `{name, size}` | Professor, the class's owner, active org | `201 {file, upload}` (file purpose `class_<slot>`, an org file of the class's org); `409 class_read_only`; another professor's class `404`. |
| `PUT /app/classes/{id}/media/{slot}` `{file_id}` | Professor, owner | `file_id` is a `class_<slot>` file of the class's org uploaded by the caller (`400 invalid_file_id`); bucket and image checks; `409 class_read_only` (checked again under the class's lock). `200 {class}`. |
| `DELETE /app/classes/{id}/media/{slot}` | Professor, owner | Idempotent, **allowed on a read-only class** (to take an unsuitable image down). `200 {class}`. |

Common errors: `400 invalid_name`, `invalid_size`, `type_not_allowed`, `file_too_large`, `invalid_file_id`, `invalid_image`, `image_dimensions`; `409 upload_missing`, `upload_mismatch`; `503 files_not_configured` (sign and set; a removal works without storage). Read-only impersonation reads everything and is refused every write (`403 read_only_impersonation`); students and the admin get `403` on the professor routes, professors and students on the admin ones.

### URLs in the answers
- A slot is shown through a **presigned GET in the entity's own answer** (`logo_url`, `banner_url`; `null` when the slot is empty or storage is not configured): whoever may read the entity sees its images, nobody else, and no per-image call is made. The URL is signed at the start of the current UTC hour, valid 2 hours, with `response-cache-control=private, max-age=3600` (`files.MediaURL`): the same URL for the whole hour, so the browser caches the image; a new one the next hour. It is a bearer URL: a removed image stays reachable for up to 2 h by whoever already holds its URL (decorative content only).
- **Orgs** (every admin org answer: list, get, create, update, archive, logo and banner routes): `banner_file_id` next to `logo_file_id`, and `logo_url`, `banner_url`.
- **Courses** (every course answer: `GET /app/courses` mine and `shared=1`, get, create, update, syllabus, the media routes): `logo_url`, `banner_url`.
- **Classes** (every professor class answer: list, get, create, every settings route, the media routes): its own `logo_url`, `banner_url`, and `media: {logo_url, logo_from, banner_url, banner_from}` after the fallback, per slot **class → course → none** (`*_from` is `"class"`, `"course"` or `null`, set only when the URL is). A class never falls back to the org's media.
- **Students:** `GET /app/me/classes` and `GET /app/me/classes/{id}` carry the same `media` per class. The class's own slots are read with the class; the course's through `app_member_class_media(p_org, p_account)` (SECURITY DEFINER: `class_id`, the course's owner and its two slots for the account's **pending or active** memberships in that org only; a removed or rejected member, another org's student and an outsider get no row). `POST /app/join`'s answer has no `media` (the home refetches its list).
- **`GET /app/me`** (every account answer): `active_org_logo_url`, `active_org_banner_url` (`null` without an active org).
- **`GET /app/me/orgs`:** each org's `logo_url`.
- **`POST /public/classes/lookup`** (join and signup pages): `class` adds `org_logo_url` and `banner_url`, the banner per slot class → course → **org** (the org is the context there); `app_class_by_join_code` (redefined) returns the media ids, only while joining is open.
- **`POST /public/invites/lookup`:** `invite` adds `org_logo_url`, `org_banner_url`; `app_invite_by_token` (redefined) returns the org's media ids.

### Cleanup, purge, usage
- Replacing or removing releases the old file's reference.
- Org and class media are org files: the hourly `files.clean_unreferenced` removes them once nothing uses them and their row is over 24 h old (the grace keys on the file's `created_at`, not on when it stopped being used: a replaced or removed file uploaded more than 24 h earlier goes at the next hourly run) (`app_unreferenced_org_files` and `app_delete_unreferenced_file` check the five new columns too). A class purge deletes the class row, so its media become unreferenced and that sweep takes them. They count in the org's usage.
- A set that checked an upload (the checked copy written at the file's own key) and was then refused or failed leaves the row at its upload key. Deleting a row at a `.upload` key, by any path, also removes that copy: the `files.delete_object` job for a `<key>.upload` also deletes `<key>` when no row names it (an adopted row does, so its copy stays).
- Course media are professor files: a release that leaves no reference deletes the row and queues `files.delete_object` in the same transaction (Round 102); an upload signed and never set goes with the unconfirmed course files (`courses.clean_orphan_files`, `course.upload_abandoned`). They count in the professor's usage.

### Audit and data rights
`org.banner_set`, `org.banner_removed` (meta `{file_id}`); `course.media_set`, `course.media_removed` (org_id NULL), `class.media_set`, `class.media_removed` (the class's org); meta `{slot, file_id}`: ids only. No realtime event: others see a change on their next read. Media are institutional content, not a student's data: not in the student export, untouched by a student's deletion or merge.

### Tests
`internal/files/media_test.go` (MinIO): sign, set, replace, remove per entity and slot; who may; the refusals (svg, gif, too large, HTML named `.png`, a 20000 × 20000 header, a wrong banner ratio, missing or mismatched upload, read-only class, archived org, removal allowed on both); the fallback in the professor's and the student's reads; a pending student sees media, a rejected or removed one, another org's student and an outsider do not; the join lookup only while joining is open; the invite lookup; the hour-bucketed URL; a re-PUT with the upload's presigned URL after the set not changing what is shown; the cleanup (a replaced class banner over 24 h old swept, a replaced course logo deleted with its object at once, an abandoned course-media upload removed, a purged class's media swept; `TestMediaCheckedCopySwept`: a checked copy whose set was refused leaves the bucket with its row, by the org sweep and by the course cleanup); audit meta. `internal/db/media_rls_test.go` `TestAdoptMediaFileScope`: `app_adopt_media_file` moves nothing for another org, another professor (also in the same org), no GUCs, a non-media purpose, a key that is not exactly the file's own key plus `.upload`, or a file already at its own key. `media_internal_test.go` `TestCheckImage` (each bound, the format mismatches, a 20000 × 20000 header, WebP canvas and frame mismatches); `store_test.go` `TestPresignedMediaGet` (in the R2 hard gate's `-run 'Presigned'`): the hour-bucketed URL is served with `Cache-Control: private, max-age=3600` and expires.
