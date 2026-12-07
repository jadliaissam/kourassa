# Names in Latin and Arabic script (owner, 2026-11-27)

**Postponed (owner, 2026-11-28):** not part of the second release.
**Resumed (owner, 2026-12-01):** started with N-T01s (migration `00157`).

Owner request: "allow the user to enter their name in both arabic and french,
the name is displayed in whatever language is currently used in the system".

The owner left the design to the controller. Every decision below is
**delegated** (controller, 2026-11-27); the owner may overturn any of them.
It covers people (accounts and official-list entries). Organisation names in
Arabic stay in the STATUS `FUTURE` row of 2026-11-22, whose person part this
plan replaces.

## Today
- One name per person: `accounts.display_name` (text, 1–200, `NOT NULL`,
  migration 00002), any script. Only its owner changes it (`PUT
  /app/me/profile`); it is set at student signup (`name`), professor invite
  acceptance (`display_name`, 1–100) and in seeds. Nobody else edits it.
- Official lists: `roster_entries.name` (1–200, one column or Nom + Prénom
  joined, `roster/mapping.go`). Members and entries are matched by
  institutional ID or email only, never by name (M1-T09); a name only raises a
  `near_match` in the import preview.
- About 170 uses in 36 query files: selects, `ORDER BY lower(display_name), id`
  with keyset cursors carrying the database value (members, materials, roster
  and others), `lower(..) LIKE` look-ups (admin professors, PhD, projects,
  student merge) and the folded search (`app_fold`, 00120: Arabic marks,
  tatweel and zero-width characters dropped, letter variants not folded;
  `search.md` "Known limits"). The chat highlighter folds each character
  through `app_fold`.
- Names leave the app in: emails (`professor` in `grades_published`,
  `join_*`, `justification_*`, `roster_invite`; rendered in the recipient's
  `accounts.locale`, the data stored in the job), socket payloads (chat
  unread/typing `name`, projector ticker `TickerName`), the grades and
  attendance exports (`lang=fr|ar`), the student's data export, the
  grading-suggestion pseudonymizer (`backend/internal/ai/pseudo.go`), the
  deletion confirmation (the name as typed) and the "former" tombstone
  (`'Ancien étudiant #' || n`, `app_purge_student`, last defined in 00148).
  Notifications store no names; the iCal feed carries none; the sign-in sheet
  is a web page.
- Locale: the web uses the `kourassa-locale` cookie (same origin as `/app`, so
  every API request and socket upgrade carries it), applies `accounts.locale`
  at sign-in and saves it on switch (`PUT /app/me/preferences`). The server
  knows `accounts.locale` and nothing per request.

## Decisions (delegated)
1. **Fields.** `accounts.display_name` stays the **Latin-script name**
   (labelled "Nom (lettres latines)"), required. New `accounts.display_name_ar`
   is the **Arabic-script name**, optional (nullable). One full name per
   script, as today (no first/last split). Reason: Moroccan official lists and
   documents always carry the Latin form, foreign staff have no Arabic form,
   `NOT NULL` stays (no nullable churn in every generated type) and the
   migration is additive. Same pair on official lists: `roster_entries.name`
   (required, as today) and new `roster_entries.name_ar` (nullable).
   **Overridden for accounts (owner, 2026-12-07; NM-T01s, migration
   `00170`):** "you put only one field for the whole name where it should be
   4 fields: 2 for French (first and last name) and 2 for Arabic (first and
   last)". Accounts gain `first_name`, `last_name` (Latin script, both
   required once sent) and `first_name_ar`, `last_name_ar` (Arabic script,
   optional, both or neither), nullable, 1–100 code points each.
   `display_name` and `display_name_ar` stay as the composed full names
   (`{first} {last}`), written with the parts in the same statement by every
   writer (signup, invite acceptance, `PUT /app/me/profile`,
   `PUT /app/me/name`), so every read, sort, search, export and shown-name
   query is unchanged. Existing accounts keep their full names; their parts
   stay null until the holder saves the name (no split guessed in the
   database; the web proposes one). A body without the part keys is handled
   as before and stores no part. Official lists keep one name per script.
   Rules and codes: `docs/specs/profiles.md` "Name parts".
