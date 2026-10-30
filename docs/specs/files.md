# Files service (M0-T21)

Code: `backend/internal/files` (`store.go`: `Store` + the S3/SigV4 implementation; `files.go`: routes, purposes, limits), logo routes in `backend/internal/orgs`, migration `00013_files.sql`, queries `internal/db/queries/files.sql`; web `web/src/api/files.ts`, logo card in `web/src/pages/OrgPage.tsx`; CSP in `web/nginx/security.conf`.

## Design
- File bytes never pass through the API. `POST /app/files` checks the purpose, the caller and the limits, records a `files` row and returns a **presigned PUT**; the browser sends the bytes straight to the bucket. Downloads are a `302` from `GET /app/files/{id}` (after authorization) to a **presigned GET** that expires after 5 minutes.
- **Storage:** Cloudflare R2 in production (bucket `kourassa-files`), MinIO in development (`docker-compose.dev.yml`; `make db-up` creates the bucket). One `Store` interface, one implementation (`files.S3`): path-style URLs (`<endpoint>/<bucket>/<key>`), AWS Signature V4 in query-string form, no SDK dependency (the signer is checked against the AWS documentation's example signature).
- **Limits are enforced by the storage.** Presigned PUT cannot carry a POST policy's `content-length-range`, so the upload signs `content-length` (the exact size the client declared) and `content-type` (derived by the server from the extension) as SigV4 signed headers. The storage recomputes the signature from the headers actually sent: a body of any other length, or another `Content-Type`, gets `403 SignatureDoesNotMatch` and nothing is stored. `internal/files/store_test.go` proves it against MinIO (one byte more, one byte less, another type, a type with parameters; and an expired or tampered GET URL).
- Object keys are server-made (`orgs/<org_id>/<file_id>`, later `professors/<account_id>/<file_id>`); the user's file name is stored in the row only and returned as `Content-Disposition` (images and PDF `inline`, everything else `attachment`; ASCII fallback plus `filename*=UTF-8''…`).
- **Not configured:** until `S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY_ID` and `S3_SECRET_ACCESS_KEY` are all set (a value starting with `CHANGE_ME` counts as unset), the API starts normally and `POST /app/files`, `GET /app/files/{id}` answer `503 files_not_configured` (the logo card shows a message). Setting only some of the four fails startup.

## Data
`files(id, owner_kind[org|professor], org_id NULL, owner_id, purpose, object_key UNIQUE, name, mime, size, sha256 NULL, ref_count, uploaded_at NULL, created_at)`.
- `owner_kind` says whom the file counts against: an org (`org_id` set; CHECK) or a professor (`org_id` NULL: course materials belong to the professor). `owner_id` is the uploading account.
- A row is created when the upload is signed; `uploaded_at` is set when a consumer first takes the file after checking the object in the bucket (size and type equal to the signed ones, `CheckUploaded`). Only uploaded files are downloadable and counted.
- `ref_count` counts the rows pointing at the file (`orgs.logo_file_id` now). Files at 0 (a replaced logo) and signed uploads that never arrived stay until a later retention job purges unreferenced objects (ROADMAP M3 retention).
- `sha256` is reserved (nullable, unused): R2 support for a signed checksum header is not relied on.
- `orgs.logo_file_id` and `accounts.photo_file_id` now have foreign keys to `files`.
- **RLS** (enabled and forced): `org_isolation` (`org_id = app_org_id()`), `owner_isolation` (`org_id IS NULL AND owner_id = app_account_id()`), `admin_read` (SELECT only, `app_role() = 'platform_admin'`: usage per org and per professor, ROADMAP 2.3). Admin writes happen in the URL org's scope (`app.org_id` set), like academic years. `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE (ref_count, uploaded_at)` only.

## Limits
| Source | Size | Types |
|---|---|---|
| Env (defaults) | `UPLOAD_MAX_BYTES` (default 25 MiB, max 1 GiB) | `UPLOAD_TYPES` (default `pdf, doc, docx, xls, xlsx, ppt, pptx, odt, ods, odp, rtf, txt, csv, md, png, jpg, jpeg, gif, webp, zip, 7z, rar, tar, gz`; no video) |
| Org override (org settings, M0-T10) | `orgs.upload_max_bytes` | `orgs.upload_types` |
| Org logo | min(org/env size, 2 MiB) | `png, jpg, jpeg, webp` (fixed; no SVG, it can carry script) |

The type is the file name's extension (lowercased); its `Content-Type` comes from a fixed table in `files.go` (unknown extensions: `application/octet-stream`). Professor files (later) use the env limits.

## API
| Route | Access | Behaviour |
|---|---|---|
| `POST /app/files` `{purpose, org_id?, name, size}` | Self + per-purpose check | `201 {file: {id, purpose, name, mime, size, url, created_at}, upload: {method: "PUT", url, headers: {"Content-Type"}, expires_at}}`. The upload URL lives 15 minutes; send `headers` verbatim (the browser adds `Content-Length` from the body). Purpose `org_logo`: platform admin only (`403` otherwise), `org_id` required (unknown org `404`). |
| `GET /app/files/{id}` | Self + per-file check | `302` to a presigned GET (5 minutes), `Cache-Control: private, max-age=60`. Org files: members of the active org; `org_logo` also the platform admin. Professor files: the owner. Another tenant's file, an unknown id or a file not uploaded yet: `404`. |
| `GET /app/admin/files/usage` | Platform | `{orgs: [{org_id, files, bytes}], professors: [{account_id, files, bytes}]}`, uploaded files only, largest first, at most 1000 each. Works without storage configured. |
| `PUT /app/admin/orgs/{id}/logo` `{file_id}` | Platform | The file must be an `org_logo` file of this org (`400 invalid_file_id`) and be in the bucket (`409 upload_missing`, `409 upload_mismatch`). Takes a reference, releases the previous logo's. Setting the current logo again changes nothing. `200 {org}`. |
| `DELETE /app/admin/orgs/{id}/logo` | Platform | Idempotent; releases the reference. `200 {org}`. |

Errors of `POST /app/files`: `400 invalid_purpose`, `invalid_org_id`, `invalid_name` (1–255 characters after dropping any path, no control characters), `invalid_size`, `type_not_allowed`, `file_too_large`; `503 files_not_configured`. The web shows `upload_refused` when the bucket answers an error.

## Audit
`org.logo_set` and `org.logo_removed` (`org_id`/`target_id` the org, meta `{file_id}`). Signing an upload is not audited (nothing is in use until a consumer takes it).

## Web
- Org settings page (`/admin/orgs/$orgId`): a "Logo" card above the form, saved immediately (not part of Save): preview (`<img src="/app/files/{id}">`) or placeholder, Choose/Replace, Remove, hint, the org's storage used. Type and size are checked in the browser first (same rules as the server), then sign → PUT to the bucket (`credentials: 'omit'`) → set.
- `Org` now carries `logo_file_id`.
- **CSP:** the web image's `FILES_ORIGIN` env (the bucket origin, same as the API's `S3_ENDPOINT`) is added to `img-src` and `connect-src`. Empty by default.

