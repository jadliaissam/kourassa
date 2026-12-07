# Surveys ("Enquêtes") with a configurable export (owner request, 2026-12-07)

A **Surveys** tab in a class. A professor builds a survey out of many question
types, each with validation rules; students answer it; the professor reads the
results and **exports them in several formats**, shaping the dataset first
(column names, missing-data handling per column, cleaning and transformations
such as one-hot encoding and string replacement). Status: **planned, not
started**. Local until the owner says so (same as Presentations).

## Owner request (verbatim intent)
1. The professor **creates surveys** with different **question types** and
   **response data types**.
2. **Validation of the students' answers**: type and length, enforced by the
   server (and mirrored in the form).
3. The form is **very customizable** by the professor, to cover every edge case
   of modern data collection.
4. **Export** in **three formats only: CSV, Excel (XLSX) and JSON** (narrowed by the owner on 2026-12-07; PDF and the others are out).
5. **Access mode (added 2026-12-07):** the professor chooses, per survey,
   whether it is **publicly available without signing in** (anyone with the
   link) or **requires signing in** (the class's students).
6. During export the professor controls everything: **column names**,
   **missing-data handling per column**, and **basic cleaning and
   transformation** operations, including **one-hot encoding** and **string
   replacement**.

## Rules derived (controller; the owner may overturn)

### Survey and form
- A survey belongs to one class; it has a title, a description (Markdown), an
  opening date and a closing date (optional; the org's wall clock), a state
  (`draft`, `open`, `closed`; the professor can open and close manually, like
  labs) and one or more **pages** (sections) holding **questions**.
- **Question types** (first version): short text, long text, number (integer or
  decimal), email, URL, phone, date, time, date-time, single choice (radio or
  dropdown), multiple choice (checkboxes, min and max selections), yes/no,
  rating scale (n stars or numeric range with labelled ends), Likert grid
  (rows x columns), ranking (order the options), slider, file upload (existing
  file pipeline), and a read-only text/image block (instructions).
- **Per-question settings**: label and help text (fr, ar as the professor
  writes them: free text, no automatic translation), required or optional,
  a stable **key** (machine name for the export, default derived from the
  label, unique in the survey), default value, placeholder, and for choices:
  options with a stable value and a label, "Other (please specify)", option
  shuffling, an exclusive option ("None of the above").
- **Validation per type** (the server is the authority; the web mirrors it):
  text: min and max length (hard cap 10,000 characters), a pattern (regular
  expression, length and complexity bounded to avoid catastrophic
  backtracking; RE2 semantics), trim, an allowed-character preset (letters,
  digits, no emoji...); number: min, max, step, integer only, decimals;
  date and time: min and max, no past or no future; choice: only the declared
  values; multiple choice: min and max count; file: count, types, size
  (the file pipeline's limits); required means non-empty after trim.
  A rejected answer names the question key and the rule code
  (`too_short`, `too_long`, `pattern_mismatch`, `not_a_number`, ...).
- **Logic**: show or hide a question or page depending on earlier answers
  (equals, not equals, in, greater than, is empty...; AND/OR; bounded depth),
  **skip to page**, and **calculated fields** are deferred (see Deferred).
  Hidden questions are neither required nor validated nor stored.
- **Access mode** (per survey, chosen by the professor, changeable only
  while the survey is a draft or has no responses):
  - **Sign-in required** (default): the class's active students, as below.
  - **Public**: anyone with the survey's **public link** can answer without
    an account. The link is an unguessable token (at least 128 bits) in the
    path (`/s/{token}`), shown with a copy button and a QR code; the
    professor can **regenerate** it (the old link stops at once) and
    **pause** it (the survey stays open for students and refuses the public
    link). A public survey is a different respondent kind, not a weaker
    student check: its responses are stored with no account, **always
    anonymous** (identity columns do not exist, so the export cannot contain
    them), and the form says so before the first question.
  - **Both** (public link plus the class's signed-in students): a signed-in
    student's answer is identified or anonymous per the survey's setting,
    a public answer is anonymous; the results show the two counts
    separately and the export has a `source` column (`class` or `public`).
  - Public surveys are **opt-in by the org** (an admin setting, default off,
    so an organisation can forbid collecting data from the public) and are
    refused for a class whose org turned it off (`409 public_surveys_off`).
    Turning the org setting off pauses every public link.
  - **Abuse and privacy controls for a public survey**: a **response cap**
    (required, at most 5,000) after which the link answers "closed"; a
    closing date strongly suggested (default: 30 days after opening); a rate
    limit per IP and per link on the page and on the submit call; a hidden
    honeypot field and a minimum fill time; an optional **proof-of-work or
    CAPTCHA challenge** (decide the provider in SV-T01s; default: the
    proof-of-work, no third-party script, since the product avoids external
    trackers); **one response per device** as a soft rule (a cookie and a
    hash, not a guarantee, stated to the professor); no IP address, user
    agent or fingerprint stored with the response (the rate limiter keeps
    short-lived counters only); file-upload questions are **not allowed**
    on a public survey (the file pipeline needs an account), and neither is
    a question asking for the institutional ID; free text is escaped and
    never rendered as HTML; the public pages send `noindex`, no analytics,
    and the strict Content-Security-Policy of the app.
  - A public respondent sees only the survey (title, description, pages,
    thanks screen with an optional redirect-free message), never the class,
    the org's members or any other data; the public routes are the only
    unauthenticated survey routes, are in `authz.Registry` as public, return
    the same `404` for an unknown, paused, closed or full link, and are
    bounded in size (answers body at most 256 KB).
- **Respondents** (sign-in mode): the class's active students. Options: **one response per
  student** (default) or several (a cap); **anonymous** (the response keeps no
  link to the student: only "has answered" is stored separately, so the
  professor can see who answered but not what) or **identified**; edit after
  submitting until the closing date (default off); save a draft and continue
  later (default on); a **group** target (all students or chosen groups).
- A response is stored as typed values per question (not free JSON blobs
  without a schema): the survey version is frozen when it opens, a later
  edit of an open survey is limited to labels, help text and dates (no change
  of a question's type, options or rules once there are responses), and a
  **new version** can be made by duplicating.
- Archived class: read-only. Impersonation: read-only. Another professor,
  another org: not found. A student sees only open surveys of their class.
- Notifications: students are notified when a survey opens and (optional
  reminder) before it closes; the professor when the closing date passes,
  with the response count. In-app, existing categories, no new email template.
- Duplicate a survey, and **templates** (a few built-in ones: course
  evaluation, mid-term feedback, exit ticket) in fr and ar.
- Limits: 200 surveys per class, 5,000 responses for a public survey, 20 pages, 200 questions, 100 options per
  question, 2,000 responses per survey (the class size cap), 10,000 characters
  per text answer, 20 files per response.

### Results (before export)
- A results view: response count and rate, per-question summary (counts and
  percentages for choices and ratings, mean/median/min/max for numbers, a
  word list or the first answers for text), filters (by group, by date), a
  table of responses, and a single response view. Anonymous surveys never show
  identity.

### Export (the core of the request)
- Formats (**only three**, owner decision 2026-12-07): **CSV** (delimiter,
  quote, encoding UTF-8 with or without BOM, line ending), **XLSX** (one sheet
  for responses, optional sheets for the data dictionary and the cleaning
  log) and **JSON** (an array of records, or JSON Lines as an option of the
  same format). No PDF, TSV, Markdown, SPSS or Parquet export.
- **Layout**: **wide** (one row per response, one column per question) or
  **long** (one row per response-question pair); multiple-choice and Likert
  grid answers are shown either joined in one cell (separator chosen) or
  **expanded into one column per option** (one-hot, see below).
- **Column control** (per column): include or exclude, order (drag), **rename**
  (the header), a type for the output (text, integer, decimal, date, boolean),
  and for dates a format (ISO, `dd/MM/yyyy`, a custom pattern) and the zone.
  Metadata columns can be added: response id, submitted at, duration, student
  name, institutional ID, group (identified surveys only), language, survey
  version.
- **Missing data handling, per column**: leave blank, write a fixed
  placeholder (e.g. `N/A`, `-1`), **fill with** the column's mean, median,
  mode, minimum or maximum (numeric) or the mode (categorical), forward or
  backward fill in a chosen order, **drop the row** when this column is
  missing, **flag** (add an `is_missing` column). "Missing" is defined per
  column (empty, only spaces, a list of tokens such as `n/a`, `none`, `-`).
- **Cleaning and transformation operations**, a per-column **ordered
  pipeline** previewed live on a sample and applied identically to every
  format:
  - text: trim, collapse whitespace, upper/lower/title case, remove accents,
    remove punctuation, remove digits, truncate, pad, extract with a regular
    expression group, **string replacement** (literal or regular expression,
    case sensitive or not, first or all occurrences, several rules in order,
    a lookup table of "from -> to" pairs pasted or uploaded as CSV);
  - numbers: round, floor, ceil, clamp (min, max), scale (min-max, z-score),
    unit change (multiply/add), absolute value, bin into ranges (equal width
    or custom edges, with labels), cast text to number with a locale (decimal
    comma);
  - categories: **one-hot encoding** (a 0/1 column per category, names
    `{column}_{value}`, a prefix and a separator, drop the first category
    option, an "other" bucket under a frequency threshold, an optional column
    for missing), **label encoding** and **ordinal encoding** (an explicit
    mapping), **map values** (a table), group rare values;
  - dates: parse with a format, reformat, extract year, month, day, weekday,
    hour, difference to another column or to a date;
  - booleans: map yes/no/true/false/1/0 to a chosen pair;
  - rows: remove duplicates (by chosen columns, keep first or last),
    filter rows (column, operator, value; AND/OR), sort, sample the first N,
    anonymize (replace the identity with a stable pseudonym, a salt per
    export, or drop it).
- **Export recipes**: the whole configuration (columns, missing rules,
  pipelines, format options) can be **saved by name** per survey (and per
  professor, reusable on another survey whose question keys match), loaded,
  duplicated and deleted; the export dialog shows a **preview of the first 20
  rows** and the **data dictionary** (key, label, type, transformation).
- Safety and privacy: spreadsheet **formula injection** is neutralised in
  CSV, TSV and XLSX (cells starting with `=`, `+`, `-`, `@`, tab or carriage
  return are prefixed, as the gradebook export does, judged on the trimmed
  cell); a regular expression in a rule is bounded in length and run with RE2
  and a time budget; the export is generated **on the server** from stored
  responses (never from the web's data), bounded (2,000 responses, 200
  columns after expansion, file size cap), only for the class's owner (another
  professor 404, students and the admin 403, impersonation 403); an
  anonymous survey cannot be exported with identity columns; every export is
  audited with ids and counts only (format, rows, columns, recipe id), never
  values; exports are streamed or generated on request and not stored (no
  file kept on the server).
- Exports of the three formats are generated in the request, bounded (2,000
  responses), so no job queue is needed; if a measured export exceeds the
  request budget, decide in SV-T05s whether to stream it.

### Data rights
- A student's export holds their own answers; deleting a student deletes or
  anonymizes their responses per the existing member rules; purging a class
  deletes its surveys and responses; a survey's uploaded files follow the
  file cleanup; a merge of two student records merges their responses
  (conflict: keep both when several are allowed, else the later one wins and
  the other is listed).

## Open questions (defaults in place; the owner may answer any time)
- **Anonymous by default?** Default: identified, the professor chooses per
  survey and the student is told which before answering.
- **May a student see the aggregate results after the closing date?**
  Default: no.
- **Calculated fields, piping an earlier answer into a later question's text,
  quotas, randomised blocks, multi-language per question and branching
  loops?** Default: deferred. (The public link is no longer deferred: it is
  in scope, see Access mode.)
- **Public surveys: CAPTCHA provider, or proof-of-work only?** Default:
  proof-of-work, no third-party script. **May a public survey collect an
  optional email or name as an ordinary text answer?** Default: yes, as a
  normal question the respondent may skip, stored with the answer (the
  professor's responsibility, with a warning in the builder); no account
  or student link is made.
- **Other formats** (PDF, Parquet, SPSS, Stata)? Decided: out of scope, only
  CSV, XLSX and JSON.
- **Library choice** for XLSX writing: the repository has no spreadsheet
  library in `backend/go.mod`; decide in SV-T05s between a small vetted
  dependency and the standard library (the gradebook export's current
  approach). No PDF library is needed.

## Tasks (one at a time, one concern each; each server task Opus + Opus reviewer)
- **SV-T01s** (server): data model (surveys, pages, questions, options,
  logic, responses, answers, drafts, recipes), spec
  `docs/specs/surveys.md`, migration (next free), RLS and ownership, the
  professor's CRUD, open/close, duplicate, templates, the **access mode** (sign-in, public, both: the public token, regenerate and pause, the org setting, caps and rate limits, the unauthenticated public routes) and the **answer
  validation engine** (per type, bounded patterns), the student's list, read
  and save (draft) and submit routes, `authz.Registry`, audit, notifications.
- **SV-T02s** (server): results (summaries, filters, response list), data
  rights (export, deletion, merge, purge), reminders and the closing job.
- **SV-T03** (screens, professor): the tab, the access mode control (public link with copy, QR, regenerate, pause, cap and closing date, the anonymity warning), the **form builder** (pages,
  question palette, per-question settings and validation, logic editor,
  preview as a student, templates), open/close.
- **SV-T04** (screens, student and public): the survey list and the form, also served at the public link `/s/{token}` (no shell, no account, noindex, the anonymity notice, the thanks screen) (all types,
  inline validation mirroring the server, draft save, submit, edit if
  allowed, phone layout).
- **SV-T05s** (server): the **export engine**: layouts, formats, column
  control, missing-data handling, the cleaning and transformation pipeline
  (the full operation list above, each unit tested with edge cases), recipes,
  preview, data dictionary, formula-injection safety, bounds, audit; the
  format library decision.
- **SV-T06** (screens, professor): the **export studio**: column list with
  rename, type and order, per-column missing rules, the pipeline editor
  (add, reorder and remove operations, live preview), the one-hot and
  replacement dialogs, recipes, format options, download.
- **SV-T07** (results screens): summaries, charts (the dataviz rules), table
  and single-response view.
- **SV-T08** (e2e journey + release note): professor builds a survey, a
  student answers with validation errors then succeeds, a public respondent answers with no account (and a paused, regenerated or full link refuses), results, exports in
  CSV, XLSX and JSON with renamed columns, a missing-data rule, a string
  replacement and a one-hot column checked in the file; cross-student and
  anonymity checks.

## Constraints
Standing process ROADMAP section 2.9 and `AGENTS.md`: additive migrations,
`authz.Registry`, RLS and ownership checks, `data-testid` on every element,
fr and ar copy, no AI attribution, bounded reads, no N+1. Sized as a
milestone of its own (about as large as Labs): the owner decides when it
starts and whether it is released before Presentations is.