2. **Shown name.** Arabic interface: `display_name_ar`, else `display_name`.
   French interface: `display_name` always. The other version is shown as a
   secondary line only where identity matters (decision 9).
3. **Who edits.** Only the account holder, on the profile page, at signup and
   at invite acceptance (both fields, Arabic marked optional). Professors and
   the admin never edit an account's name (in the accounts release a student
   account spans institutions). Official-list names are the institution's and
   change only by import; they never overwrite an account's name.
4. **Validation** (one Go package `names`, used by every writer): NFC, trim,
   inner white space collapsed, control, bidi-format and zero-width characters
   refused (`400 invalid_name` / `invalid_name_ar`, also for empty or over 200
   code points).
   - Latin field: letters of the Latin script with their combining marks,
     space, `-`, `'`, `’`, `.`; at least one letter; any other script or a
     digit is `400 name_not_latin`.
   - Arabic field: letters and marks (tashkeel) of the Arabic script, space,
     `-`; tatweel removed at save; at least one Arabic letter; Latin letters or
     digits are `400 name_ar_not_arabic`. `""` clears it; absent keeps it
     on the profile (signup and invite: absent means none).
   - The database adds `CHECK (length 1–200 AND an Arabic letter AND no ASCII
     letter)` on `display_name_ar` only: a script `CHECK` on `display_name`
     would fail any later update of a legacy row.
   - Official-list cells keep today's cleaning only (no script check: the
     institution's text is stored as written).
5. **How the server picks.** Each request gets a locale: the route's own
   `lang` parameter (exports), else the `kourassa-locale` cookie, else the
   signed-in account's `accounts.locale`, else `Accept-Language`, else `fr`.
   It travels in `db.Scope.Locale` and `InTx` sets it as `app.locale` with the
   other scope settings. A SQL function `app_name(fr, ar)` (`STABLE`, no `SET`
   clause so it inlines, `pg_catalog.current_setting('app.locale', true)`,
   unset means `fr`) returns the shown name. Read queries replace
   `a.display_name` with `app_name(a.display_name, a.display_name_ar) AS
   display_name`: the JSON shapes and the web's lists stay as they are.
   Exceptions that return **both stored fields**: the own account
   (`/app/me`, `/app/me/profile`, the login answers), the data export, and
   anything built for someone other than the requester (decision 7).
6. **Sorting and paging.** Lists sort by `lower(app_name(..)), id`, i.e. by the
   shown name in the viewer's language (a fallback Latin name sorts among the
   Arabic ones by code point). Keyset cursors carry the locale; a cursor from
   the other locale is `400 bad_cursor` (the existing cursor error). On a
   language switch the web calls `queryClient.resetQueries()` (not
   invalidate: infinite lists would refetch with the old cursors). Collation
   stays the database default; ICU collations are a follow-up.