## Configuration the owner applies (gate G6)
1. **R2 bucket** `kourassa-files` and an **API token** with *Object Read & Write* on that bucket only.
2. **CapRover `kourassa-api` env:** `S3_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com`, `S3_BUCKET=kourassa-files`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` (replace the `CHANGE_ME` values). `S3_REGION` stays unset (`auto`). Optional: `UPLOAD_MAX_BYTES`, `UPLOAD_TYPES`.
3. **CapRover `kourassa-web` env:** `FILES_ORIGIN=https://<account-id>.r2.cloudflarestorage.com` (without it the browser blocks the upload and the logo).
4. **Bucket CORS policy** (R2 → bucket → Settings → CORS policy), with the site's origin (add the final domain when it is bought):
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
5. **Check R2 enforces the signed size and type** (the storage tests ran against MinIO): from `backend/`,
   `S3_TEST_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com S3_TEST_BUCKET=kourassa-files S3_TEST_ACCESS_KEY_ID=… S3_TEST_SECRET_ACCESS_KEY=… go test ./internal/files -run 'Presigned' -v`
   (writes a few small objects under `t/`; with `S3_TEST_BUCKET` set the bucket is not created).

## Tests
- `internal/files/store_test.go`: AWS signature example; storage refuses other size/type; GET works, expires, refuses tampering (MinIO; `S3_TEST_ENDPOINT`, set by `make backend-test` and the CI backend job, which starts MinIO; skipped locally when unset, fatal in CI).
- `internal/files/files_test.go`: the logo journey (sign, refused oversize body, upload, set, download as admin/professor/student, IDOR from the other org, usage, replace, remove, audit), limits incl. the org override, `503` when not configured, access rules.
- `internal/db/rls_test.go`: cross-tenant case for org files; professor-file and admin-read policies; column grants.
- `e2e/tests/logo.spec.ts`: upload, display (image loaded from the bucket), remove, on the fixed `e2e-org`; skipped while the deployment answers `503 files_not_configured`. Each run leaves one small unreferenced object in the bucket.
