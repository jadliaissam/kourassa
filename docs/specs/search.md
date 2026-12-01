# Global search (UX1-T02s)

Code: `backend/internal/search` (`search.go`, `search_test.go`), queries `backend/internal/db/queries/search.sql`, migration `00120_search.sql`. The header field, the ⌘K shortcut and the results popover are UX1-T02 (web, later). Plan: `docs/plans/UX.md`.

## What it is
One read for the professor: given a short text, the first matches among what they **already read through the existing screens**, grouped by kind. It adds no new access: every row comes from a class, course or roster the professor owns, in the org they are working in.

## Route
`GET /app/orgs/{org}/search?q=` (registered in `authz.Registry` as `authz.Professor`; read, no body).

- `{org}` must be the session's **active org**. Anything else is `404 not_found`: another org's id, an org the professor does not belong to, a malformed id. This is the same rule as every org-scoped read (`authz.Authorize`, `OrgData`). The web switches the active org before it searches in another one, as it does for every other call.
- Callers: a professor with an active membership in that org (the session's active org is re-checked against `org_memberships` on every request). The platform admin and students: `403 forbidden`. Anonymous: `401`.
- Impersonation: a read, so an admin impersonating the professor gets the professor's answer (the transaction is `READ ONLY`); the org of the impersonation is the active org.
- `Cache-Control: no-store`.

## `q`
- Trimmed, then NFC-normalised, then **counted in code points**: fewer than 3 (or absent) `400 q_too_short`; more than 100 `400 q_too_long`; text that is not UTF-8 or holds a NUL `400 invalid_q`. The **folded** query must also have at least 3 code points: a text that is only Arabic marks, tatweels or zero-width characters (or that folds to fewer than 3 characters, "ab" plus a zero-width space) is `400 q_too_short` too, so one rule explains both (checked in the database with the same `app_fold`: `FoldedQueryLength`). (Decided: a 400, not an empty answer, so the web can tell "too short" from "nothing found" and keep its popover in the right state.) The response echoes the normalised `q`.
- **Matching** is case-, accent- and Arabic-mark-insensitive. Both the column and the query go through the same SQL function `app_fold` (migration 00120): `unaccent` (ligatures included: "cœur" = "coeur"), lower case, Arabic tashkeel / dagger alef / tatweel and zero-width characters (U+200B to U+200F, U+2060, U+FEFF) removed, runs of white space made one. One definition in the database, none in Go, so they cannot drift. (`unaccent` was not enabled before; it is a trusted extension, created like `btree_gist` in 00006.) **Arabic letter variants (N-T03s, migration 00159):** `app_fold` also folds them one character to one (`أ إ آ ٱ` to `ا`, `ؤ` to `و`, `ئ ى ی` to `ي`, `ک` to `ك`, `ة` to `ه`), for titles, chat and names alike; one character to one keeps the chat highlighter's offsets.
- **Names (N-T03s, `docs/plans/NAMES.md` decisions 8 and 9):** a student matches on **both** name versions (`display_name`, `display_name_ar`) whatever the interface (an Arabic query in the French interface finds the Arabic name); the rank is the better of the two. `name` is the version shown in the request's language (`app_name`), `alt_name` the other one (`app_alt_name`), or `null` when the account has no Arabic name, so a hit on the hidden version is explained.
- **No LIKE.** Matching uses `starts_with` and `strpos`, which take no pattern, so `%`, `_` and `\` in `q` are ordinary characters (tested with decoys).

## Ranking
Per kind, each row's rank is the best over its searched columns (`app_match_rank`):

0. the column **starts with** `q`;
1. a **word** of the column starts with `q` (words split on space, `.`, `-`, `_`, `@`, `'`, `/`, `,`; so "ali" finds "Salma Ali" and "k.alaoui@…" finds "alaoui");
2. the column **contains** `q`.

Ties: students by name, then id; everything else by archived last (a class of the current term before an archived one), newest first, id. A stable order, no scores. **At most 5 hits per kind** (a hard `LIMIT 5`; no "more" count, no pagination: a search that finds more asks for a longer text).

## Response
`200`:
```
{ "q": "photon",
  "students":    [{id, name, alt_name|null, email, institutional_id|null, class_id, class_title, class_archived}],
  "assignments": [{id, title, state, class_id, class_title, class_archived}],
  "quizzes":     [{id, title, state, class_id, class_title, class_archived}],
  "labs":        [{id, title, kind, state, class_id, class_title, class_archived}],
  "materials":   [{id, title, kind, course_id, course_title, section_id, section_title}],
  "classes":     [{id, title, archived, course_title|null}] }
```
Every list is present and `[]` when empty (never `null`).

| Kind | Matches on | `id` is | Page it opens (web router) |
|---|---|---|---|
| students | display name, account email, Apogée / institutional ID | the **class member's** id | `classes/$classId/students/$memberId` |
| assignments | title | the assessment's id (= the assignment's) | `classes/$classId/assignments/$assignmentId` |
| quizzes | title | the assessment's id | `classes/$classId/quizzes/$quizId` |
| labs | title | the lab's id | `classes/$classId/labs/$labId` |
| materials | item title (pages, links and videos) | the item's id | `kind: "page"` and `"video"`: `courses/$courseId/items/$itemId` (the item page shows the editor, or the video); `"link"`: `courses/$courseId` (links have no item page, they are edited in the outline) |
| classes | class title | the class's id | `classes/$classId` |