7. **Outputs to others.**
   - Emails: the query selects both columns and Go picks with
     `names.Pick(fr, ar, recipient's accounts.locale)`, as the template's
     language is picked today. The picked name stays in the queued job
     (accepted, as today).
   - Socket payloads (one payload, many viewers): keep `name` (Latin, so an
     open old tab still shows a name) and add `name_ar` (or `null`); the web
     picks with `personName()`. Projector ticker: `TickerName` of each.
   - Exports (grades, attendance, roster): two columns, the export language's
     version first ("Nom" / "Nom en arabe"; "الاسم" / "الاسم بالحروف
     اللاتينية"), rows sorted by it, formula-escaped as today.
   - Student data export: both fields (personal data). Notifications keep
     storing no name.
8. **Search and look-ups** match **both** versions whatever the interface
   (an Arabic query in the French interface finds the Arabic name). ⌘K and the
   chat's people search: `app_fold` on both columns, rank the better of the
   two. `app_fold` also folds Arabic letter variants one character to one
   (`أ إ آ ٱ` → `ا`, `ى ی` → `ي`, `ک` → `ك`, `ة` → `ه`): it stays one
   definition for titles, chat and names, and per-character mapping keeps the
   chat highlighter right. `LIKE` look-ups (admin professors, PhD, projects,
   merge, collaborator look-up) test both columns.
9. **Both versions shown** (`alt_name`, the other version or `null`) in:
   search and picker results (so a hit on the hidden version is explained),
   the student profile header, the member detail, the roster matches and
   identity reviews, the deletion preview, the merge preview and look-up, the
   admin professor page. The deletion confirmation accepts either version.
10. **Official lists.** The mapping adds `name_ar` (0–3 columns, joined).
    `Suggest` assigns a name column by its cells' script (majority of the
    sample), not by its header, so "الاسم العائلي" with Latin cells stays
    Latin. A mapped Arabic column overwrites `name_ar` on update (empty cell
    clears it); no Arabic column keeps the stored one. The near match compares
    `name` with `name` and `name_ar` with `name_ar` (folded). Matching stays
    by ID or email only.
11. **Tombstone and merge.** The "former" account gets both names (`Ancien
    étudiant #n`, `طالب سابق #n`): `app_purge_student` redefined, its body
    diffed against the last one, only the insert changed; existing tombstones
    backfilled. A deletion removes `display_name_ar` with the account. Merge
    keeps the kept account's two names (as today for one).
12. **Pseudonymizer.** Both names, whole and their parts of 3 letters or
    more, are replaced (a leak otherwise).
13. **Existing names.** Migration backfill: a `display_name` with an Arabic
    letter and no Latin letter is copied to `display_name_ar` (the Latin field
    keeps the old value). `/app/me/profile` adds `name_review: true` when
    `display_name` holds an Arabic letter; the profile page then asks for the
    Latin name. Live data is wiped by the release (below), so this serves dev
    databases and the seed.
14. **Google.** The ID token's `name` prefills the field of its script. A
    Google sign-up passes through a confirmation form (both fields) before the
    account is created, since the Latin name is required (`GOOGLE-SIGNIN.md`
    G-T02s/G-T03 take this).
15. **Release: the accounts release** (`ACCOUNTS.md`), after its schema tasks
    and before `G-T02s`. Reasons: the current release is closing (`H-T05`,
    then deploy) and this touches every list; the live wipe and fresh seed
    remove the migration risk on real names; the accounts redesign rewrites
    the same account schema, signup, invitations, rosters, search and purge
    functions, so the names are built once on the new model; Google's forms
    are designed once with both fields. `A-T01` lists `display_name_ar` in the
    new model.

## Rules
- ROADMAP §2.9: one concern per task, additive migration (number reserved by
  the controller), every route in `authz.Registry`, RLS plus ownership,
  column grants (`display_name_ar` updatable by the request role, written only
  by the own-profile, signup and invite routes; impersonation `403
  read_only_impersonation`), `data-testid` on new elements, fr and ar copy for
  every error code, no push or deploy without the owner.
- Every name rendered in the web goes through `ui/PersonName` (a `<bdi>`, so a
  Latin name in Arabic text and the reverse keep their order); emails isolate
  names with `<bdi>` in HTML and U+2068/U+2069 in text and subjects.
- A test lists every query reading `accounts.display_name` and fails on one
  that neither uses `app_name` nor is on the allow-list of decision 5.
- Specs updated in each task: `profiles.md`, `auth.md`, `invites.md`,
  `roster.md`, `search.md`, `class-members.md`, `notifications.md`,
  `data-rights.md`, `student-merge.md`, `chat.md`, `i18n.md`.

