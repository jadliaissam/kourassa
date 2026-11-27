# Orgs (institutions) — admin console (M0-T10)

Code: `backend/internal/orgs`, queries in `internal/db/queries/orgs.sql`; web `web/src/admin/` and `web/src/pages/Orgs*.tsx`.

## API (all `authz.Platform`: the platform admin only; professors and students get 403)
| Route | Behaviour |
|---|---|
| `GET /app/admin/orgs?status=active\|archived\|all&limit=&cursor=` | `200 {orgs, next}`. Keyset pagination on `(lower(name), id)`, at most 50 per page; `next` is an opaque cursor, empty on the last page. Default status `active`. |
| `POST /app/admin/orgs` `{name, slug, timezone?, locale_default?}` | `201 {org}`. Defaults `Africa/Casablanca`, `fr`; the overrides start unset (`upload_*` and `grade_email_enabled` sent here are ignored: they are set in the settings form). |
| `GET /app/admin/orgs/{id}` | `200 {org}`; unknown or malformed id `404`. |
| `PUT /app/admin/orgs/{id}` | The whole settings object (`name, slug, timezone, locale_default, upload_max_bytes, upload_types, grade_email_enabled`). `200 {org}`. An archived org can still be edited. |
| `POST /app/admin/orgs/{id}/archive`, `/unarchive` | `200 {org}`; idempotent (a repeat changes nothing and is not audited). |
| `PUT /app/admin/orgs/{id}/logo` `{file_id}`, `DELETE /app/admin/orgs/{id}/logo` | Set or remove the logo (M0-T21, [`files.md`](files.md)). `200 {org}`; `org.logo_file_id` is in every org response. |
| `PUT /app/admin/orgs/{id}/banner` `{file_id}`, `DELETE /app/admin/orgs/{id}/banner` | Set or remove the banner (MD-T01s, [`files.md`](files.md) "Logos and banners"), the logo's rules. Every org response carries `banner_file_id`, `logo_url` and `banner_url` (hour-bucketed presigned GETs, `null` when unset or without storage). |

Validation errors are `400 invalid_<field>` (`invalid_name`, `invalid_slug`, `invalid_timezone`, `invalid_locale_default`, `invalid_upload_max_bytes`, `invalid_upload_types`); a slug already in use is `409 slug_taken`. The web form shows each under its field.

- **name**: trimmed, 1–200 characters. **slug**: lowercased, `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$` (the DB CHECK), unique. **timezone**: an IANA name Go can load (`time/tzdata` is embedded in the binary, imported by `cmd/kourassa`), not `Local`. **locale_default**: `fr` or `ar`.
- **upload_max_bytes**: 1 B – 1 GiB, or `null` for the server default (files service, M0-T21). **upload_types**: 1–50 file extensions (`pdf`, a leading dot and case are dropped, duplicates removed), or `null` for the default.
- **Archive** sets `archived_at` (first archive time kept); nothing else changes yet. What an archived org blocks (logins, invites) is decided by the tasks that add those features.

## Audit
`org.created`, `org.updated` (meta `{fields: [...]}`: the names of the changed settings, never their values), `org.archived`, `org.unarchived`, `org.logo_set`, `org.logo_removed`, `org.banner_set`, `org.banner_removed` (meta `{file_id}`); `org_id` and `target_id` are the org, `target_type` `org`. A save that changes nothing writes no row.

## Web
- `/admin/orgs` (status filter in `?status=`, "Afficher plus" pages), create dialog (the slug follows the name until edited; accents dropped; after creating, back to the list without filters, owner rule Round 75), `/admin/orgs/$orgId` settings form (size in MB, extensions comma-separated, empty = default; Save is enabled only when something changed) and archive with confirmation / restore. Both pages are lazy chunks.
- Logo and banner cards on the org settings page (MD-T02, [`files.md`](files.md) "Web").
- The orgs list shows each logo in the name cell (MD-T03, [`files.md`](files.md) "Web").
- Test ids: rows are keyed by slug (`orgs-table-row-<slug>`, `orgs-link-<slug>`).
- The settings form keeps the admin's draft across refetches; Save is enabled only while the draft differs from what is stored, Archive/Restore are disabled until it is saved or cancelled, and an untouched upload size is sent back in exact bytes (the field shows MB with two decimals).
- E2E (`e2e/tests/orgs.spec.ts`) reuses one org, slug `e2e-org`, on every run (found through the API across every page) so production does not fill up with test orgs; it is left active. Each run adds three audit rows for it (`org.updated`, `org.archived`, `org.unarchived`); the audit view (M0-T16) can filter that org out.