All under `/w/$orgId/…` (the caller's own org). `state` is the one the class's own list shows: an assignment's own (`assignments.state`, `draft` or `open`: the assessment's own state stays `draft` for a manual column), a lab's (`draft`, `open`, `closed`), a quiz's stored state resolved with its window (`quizzes.Effective`: `draft`, `scheduled`, `open`, `closed`); `kind` of a lab is `live` or `normal`. Draft works are included (the professor edits them). No grades, no private notes (`class_members.professor_note`, `member_notes`), no snooze notes, no chat, no join code, no file names, no markdown bodies: only the names above. Bodies and notes are **not searched** either.

## Visibility rules (decisions)
- **Classes, assignments, quizzes, labs, students: the classes the caller owns** (`classes.owner_id`) **in the path's org** (`classes.org_id`). Another professor's class of the same org is never found; neither are classes of the caller's other orgs. Archived classes are included (the professor reads them) with `archived` / `class_archived: true`; a purged class no longer exists.
- **Students: active members of active accounts only.** A `pending`, `removed` or `rejected` member is not found, nor is an account `disabled` or `pending_deletion` (the same "who is evaluated" rule as the risk flags). A student in several of the caller's classes is **one** hit, in their non-archived class (the most recent join), else an archived one. The Apogée ID is shown as the class's member page shows it (confirmed or not); the student's phone and other profile fields are not.
- **Materials: items of kind `page`, `link` or `video` of the courses the caller owns** (`courses.owner_id`; a `file` item is left out, its title can be the uploaded file's name), as the Courses screen lists them: courses are professor-owned and not tied to an org (`db-tenancy.md`), so they are the same in every org of the professor. A course **shared with** the caller (collaborator, `course_collaborators`) is **out of scope**: the collaborator RLS policies would let the rows through, the explicit `owner_id` filter does not (tested both ways). A course with no class yet is searched too.
- **Not searched (out of scope here):** the caller's collaborator courses, questions of the bank, rubrics, announcements, chat, attendance sessions, and courses themselves (a class hit carries its course's title; searching course titles can come with the web task if wanted).

