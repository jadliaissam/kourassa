# Roster import (M1-T08)

Code: `backend/internal/roster` (`parse.go` CSV/XLSX reader, `mapping.go` mapping, suggestion and row checks, `roster.go` routes), migration `00017_roster.sql`, queries `internal/db/queries/roster.sql`; files purpose `roster` and `Store.Open` in `internal/files`; web `web/src/workspace/roster-api.ts`, `web/src/pages/RosterImport.tsx` (wizard and list), Students tab in `web/src/pages/ClassStudents.tsx`.

## Flow
1. The browser checks the file (`.csv` or `.xlsx`, 1 byte to 2 MiB) and uploads it through the files service, purpose `roster` (presigned PUT; the storage enforces size and type).
2. `POST /app/classes/{id}/roster-imports {file_id}`: the API checks the object in the bucket, **streams it back** (`files.Service.Open`, cut at the signed size), parses it outside any transaction, and stores the parsed sheet as a **draft import** (headers and cells). The answer has the headers, a 5-row sample, the row count and a **suggested mapping** from the headers (fr, ar, en names: Apogée, CNE, Massar, Nom, Prénom, Email/Courriel, Groupe TD, TP, Cours…), matched as whole words; a phone column is never taken for the ID.
3. The professor picks the columns: name (one column, or two: Nom + Prénom, joined), institutional ID, email, cours/TD/TP group columns. A name column and an ID or email column are required.
4. `…/preview {mapping}`: every row with its status (`new`, `update`, `error`) and errors, the counts, and the groups the file names that the class lacks.
5. `…/commit {mapping, create_groups}`: one transaction under the class lock. Rows with errors are **skipped** (never committed); the others create or update roster entries; unknown groups are created only with `create_groups` (otherwise `409 unknown_groups`). Group names match the class's existing groups case-insensitively (`td1` in the class takes `TD1` rows).
6. `…/discard`: drops a draft and releases its file reference.

## Parser caps (memory)
- File ≤ 2 MiB (`files.RosterMaxBytes`, below any org limit), read whole into memory (XLSX is a zip: it needs random access).
- XLSX: own reader on `archive/zip` + `encoding/xml`, no spreadsheet library. Each part is decompressed through a 16 MiB limit (a zip bomb stops there and is `roster_unreadable`) and walked token by token with a budget of 500 000 elements (cells, runs, rows: a row of millions of empty cells or a string of a million runs is `roster_too_large`, fast and in bounded memory); text is kept up to a cell's length while it is read; the shared strings table holds at most 100 000 strings; the first worksheet (through the workbook's relationships, else `sheet1.xml`) is read one row at a time, and rows without a value (formatting only, which Excel writes far below the data) are dropped and not counted. Cells: shared, inline and formula strings; numbers keep integers without exponent (`1.2345678E7` → `12345678`).
- CSV: UTF-8 only (a BOM is dropped; other encodings → `roster_encoding`, "save as CSV UTF-8 or upload the XLSX"); delimiter `;`, tab or `,` from the first line.
- At most 2 000 data rows and 20 columns (`roster_too_large`); cells are trimmed, inner whitespace folded, control and format characters (bidi overrides) dropped, cut at 200 characters; the kept cells total at most 2 MiB. Empty rows are ignored; the first non-empty row is the header.
- `TestFourHundredRowsWithinMemoryCap`: parsing a 400-row XLSX allocates under 8 MiB in total; `TestParseXLSXHostile` bounds the hostile cases.

## Row checks
`missing_name`, `name_too_long` (> 200), `missing_key` (no ID and no email), `invalid_id` (1–32 of letters, digits, `. _ / -`, starting with a letter or digit), `invalid_email`, `group_too_long` (> 50), `duplicate_id` and `duplicate_email` (a later row repeating one in the file), `conflicting_entry` (the ID belongs to one existing entry and the email to another, or an earlier row of the file already updates that entry). A row matching an existing entry by ID, else by email, is an `update`: the name is replaced; the ID, the email and each kind's group only when the file gives one (an empty or unmapped cell keeps the stored value); the claim is kept. Institutional IDs are stored and compared in upper case.

## Data
- `roster_imports(id, org_id, class_id, file_id, created_by, state[draft|committed|discarded], headers, rows, mapping, summary, created_at, committed_at)`; the file keeps a reference while the import exists (`ref_count`; discard releases it).
- `roster_entries(id, org_id, class_id, import_id, institutional_id, name, email, group_ids uuid[], claimed_by → class_members, state[active|removed], …)`: unique per class on the ID and on `lower(email)`; a member claims at most one entry (M1-T09 sets `claimed_by`).
- Org RLS on both. `kourassa_app`: `SELECT, INSERT` and column `UPDATE`s; no delete.

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `POST /app/files {purpose: "roster", name, size}` | Signs the upload in the active org (`org_id` optional, must be the active org). Professors only; students and the admin `403`. |
| `POST /app/classes/{id}/roster-imports {file_id}` | `201 {import: {id, file_name, headers, row_count, sample, mapping}}`. |
| `POST …/roster-imports/{importId}/preview {mapping}` | `200 {preview: {rows, counts, unknown_groups}}`. |
| `POST …/roster-imports/{importId}/commit {mapping, create_groups}` | `200 {summary: {created, updated, skipped, groups_created}}`; audit `class.roster_imported` (meta import and counts). |
| `POST …/roster-imports/{importId}/discard` | `204`. |
| `GET /app/classes/{id}/roster?cursor=&limit=` | `{entries: [{id, institutional_id, name, email, claimed, groups}], next, total, claimed}` by name (keyset on Postgres `lower(name)`, id). |

Errors: `400 invalid_file_id` (not a roster file this professor uploaded), `roster_unreadable`, `roster_encoding`, `roster_empty`, `roster_too_large`, `invalid_mapping`; `409 upload_missing`, `upload_mismatch`, `unknown_groups`, `import_closed`, `class_read_only`; `503 files_not_configured`. A roster file is downloadable by its uploader only (`404` for anyone else, even in the org). An impersonation reads the list and is refused imports.

## Web
Students tab: a switch "Inscrits" / "Liste officielle" and "Importer une liste". The wizard: file → columns (the suggested mapping prefilled, columns shown as `A · N° Apogée`) → "Vérifier" (counts, the rows that will not be imported with their reasons, the groups to create with a "Créer ces groupes" box that the import button waits for) → "Importer N étudiants" → toast with the counts. Closing before the import discards the draft. The list shows each entry's ID, email, groups and whether a student account claimed it (M1-T09).

## Tests
- `internal/roster/parse_test.go`: CSV (BOM, `;`, quotes, folding, Latin-1 refused, empty, too many rows, tabs), XLSX (shared/inline/number cells, gaps, bidi characters dropped, garbage, zip bomb, too wide), the 400-row memory check, suggestion, row checks.
- `internal/roster/roster_test.go` (in-memory store): the 400-row XLSX journey (suggested mapping, preview with the two malformed rows, `unknown_groups` until confirmed, summary, groups reused case-insensitively, entries listed, malformed rows absent, a second CSV import updating by ID, audits, discard); refusals (types and size, students and admin, missing upload, unreadable file, another professor's file) and IDOR for the other org's professor, a student and the admin; impersonation.
- `internal/db/rls_test.go`: `roster_imports`, `roster_entries`. `internal/files/store_test.go`: `Open` against MinIO.
- `web/src/pages/ClassStudents.test.tsx`: the wizard and the list.
