# Feedback from professors (M1-T24)

Code: `backend/internal/feedback`, migration `00020_feedback.sql`, queries `internal/db/queries/feedback.sql`, email template `internal/mailer/templates/feedback`, file purpose `feedback_screenshot` (`internal/files`); web `web/src/app/FeedbackDialog.tsx` (account menu), `web/src/pages/FeedbackPage.tsx` (`/admin/feedback`), `web/src/workspace/feedback-api.ts`.

## Data
- `feedback(id, org_id, account_id, page, app_sha, body, file_id, created_at, handled_at, handled_by)`: `page` 1–500 characters (the URL path and query the professor was on), `app_sha` the web build's revision (`VITE_REVISION`, `dev` locally; ≤ 64 of `[0-9A-Za-z._-]`), `body` 1–4000 characters (trimmed), `file_id` an optional screenshot.
- Org RLS (the professor's active org); `feedback_admin_read` lets the platform admin read every org's. Within the org, restrictive policies keep a row to its author and the platform admin (`feedback_own`: students and other professors neither read nor write it) and the handled state to the platform admin (`feedback_handled_admin`). `kourassa_app`: `SELECT, INSERT`, column `UPDATE (handled_at, handled_by)`; never deleted.

## API
| Route | Who | Behaviour |
|---|---|---|
| `POST /app/feedback` `{page, app_sha, body, file_id?}` | Professor (active org) | `201 {feedback: {id, created_at}}`. The screenshot must be a `feedback_screenshot` file the professor uploaded in the active org (`400 invalid_file_id`) and be in the bucket (`409 upload_missing`); it takes a reference. In the same transaction an email (template `feedback`) is queued to each active platform admin: org, author name and address, page, version, screenshot yes/no, the text and a link to `/admin/feedback`. Errors: `400 invalid_body`, `invalid_page`, `invalid_app_sha`; `429` with `Retry-After` past `FEEDBACK_RATE_PER_HOUR` (10) per professor (in process; only feedback actually stored counts: a refused or failed send gives its slot back). With no active platform admin nothing is emailed and a warning is logged. The email job holds the author's address and the text until it is sent (a dead job until the jobs prune), one copy per admin. Students, the admin and impersonations: `403`. |
| `POST /app/files` purpose `feedback_screenshot` | Professor | png, jpg, jpeg, webp up to 5 MiB (or the org's lower limit), in the active org. Read by its uploader and the platform admin. |
| `GET /app/admin/feedback?status=open\|all&cursor=` | Platform | `{feedback: [{id, org_id, org_name, author_id, author_name, author_email, page, app_sha, body, screenshot_url, created_at, handled_at}], next_cursor}`, newest first, 50 a page (keyset); `open` (default) leaves out the handled ones. `400 invalid_status`, `bad_cursor`. |
| `PUT /app/admin/feedback/{id}/handled` `{handled}` | Platform | `204`. Runs in the feedback's org scope; an unchanged state writes nothing. `404` for an unknown id, `400 invalid_handled` without `handled`. |

Audit: `feedback.handled`, `feedback.reopened` (org set, target the feedback). Sending is not audited (the row and the email are the record). The admin audit filter has a "Retours" family.

## Web
- Professors (not during an impersonation): "Envoyer un retour" in the account menu opens a dialog: the text (with the characters left), an optional screenshot (type and size checked in the browser first), and the current page shown. Sending uploads the screenshot (once: a retry reuses it), then posts with the page cut to 500 characters; a toast thanks them. Closing the dialog clears its errors. Every error code has a message in fr and ar.
- Admin: "Retours" in the admin navigation: tabs "À traiter" / "Tous", a card per feedback (author and address, org, date, text, page and version, "Voir la capture d’écran" opening the file), "Marquer traité" / "Rouvrir"; "Charger plus" for older ones.

## Tests
- `internal/feedback/feedback_test.go`: send with a screenshot (email data to the admin, reference taken, listed, the admin reads the screenshot and another org's professor does not); refusals (student, admin, impersonation, body, page, revision, another's or unknown file, missing upload, screenshot type and size, a student signing one, the hourly limit per professor, refused sends not counted); RLS in the org's scope (the author reads, a student or another account neither reads nor updates); a same-org student cannot download the screenshot; admin list (two orgs, 52 rows, cursor), handled and reopened (audited once), access.
- `internal/db/rls_test.go`: `feedback` in the cross-tenant harness.
- `web/src/pages/FeedbackPage.test.tsx`: send from the account menu (page, build, screenshot; a PDF refused in the browser), the rate limit message, a retry reusing the upload, no item for the admin, a student or an impersonated professor, the admin list, screenshot link, handled and the "Tous" tab.