## Tasks (one at a time; server tasks Opus implementer and reviewer)
- **N-T01s** (server: model): migration (column, `CHECK`, grant, backfill,
  tombstones, `app_purge_student`, `app_name`); package `names` (normalise,
  validate per script, `Pick`); profile read/write, signup (`name_ar`),
  invite acceptance (`display_name_ar`), seeds; `/app/me` and login answers
  with both; data export; pseudonymizer; audit meta names no values.
- **N-T02s** (server: shown name): request locale (decision 5) into
  `Scope.Locale` and `app.locale`; every read query through `app_name`;
  sorting and locale-tagged cursors; the allow-list test. Split by package
  group if the diff is too large to review in one pass.
- **N-T03s** (server: search and identity): both versions matched (decision
  8), `app_fold` letter variants, `alt_name` (decision 9), deletion
  confirmation with either version; `EXPLAIN` of ⌘K and the members list at
  2,000 members. The colleague look-up `app_find_colleague` (00109) still
  returns the Latin name: redefine it with `app_name` (deferred from N-T02s;
  `TestFunctionsShowAppName` lists it as pending).
- **N-T04s** (server: outputs): emails per recipient, socket `name_ar`,
  projector, the two-column exports.
- **N-T05s** (server: official lists): `name_ar` column and mapping,
  `Suggest` by script, update and clear, near match, roster list and export.
- **N-T06** (screens, Sonnet, controller review): `ui/PersonName`; the two
  fields on profile, signup and invite (the interface language's field first,
  per-script errors, `name_review` prompt); `resetQueries` on language switch;
  socket names picked.
- **N-T07** (screens): `alt_name` lines (decision 9), the import wizard's
  Arabic column, the deletion hint "nom en lettres latines ou en arabe";
  `e2e/tests/names.spec.ts` (Arabic name entered, seen by the professor in
  Arabic, Latin in French, found by an Arabic query), run in CI only.
- **N-T08**: release note, seed data with Arabic names for the wipe's seed.

## Tests
- Go (0 skips with `DATABASE_URL`): validation table (accents, `N'Diaye`,
  `Aït-Ben Ali`, tashkeel kept, tatweel dropped, digits, mixed scripts, bidi
  marks, NFD input, 200 code points); backfill cases and the `CHECK`;
  tombstone in both languages; locale order (lang, cookie, invalid cookie,
  account, `Accept-Language`, none); per list: Arabic viewer sees the Arabic
  name or the Latin fallback, order by the shown name, keyset across pages,
  other-locale cursor `400`; search: Arabic query in French, hamza and
  `ة`/`ه` variants, `alt_name`, highlighter offsets on folded letters; an
  email from a French professor to an Arabic student names the professor in
  Arabic; socket payloads carry both; exports' two columns and order; roster
  mapping, `Suggest`, clear, near match, no name matching; pseudonymizer on an
  Arabic name and its parts; data export both fields; purge removes, merge
  keeps; deletion confirmation with either version; grants and impersonation;
  the allow-list test; registry test.
- Web: forms (order, errors, optional Arabic, review prompt), `PersonName`
  bidi isolation, language switch resets queries, socket pick, `alt_name`
  lines, import mapping; phone 360 px, RTL.

## Risks
- **Breadth**: about 170 query sites; a missed one shows the Latin name to an
  Arabic viewer (visible, not a leak). The allow-list test is the guard.
- The per-request locale comes from a client cookie; emails use the saved
  `accounts.locale`, which can differ from another device's interface.
- Search cost: a second fold per member row on accounts with an Arabic name
  (today about 1 s at 100,000 member rows, `search.md` "Cost"); the stored
  folded column is the next step if needed.
- Code-point order is not dictionary order (Arabic hamza forms, French
  accents); ICU collations are a follow-up.
- The `app_fold` change also alters title and chat search (intended).
- A person may type an Arabic name unrelated to the Latin one; professors see
  both on identity screens and official lists still match by ID or email.
- Coupling with the accounts and Google tasks (same queries, signup, purge
  functions): run after the account schema tasks, never in parallel.