## Tenancy and authz
- Every query starts from `classes` filtered by **both** `owner_id` and `org_id` (or from `course_items` by `owner_id`) and runs in `db.InTx` with the caller's scope, `READ ONLY`: RLS (`org_isolation` on classes, members, assessments, labs, student profiles; `owner_isolation` and the collaborator policies on courses, sections, items) is the second check, not the only one. The scope lint (`db/scopelint_test.go`) covers the queries.
- `accounts` has a policy of its own (`account_select`: `org_id IS NULL OR org_id = app_org_id() OR id = app_account_id()`, so every professor and admin account is readable, and a student's only inside the scope's org). The query therefore does not rely on it: a student account is reached only through an active `class_members` row of the caller's class (org RLS), joined with `a.org_id = m.org_id` and kind `student`.
- Tests (`search_test.go`): each kind; Apogée, email and name; ranking tiers; accents, case, NFD input, Arabic marks; `%`, `_`, `\` literal; limit 5; `q` bounds; pending/removed/rejected members and disabled / pending-deletion accounts; a student in two classes; archived classes; **another professor of the same org** (both directions); **another org** (404 on A's path with B's cookie and on B's path with A's; no rows through their own org; a professor of both orgs sees only the path's org); student, platform admin and anonymous refused; impersonation reads; collaborator courses both ways; no note text returned or searched; the response's fields are an allow-list; the registry test (`authztest.CheckRegistry`, in `server`) covers the route.

## Cost
Seven statements in one `READ ONLY` transaction (the folded-length check, then students, assignments, quizzes, labs, classes, materials), a fixed number whatever the data (tested: the statement count is the same on a 300-member class as on an empty one; no N+1). Each search is bounded by `LIMIT 5` after a scan of **one professor's** rows (their classes by `classes_owner_idx`, then those classes' members, assessments and labs by their class indexes, their courses' items by `course_items_course_idx`). Measured on a class of 301 students, 200 quizzes and 41 classes: a median of about 12 ms through the handler.

**No trigram index and no stored folded column (decided), and the honest limit.** `app_fold` carries `SET search_path`, so the planner cannot inline it: it is called once per scanned row and column, and a trigram index on `app_fold(col)` could not narrow a scan that already starts from the professor's classes. Cost is linear in the member rows scanned: a reviewer's synthetic timing put it at about **1 s for 100,000 member rows** (50 classes of 2,000), which is near the stated scale (a class is at most 2,000 members), not far above it. Typical use (a few hundred to a few thousand rows) is tens of milliseconds. Cheap next steps if a professor's rosters make it slow: a persisted folded column on `accounts` (display name and email) and on the titles, kept by a trigger and indexed with `GIN (col gin_trgm_ops)` (`pg_trgm` is a trusted extension too), or dropping `SET search_path` from `app_fold` by schema-qualifying the calls so it inlines.

**Both name versions (N-T03s, measured):** the students query folds `display_name_ar` too (a second fold per member row with an Arabic name). On one class of 2,000 members, half with an Arabic name, as `kourassa_app` under RLS: about 110–145 ms per students query (no hit to many hits), against about 90–120 ms for the same query without the Arabic column (+~20%); the members list stays about 6 ms in either language. The stored folded column above remains the next step if this grows.

## Audit, rate limit, privacy
- **No audit entry:** a read of the professor's own data, like every other read; nothing is exported or changed. No query text is stored or logged.
- **No rate limit** of its own: none of the professor's reads has one (the chat send and the feedback form do), and the caller is an authenticated professor whose every row is their own. The web debounces; if abuse appears, a per-account limiter like the chat's (`auth.Limiter`) fits in front of the handler.
- Privacy: only names the professor already sees in their lists; student emails and Apogée IDs are shown to the professor as in the roster. The response is `no-store`.

## Migration `00120_search.sql` (additive)
`CREATE EXTENSION IF NOT EXISTS unaccent`, and two `IMMUTABLE` functions: `app_fold(text)` and `app_match_rank(col, q)` (both arguments folded; `NULL` for no match). No table, no index, no grant change (functions are executable by `kourassa_app` as by anyone). Down drops the two functions and leaves the extension. Rollback is redeploying the previous sha (the functions are unused by older code).

## Known limits
- Three tiers, no typo tolerance, no stemming. Arabic letter variants are folded since 00159 (N-T03s).
- Only the first 5 of each kind; a `more` flag is not returned.
- A student of an archived class only is found with `class_archived: true`; the web should say so.
- The professor's collaborator (shared) courses and their materials are not searched.
- The org in the path must be the active one; the web must switch before searching another org.

## For the web task (UX1-T02)
Call `GET /app/orgs/${orgId}/search?q=` after 3+ characters (debounced), render the six groups in the order of the response; links as in the table above; `class_title` is the subtitle of students, works and labs; a student's subtitle is the email; show `class_archived` / `archived` as a muted tag. A `400 q_too_short` is a state, not an error. Add `data-testid`s on the popover, each group and each hit.
