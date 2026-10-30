# Academic years and semesters (M0-T11)

Code: `backend/internal/academic`, migration `00006_academic_years.sql`, queries `internal/db/queries/academic_years.sql`; web `web/src/admin/years-api.ts`, `period-ui.tsx`, `web/src/pages/{Years,Year,Semester}Page.tsx`.

## Data
- `academic_years(id, org_id, label, starts_on, ends_on)` and `semesters(id, org_id, year_id, label, starts_on, ends_on)`; dates are calendar days (`date`), ranges are inclusive. Composite FK `(year_id, org_id)`.
- Standard org RLS (`app_enable_org_rls`). The admin's requests run with `app.org_id` = the org in the URL, so an admin transaction sees one org only (no platform-admin clause in the policy).
- Overlaps are refused by exclusion constraints (`btree_gist`): years of one org (`academic_years_no_overlap`) and semesters of one year (`semesters_no_overlap`) may not share a day. A semester inside its year is checked by the service under `FOR UPDATE` on the year row.

## API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/admin/orgs/{orgId}/years` | Platform | `{years: [{id, label, starts_on, ends_on, semesters: [...]}]}`, newest year first, semesters by date; at most 100 years / 1000 semesters. Unknown org `404`. |
| `POST …/years`, `PUT …/years/{yearId}`, `DELETE …/years/{yearId}` | Platform | Body `{label, starts_on, ends_on}`. Delete `204`. |
| `POST …/years/{yearId}/semesters`, `PUT`/`DELETE …/semesters/{semesterId}` | Platform | Same body. |
| `GET /app/years` | Professor | The active org's years and semesters, read-only (`404` without an active org). Students and the admin get `403`. |

Errors: `400 invalid_label` (1–100 characters), `400 invalid_dates` (YYYY-MM-DD, start before end), `400 period_too_long` (a year ≤ 731 days, a semester ≤ 366), `409 year_overlap`, `409 semester_overlap`, `400 semester_outside_year`, `409 semesters_outside_year` (a year shrinking past its semesters), `409 year_has_semesters` (delete a year's semesters first). Ids of another org are `404`.

Audit: `academic_year.created|updated|deleted`, `semester.created|updated|deleted` (`org_id` set; meta: changed field names, and the year id for semesters). A save that changes nothing writes no row.

## Web (owner navigation rule, Round 75)
- Org page → "Années universitaires" → `/admin/orgs/$orgId/years`: table (label, period, semester count), create dialog → stays on the list.
- `/admin/orgs/$orgId/years/$yearId`: year form (save → stays on the year), delete (disabled while editing; refused with a message while it has semesters) → years list; semesters table, create dialog → stays on the year page (their list).
- `/admin/orgs/$orgId/years/$yearId/semesters/$semesterId`: semester form (save → stays), delete → the year page.
- Dates use native date inputs and are shown with the org-zone formatter as calendar days.
- After a delete the page navigates first and only then drops the item from the cache (no "not found" flash). Delete is disabled while the form has unsaved edits, and a year's delete confirmation is disabled while it has semesters.

## E2E
`e2e/tests/years.spec.ts` runs in its own fixed production org, slug `e2e-years` ("E2E Years"), created through the API on the first run and kept (so it does not interfere with the orgs journey archiving `e2e-org`). It clears any `E2E…` year a stopped run left, then creates, edits and deletes a year and a semester, leaving nothing behind except about five audit rows per run.
