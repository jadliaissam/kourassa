# Surveys ("Enquêtes") (server)

Tasks SV-T01s, SV-T02s and SV-T05s. Owner decisions and the derived rules are in
`docs/plans/SURVEYS.md`; this spec covers the server side of the survey,
its form, its access modes and the answers (SV-T01s), and the results, the
data rights and the timed steps (SV-T02s), and the export engine and its
recipes (SV-T05s, §9), and the global surveys (SG-T02s, §10). The screens
are SV-T03, SV-T04, SV-T06 and SV-T07.

## 1. Data (migration 00171, additive)

Each table has org RLS (`app_enable_org_rls`), forced, with column GRANTs.
Composite FKs keep each row in its survey, class and org; everything
cascades from the class.

| Table | Content |
|---|---|
| `orgs.public_surveys_enabled` | boolean, default `false`: the org's opt-in to public surveys |
| `surveys` | `title` (1–200), `description` (Markdown, ≤ 10,000), `thanks_message` (≤ 2,000), `status` (`draft` default, `open`, `closed`), `opens_at`, `closes_at` (CHECK closes after opens), `anonymous`, `max_responses` (1–20, default 1), `allow_edit` (never with `anonymous`, CHECK), `allow_draft` (default true), `group_ids` uuid[] (≤ 20; empty: every student), `reminder_hours` (1–168, nullable; used by SV-T02s), `access` (`signin` default, `public`, `both`), `public_token` (UNIQUE, 32–64 of `A-Z a-z 0-9 _ -`, set exactly when access is not `signin`), `public_paused`, `public_cap` (1–5,000, set exactly when access is not `signin`), `public_pow` (default true), `template`, `opened_at`, `closed_at`, `open_notified_at`, `reminded_at`, `close_notified_at` |
| `survey_pages` | `position` 0–19 (UNIQUE per survey), `title` (≤ 200), `description` (≤ 5,000) |
| `survey_questions` | `page_id`, `position` 0–199 (the order in the whole survey, UNIQUE), `key` (`^[a-z][a-z0-9_]{0,63}$`, UNIQUE per survey), `type` (§3), `label` (1–10,000), `help` (≤ 2,000), `placeholder` (≤ 200), `required`, `default_value` (≤ 1,000), `institutional_id`, `settings` jsonb (an object ≤ 16 KB, written by the server only) |
| `survey_options` | `kind` (`option`: a choice, a grid's column, a ranking's item; `row`: a grid's row), `position` 0–99, `value` (`^[A-Za-z0-9_.-]{1,100}$`, UNIQUE per question and kind), `label` (1–500), `exclusive` |
| `survey_logic` | one rule per question or page (`question_id` or `page_id`, exactly one, each UNIQUE), `action` (`show`, `hide`), `condition` jsonb (≤ 8 KB) naming questions by id |
| `survey_responses` | `source` (`class`, `public`), `member_id` (set only for an identified class response; CHECK none for `public`), `submitted_at`, `updated_at` |
| `survey_answers` | (response, question, `item`) PK; `item` is a grid's row value, else `''`. Typed columns: `value_text` (≤ 10,000), `value_number` numeric, `value_date`, `value_time`, `value_datetime` (timestamp, the org's wall clock), `value_bool`, `value_choices` text[] (≤ 100), `value_other` (≤ 1,000); at least one set (CHECK) |
| `survey_respondents` | (survey, member) PK, `submitted_count` 1–20: who answered a class survey and how often, never what |
| `survey_drafts` | (survey, member) PK, `answers` jsonb (the checked answers by key, ≤ 300 KB), `updated_at` |
| `survey_public_devices` | (survey, `device_hash`) PK: SHA-256 of the survey id and the device cookie; no link to a response |
| `survey_recipes` | `name` (1–100, UNIQUE per survey), `recipe` jsonb (≤ 64 KB): the export recipes (§9) |

`survey_responses`, `survey_respondents` and `survey_drafts` reference
`class_members` (CASCADE), never an account: the merge moves them with the
membership, the member delete cascades, the student purge keeps the
identified responses and respondent counts with the "former" member and
deletes the drafts (§5 Data rights). No table references a file (the file
question stays deferred, §8).

Migration 00172 (SV-T02s, additive): `app_due_surveys(now, limit)`
(SECURITY DEFINER, ids only) lists the timed steps due across orgs (§6);
two partial indexes on `surveys` (`closes_at` of open surveys, `opens_at`
of open surveys not told yet); `app_purge_student` gains the drafts step.
Migration 00173 (additive): `app_purge_student` also clears her free texts
(§5 Data rights).

`app_public_survey(token)` (SECURITY DEFINER) returns the survey, org and
class ids of a link that answers: the token matches, the access is `public`
or `both`, not paused, the status is `open` inside the window, the org
allows public surveys, and the class is not read-only (class and org not
archived, owner active in the org). Nothing for any other link.

## 2. API

All routes go through `authz.Registry`.

- **Professor routes** need `authz.Professor` and a class the caller owns in
  the active org (`classes.Owned` for reads, `classes.Locked` for writes).
- **Student routes** need `authz.Student` and an active membership of the
  class; the survey must be `open`, inside its window, `signin` or `both`,
  and target the student (no groups, or one of theirs).
- **Public routes** are `authz.Public` (no session).
- Every write is refused under impersonation: 403 `read_only_impersonation`.
- On a read-only class (archived class, archived org or inactive owner),
  every write answers 409 `class_read_only`.
- Answers carry `Cache-Control: no-store`.

### Professor

| Route | Answer, rules |
|---|---|
| `GET /app/surveys/templates?locale=fr\|ar` | `{templates:[{key, title, description, questions}]}`: `course_evaluation`, `midterm_feedback`, `exit_ticket` |
| `GET /app/classes/{id}/surveys` | `{surveys, public_allowed}`, newest first, without forms |
| `POST /app/classes/{id}/surveys` | 201 `{survey}`. Body: the settings (below) plus `template` and `locale` (optional). A draft, access `signin`, one empty page or the template's form. Errors: 400 `invalid_survey`, `unknown_group`, `unknown_template`; 409 `too_many_surveys` (> 200), `anonymous_forbidden_question` (an anonymous survey from a template asking for the institutional ID) |
| `GET /app/classes/{id}/surveys/{sid}` | `{survey}` with its form |
| `PUT /app/classes/{id}/surveys/{sid}` | The settings, every field replaced: `{title, description, thanks_message, opens_at, closes_at, anonymous, max_responses, allow_edit, allow_draft, group_ids, reminder_hours}`. Dates are the org's wall clock `YYYY-MM-DDTHH:MM` or null. Errors: 400 `invalid_survey`, `unknown_group`, `closes_at_required` (clearing the closing date of an open `public` or `both` survey: a public link always has one); 409 `survey_has_responses` (a change of `anonymous` once answered), `anonymous_forbidden_question` (made anonymous while the form asks for the institutional ID) |
| `DELETE /app/classes/{id}/surveys/{sid}` | 204; the form, responses, drafts and recipes go with it |
| `PUT …/{sid}/form` | Body `{pages:[{id, title, description, logic, questions:[{id, key, type, label, help, placeholder, required, default_value, institutional_id, settings, options:[{id, value, label, exclusive}], rows, logic}]}]}`. `id` null is a new item; a given id must be the survey's. An empty key is derived from the label. Without responses the form is replaced; with responses only the wording changes (titles, descriptions, labels, help, placeholders, defaults, option labels, a scale's `min_label` and `max_label`). Body ≤ 1 MiB. Errors: 400 `invalid_form` (the message names the path); 409 `survey_has_responses`, `public_forbidden_question` (an institutional-ID question on a `public` or `both` survey), `anonymous_forbidden_question` (one on an anonymous survey) |
| `PUT …/{sid}/access` | Body `{access, public_cap, proof_of_work}`. `public` and `both` need the org's opt-in (409 `public_surveys_off`), `public_cap` 1–5,000 (400 `invalid_access`) and no institutional-ID question (409 `public_forbidden_question`); the first switch away from `signin` makes a token. The mode is fixed once answered (409 `survey_has_responses`); the cap and the proof-of-work change any time; an omitted `proof_of_work` keeps the current setting. An open survey switched to `public` or `both` without a closing date gets one 30 days ahead (as `open`). `signin` clears the token, cap and pause |
| `POST …/{sid}/public-link/token` | `{survey}` with a new token; the old link stops at once. 409 `not_public` |
| `PUT …/{sid}/public-link` | Body `{paused}`. A paused link answers 404, the signed-in students keep answering. Resuming needs the org's opt-in (409 `public_surveys_off`). 409 `not_public` |
| `POST …/{sid}/open` | `{survey}`, idempotent (also reopens a closed survey). Errors: 409 `empty_survey` (no answerable question), `closes_at_passed`, `public_surveys_off` (access `public`), `public_forbidden_question`, `anonymous_forbidden_question` (a form saved before the rule asking for the institutional ID). A survey with a public link and no closing date gets one 30 days after its opening. |
| `POST …/{sid}/close` | `{survey}`, idempotent. 409 `not_open` for a draft |
| `POST …/{sid}/duplicate` | 201 `{survey}`: a draft copy of the settings and the form (new ids, no dates, no responses). A public survey's copy keeps its mode with a new token when the org allows it, else becomes `signin`. Errors: 409 `too_many_surveys`, `public_forbidden_question`, `anonymous_forbidden_question` (a source holding an institutional-ID question its copy may not hold) |

`Survey` holds the fields of §1 (dates as instants, `timezone` the org's),
`state` (`draft`, `scheduled`, `open`, `ended`, `closed`: the status read
with the window), `public_link` (null for `signin`: `{token, path: /s/{token},
paused, cap, proof_of_work, answering}`), `public_allowed`, `locked` (has
responses), `counts` `{class, public, drafts, questions}` and, for a single
survey, `form` (the body of `PUT …/form`, rules naming keys).

### Results (SV-T02s)

Professor routes (`classes.Owned`: reads, allowed on a read-only class and
under impersonation). Another professor or org 404; a student or the
admin 403. Filters, the same on each: `source` (`class`, `public`),
`group` (a group of the class: identified responses of its members),
`from`, `to` (`YYYY-MM-DD`, the org's days, inclusive). Errors: 400
`invalid_filter`, `unknown_group`.

| Route | Answer, rules |
|---|---|
| `GET …/{sid}/results` | `{results: {survey_id, anonymous, access, state, timezone, filters, min_anonymous, counts, questions}}`. `counts` `{responses, class, public, anonymous, withheld, targeted, respondents, rate}`: `responses` are those the summaries read, `withheld` the anonymous ones left out (§5 Anonymity), `targeted` the class's active students the survey targets, `respondents` those of them who answered, `rate` the share (null for a `public` survey or no target). `questions` in the form's order, statements left out: `{key, type, label, answered}` plus, by type, `options` `[{value, label, count, percent}]` (single and multiple choice, yes/no as `yes`/`no`, a rating's given values) with `other` (the "Other" count) and `texts` (the latest "other" texts); `rows` `[{value, label, answered, options}]` (Likert); `numbers` `{count, mean, median, min, max}` (number, slider, rating; min and max exact); `range` `{min, max}` (date, time, date-time); `ranking` `[{value, label, mean_position, first}]`; `texts` (the text types: the 20 latest, newest first, each cut to 500 characters). Percentages are of the question's (or row's) answers, one decimal. A fixed number of statements whatever the survey's size |
| `GET …/{sid}/responses` | `{responses, counts, min_anonymous, limit, offset}`: the filtered responses newest first (`limit` 1–100, default 50; `offset` ≤ 7,000), each `{id, source, member, submitted_at, updated_at, answers}` (answers by key, as the student's read writes them). `member` `{id, name}` for an identified response, null for an anonymous one |
| `GET …/{sid}/responses/{rid}` | `{response}`. 404 for a response not the survey's, and for an anonymous one while the survey has fewer than `MinAnonymousResults` anonymous responses |
| `GET …/{sid}/respondents` | `{respondents: [{member_id, name, status, submitted_count}], answered}`: the targeted active students and anyone who answered, with how often (an anonymous survey too: who answered, never what) |

### Export (SV-T05s)

Professor routes, the class's owner (§9 for the engine). Another professor
or org 404; a student or the admin 403. The export and the preview read
with `classes.Owned` (a read-only class exports); both are POSTs (the
configuration is a body, at most 64 KB), so refused under impersonation
(403 `read_only_impersonation`). The recipe writes need `classes.Locked`
(409 `class_read_only`). The export and the preview take the results'
filters in the query (`source`, `group`, `from`, `to`).

| Route | Answer, rules |
|---|---|
| `POST …/{sid}/export` | Body `{config}` or `{recipe_id}` (a recipe of this survey; neither: the defaults). The file: `text/csv; charset=utf-8`, `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`, `application/json` or `application/x-ndjson`, as an attachment named `{class}_{semester}_enquete_{time}.{csv,xlsx,json,jsonl}`. Audited `survey.exported` `{class, format, layout, rows, columns, withheld, recipe}`. Errors: 400 `invalid_recipe` (the message names the path), `unknown_column`, `identity_on_anonymous`, `duplicate_column_name`, `too_many_columns`, `invalid_filter`, `unknown_group`; 404 an unknown `recipe_id`; 409 `too_many_responses` (> 2,000 in the filtered set), `export_too_large`; 503 `export_timeout` |
| `POST …/{sid}/export/preview` | The same body and checks: `{preview: {columns: [{name, source, type}], rows (the first 20, typed: number, boolean, text or null), total_rows, dictionary, log, counts, min_anonymous, available: [{id, label, kind, question, identity, default}], config}}` (`config` with its defaults set). Not audited |
| `GET …/{sid}/export/recipes` | `{recipes: [{id, name, config, created_at, updated_at}]}` by name (at most 100) |
| `POST …/{sid}/export/recipes` | Body `{name, config}` or `{name, from}` (`from`: a recipe of any survey whose class the caller owns in the org, copied). 201 `{recipe}`. The configuration is checked against this survey's columns (a copy whose keys do not match: 400 `unknown_column`). Name 1–100 (trimmed), UNIQUE per survey (409 `recipe_name_taken`); at most 50 per survey (409 `too_many_recipes`); 64 KB stored. 404 an unknown or another professor's `from`. Audited `survey.recipe_created` `{class, survey, from}` |
| `PUT …/{sid}/export/recipes/{rid}` | Body `{name, config}`, both replaced, checked as a create. `{recipe}`. 404 a recipe not this survey's. Audited `survey.recipe_updated` |
| `DELETE …/{sid}/export/recipes/{rid}` | 204. Audited `survey.recipe_deleted` |
| `GET /app/surveys/export-recipes` | `{recipes: [{id, name, survey_id, survey_title, class_id, class_title, updated_at}]}`: the caller's recipes across the classes they own in the active org, newest first (at most 200), to copy one onto another survey |

### Student

| Route | Answer, rules |
|---|---|
| `GET /app/me/classes/{id}/surveys` | `{surveys}` open to the caller (an empty list elsewhere), soonest closing first |
| `GET /app/me/classes/{id}/surveys/{sid}` | `{survey}`: `form`, `draft` `{answers, updated_at}` (keys the form lost left out) and, identified, `responses` `[{id, submitted_at, updated_at, editable, answers}]` |
| `PUT …/{sid}/draft` | Body `{answers}` (by key; § 4 formats); only the given answers are checked. 409 `drafts_off`, `already_answered`; 400 `invalid_answers` |
| `POST …/{sid}/responses` | 201 `{survey}`. Every answer is checked, required ones too; the draft goes. 409 `already_answered` (the student's `max_responses`), `survey_full` (2,000 class responses); 400 `invalid_answers` |
| `PUT …/{sid}/responses/{rid}` | `{survey}`: the response's answers replaced, checked as a submit, while the survey is open. 409 `edit_off` (not allowed, or anonymous); 404 for a response not the caller's |

`StudentSurvey` holds `id, class_id, title, description, thanks_message,
closes_at, timezone, anonymous, max_responses, allow_edit, allow_draft,
submitted, can_submit, has_draft`, plus the detail's fields above. A
student never sees another student's anything, nor any result.

### Public

| Route | Answer, rules |
|---|---|
| `GET /public/surveys/{token}` | `{survey: {title, description, thanks_message, anonymous: true, form, form_token, pow_bits, min_fill_seconds}}`; sets the device cookie |
| `POST /public/surveys/{token}/responses` | Body `{answers, form_token, pow, website}` (≤ 256 KB). 201 `{status: received, thanks_message}`. Errors: 400 `invalid_form_token`, `too_fast`, `form_token_used`, `invalid_proof`, `invalid_answers`; 409 `already_answered` (this device) |

Both answer one 404 `not_found` (the same body) for an unknown, paused,
regenerated, draft, closed, ended, full or switched-off link (and a
read-only class), and 429 `rate_limited` (with `Retry-After`) past their
limits. The submit checks, in order: the IP limit, the body, the link
(404), the link's limit, the form token (400), then in one transaction the
proof-of-work, the honeypot, the cap (404), the device (409) and the
answers (400); a refused submit gives its form token back and keeps
nothing (no device mark). Both send `Cache-Control: no-store`,
`X-Robots-Tag: noindex, nofollow` and `Referrer-Policy: no-referrer`. The
answer never names the class, the org or anyone.

### Admin

| Route | Answer, rules |
|---|---|
| `PUT /app/admin/orgs/{id}/public-surveys` | `authz.Platform`. Body `{enabled}`; `{org}` (the org view gains `public_surveys_enabled`). Off, every public link of the org answers 404 (they answer again when it is turned back on, unless their professor paused them) and no survey can be made public or resumed. 400 `invalid_enabled`. Audited `org.public_surveys_changed` `{enabled}`; idempotent |

### Answer errors

400 `invalid_answers` carries the refused answers:
`{error: {code: invalid_answers, message, fields: [{key, item, code}]}}`,
in the form's order. `item` names a grid's row.

### Isolation

A professor who does not own the class, including one from another org,
gets 404. A student calling a professor route, or the admin calling a
professor or student route, gets 403. A student who is not an active
member, not targeted, or asks for a draft or closed survey gets 404 (an
empty list for the list). A professor calling a student route gets 403.

## 3. The form

- **Bounds.** 1–20 pages, 200 questions, 100 options per question and 100
  rows per grid, 5,000 options and rows per survey, 200 surveys per class.
- **Question types and their settings** (any other setting: 400
  `invalid_form`):

| Type | Answer (JSON) | Settings |
|---|---|---|
| `short_text` | string, one line | `min_length`, `max_length` (1–1,000, default 200), `pattern`, `trim` (default true), `charset` |
| `long_text` | string | the same, `max_length` 1–10,000 (default 5,000) |
| `number` | number | `min`, `max`, `step` (> 0), `integer`, `decimals` (0–10) |
| `email`, `url`, `phone` | string | none |
| `date`, `time`, `datetime` | `YYYY-MM-DD`, `HH:MM`, `YYYY-MM-DDTHH:MM` | `min`, `max` (same format); `no_past`, `no_future` (date, datetime; not both) |
| `single_choice` | an option's value, or `{other}` | `display` (`radio` default, `dropdown`), `allow_other`, `shuffle` |
| `multiple_choice` | `[values]`, or `{values, other}` | `min_count`, `max_count`, `allow_other`, `shuffle`; an option may be `exclusive` |
| `yes_no` | boolean | none |
| `rating` | integer | `min` (0 or 1, default 1), `max` (2–10, default 5), `display` (`stars` default, `numbers`), `min_label`, `max_label` |
| `likert` | `{row: column}` | `shuffle`; rows and options (the columns, 2–100) |
| `ranking` | `[values]`, every option once | `shuffle`; 2–100 options |
| `slider` | number | `min` (default 0), `max` (default 100), `step` (default 1), `min_label`, `max_label` |
| `statement` | none (a read-only block; `label` is its Markdown text) | none |

- **Patterns** are RE2 (Go `regexp`: linear time, no backtracking), at most
  200 characters, a compiled program of at most 2,000 instructions, and
  match the whole answer.
- **Charsets**: `letters` (letters, combining marks, spaces, `-`, `'`, `’`),
  `alphanumeric` (and digits), `digits` (0–9), `no_emoji`.
- **Numbers** are JSON number literals without exponent, at most 15 integer
  digits and 10 decimals, compared exactly (rationals). `step` counts from
  `min` (or 0).
- **Choices.** Option values are machine names (`A-Z a-z 0-9 _ . -`),
  defaulting to the option's rank. `exclusive` is for `multiple_choice`.
- **Default value**: a string for the text, date and choice types, a number
  literal for `number`, `rating`, `slider`, `yes`/`no` for `yes_no`; it must
  be a valid answer.
- **Institutional ID.** `institutional_id` (on `short_text` only) marks a
  question asking for the institutional ID; refused on a public survey (409
  `public_forbidden_question`), like any file question will be, and on an
  anonymous survey (409 `anonymous_forbidden_question`, §5).
- **Rules** (`logic: {action: show|hide, when}`): `when` is a group
  (`{all: [...]}` or `{any: [...]}`) or a comparison `{question, op, value}`
  naming an earlier question by key (stored by id, so a key can be
  renamed). At most 3 levels and 20 comparisons per rule. A page's rule
  names questions of earlier pages. Operators per type:

| Types | Operators |
|---|---|
| `short_text`, `single_choice` | `equals`, `not_equals`, `in`, `not_in`, `is_empty`, `is_not_empty` |
| `email` | `equals`, `not_equals`, `is_empty`, `is_not_empty` |
| `number`, `rating`, `slider`, `date`, `time`, `datetime` | `equals`, `not_equals`, `gt`, `gte`, `lt`, `lte`, `is_empty`, `is_not_empty` |
| `multiple_choice` | `contains`, `not_contains`, `is_empty`, `is_not_empty` |
| `yes_no` | `equals`, `not_equals`, `is_empty`, `is_not_empty` |
| `long_text`, `url`, `phone`, `likert`, `ranking` | `is_empty`, `is_not_empty` |

  A hidden question (or a question of a hidden page) is neither required,
  nor checked, nor stored; an empty or hidden answer compares as empty.
- **Lock.** Once a survey has a response, its form's structure (pages,
  questions, types, keys, settings but the scale labels, options, rows, rules, order) is fixed;
  only the wording changes. A new version is a duplicate.

## 4. The answer engine

The server is the authority (`internal/surveys/validate.go`); the web
mirrors it. Answers are an object by key. Codes per answer:

| Code | When |
|---|---|
| `unknown_question` | a key the form does not have |
| `not_answerable` | an answer to a `statement` |
| `required` | a required, shown question empty (blank after trim, `[]`, `{}`, null); a submit only |
| `not_a_string`, `not_a_number`, `not_a_boolean` | the wrong JSON type |
| `too_short`, `too_long` | a text's length in characters (10,000 at most) |
| `not_single_line`, `invalid_characters`, `pattern_mismatch` | a short text with a newline or tab; a control character or the charset; the pattern |
| `not_an_integer`, `too_many_decimals`, `too_small`, `too_large`, `step_mismatch`, `out_of_range` | a number's rules (`out_of_range`: a rating out of its scale, or beyond 15 digits) |
| `invalid_email`, `invalid_url`, `invalid_phone` | an address (≤ 254), an `http(s)` URL with a host (≤ 2,048), 6–15 digits with `+ ( ) . -` and spaces |
| `invalid_date`, `invalid_time`, `invalid_datetime`, `too_early`, `too_late`, `in_the_past`, `in_the_future` | the date rules, in the org's zone |
| `invalid_choice`, `other_required`, `too_few_choices`, `too_many_choices`, `exclusive_conflict` | the choice rules (`other` ≤ 500 characters) |
| `incomplete` | a required grid with some rows unanswered |
| `invalid_ranking` | a ranking that is not every option once |

Stored values: texts trimmed (when `trim`), CR LF made LF; numbers as
exact decimals; choices in the form's order (a ranking in the answer's);
one row per grid row.

## 5. Rules

- **States.** `draft` → `open` → `closed`, reopenable. A student answers an
  `open` survey inside `[opens_at, closes_at)`; the public link likewise.
- **Respondents.** The class's active students the survey targets (`group_ids`
  empty: all). `max_responses` per student (default 1). `anonymous`: the
  response has no member, its time is kept to the day and its id is random
  (no link by time or id order); `survey_respondents` still counts it, so
  the professor sees who answered, not what. **Threat model:** anonymous
  towards the professor and the application (no route, result or export
  links a response to its author), not towards a database operator or a
  backup reader: the response and the respondent count (likewise a public
  response and its device mark) are written in one transaction, which
  keeps the one-response guarantee, so system columns (`xmin`) and the
  physical insertion order can tie them together. Anonymous surveys refuse
  `allow_edit` and an institutional-ID question (409
  `anonymous_forbidden_question`: the answer would name the author): the
  form write, the switch to anonymous, a create from a template, the
  opening and the duplicate all check it under the survey's row lock, so
  a form write and a settings write cannot cross. `allow_draft` (default on): one draft per student, checked
  like a submit without the required rule, deleted on submit.
- **Public link.** The token is 192 random bits (base64url, 32
  characters), stored as is (the professor shows and copies it again).
  Public responses have no identity column: no account, member, IP, agent
  or cookie; the device's hash lives apart. `public_cap` is the most public
  responses: then the link answers 404. A public survey asks for no
  institutional ID (and no file, once the file question exists).
- **Abuse controls (public).** In-process, short-lived, never stored with a
  response:
  - rate limits: reads 60 per minute per client IP (an IPv6 /64) and 600
    per link; submits 10 per IP and 120 per link (env
    `SURVEY_PUBLIC_READ_PER_IP_MIN`, `SURVEY_PUBLIC_READ_PER_LINK_MIN`,
    `SURVEY_PUBLIC_SUBMIT_PER_IP_MIN`, `SURVEY_PUBLIC_SUBMIT_PER_LINK_MIN`);
    the IP limit is taken before the token lookup, so probing unknown
    links costs the same;
  - SG-T02h: a global survey's link takes at most 60 submits per minute
    (`SURVEY_PUBLIC_SUBMIT_GLOBAL_PER_LINK_MIN`); a client IP that tried 20
    distinct tokens finding no live link in a minute
    (`SURVEY_PUBLIC_MISS_PER_IP_MIN`) has every public survey request
    refused (429, before any query) for the rest of the window; all public
    survey routes share a per-process gate (`SURVEY_PUBLIC_RATE_PER_SEC`,
    `SURVEY_PUBLIC_BURST`, `SURVEY_PUBLIC_MAX_INFLIGHT`, 503 `rate_limited`
    past it) and the nginx edge zones. Full table:
    `docs/specs/rate-limits.md`;
  - the form token: HMAC-signed `(survey, issued at, nonce)`; a submit needs
    one at least 3 seconds old (`too_fast`) and at most 24 hours
    (`invalid_form_token`), used once (`form_token_used`; given back when
    the submit fails);
  - the proof-of-work (default on, per survey): `pow` such that
    SHA-256(`form_token` `:` `pow`) starts with `pow_bits` (16) zero bits; no
    third-party script;
  - the honeypot: a non-empty `website` answers 201 and stores nothing;
  - the device: an HttpOnly cookie (`kourassa_survey_device`, 128 random
    bits, path `/public/surveys`, a year); its hash with the survey is kept
    once (409 `already_answered`). A soft rule: a cleared cookie answers
    again, as the professor is told.
- **Public opt-in.** The admin's org switch (§2). The link's check is done
  at each request (`app_public_survey`), so switching off stops every link
  at once.
- **Anonymity of the results (SV-T02s).** An anonymous response (an
  anonymous survey's class response, every public response) has no member,
  so no result, list or export can name its author; a group filter matches
  identified responses only. For a class survey, `MinAnonymousResults` = **5** (a global survey has none, see Global surveys): when a filtered
  set holds fewer than 5 anonymous responses, they are left out of the
  summaries, the response list and the single response (counted as
  `withheld`), so a professor who knows who answered (the respondents
  list) cannot read one or two students' answers. With a filter
  (`source`, `group`, `from`, `to`), the survey's anonymous responses the
  filter leaves out must also be none or at least 5, else the filtered
  set's anonymous responses are withheld too: the difference between the
  whole and the filtered results never shows one to four answers. Residual
  risk (stated,
  not closed): a professor who reads the results before and after one known
  student answers, or compares two date filters, can still single out an
  answer once 5 are shown; anonymous times kept to the UTC day limit the
  second.
- **Data rights (SV-T02s).** The student's export (`internal/datarights`)
  adds `survey_answers.csv` (her identified responses, one row per answer:
  class, survey, response, times, question key and label, grid row, value,
  other), `survey_participation.csv` (the surveys she answered and how
  often, anonymous ones too: whether, never what) and `survey_drafts.csv`
  (her drafts, anonymous surveys' too: a draft is always hers, as JSON).
  An anonymous response is never in it (nothing links it to her). The
  member delete cascades her identified responses, respondent rows and
  drafts; the anonymous responses stay (no member). The student purge
  deletes her drafts and keeps her identified responses and respondent
  rows with the "former" member (like grades), their free texts cleared
  (set to empty, 00173): the text of a short or long text, email, phone or
  institutional-ID question and every "other" text; the rows stay, so the
  results' counts hold. The merge moves them with
  the membership; two memberships of one class are a `merge_conflict`
  already, so responses never conflict. The class purge and the survey
  delete cascade everything.
- **Locks.** A submit and an edit lock the survey row (`FOR UPDATE`): the
  caps and the respondent count hold; a draft save takes a shared lock
  (`FOR SHARE`), so drafts do not wait on each other but wait on a submit.
- **Bounds.** Every read has a LIMIT; a form reads in four statements
  whatever its size, and is written in four (or three for the wording).
  Bodies: settings 64 KB, form 1 MiB, answers 256 KB.
- **Audit (ids and counts only)**: `survey.created` `{class, template}`,
  `survey.updated`, `survey.deleted`, `survey.form_changed` `{pages,
  questions, wording_only}`, `survey.access_changed` `{from, to}`,
  `survey.public_link_regenerated`, `survey.public_link_paused` `{paused}`,
  `survey.opened`, `survey.closed`, `survey.duplicated` `{class, from}`,
  `org.public_surveys_changed` `{enabled}`; the export's (§9)
  `survey.exported`, `survey.recipe_created`, `survey.recipe_updated`,
  `survey.recipe_deleted`. Responses are not audited (an anonymous response
  must not be tied to its author by the log); an export's audit holds ids
  and counts, never a value.

## 6. Notifications

Bell only: no email category, no template. Payload `{class, class_title,
survey, survey_title}`.

| Kind | To | When |
|---|---|---|
| `survey.opened` | the targeted active students (active accounts) | the first opening that takes effect at once (`opens_at` null or past) of a `signin` or `both` survey; marked by `open_notified_at`. A later `opens_at`: the sweeper tells them when it comes (SV-T02s) |
| `survey.reminder` | the targeted active students who have not answered | `reminder_hours` before `closes_at`, once (`reminded_at`); a new closing date or delay in the settings sends it again. Payload plus `closes_at` |
| `survey.closed` | the class's professor | the closing date passed: the sweeper closes the survey (`status` closed, `closed_at`, `close_notified_at`) and tells the counts, payload plus `responses`, `class_responses`, `public_responses`. Audited `survey.closed` `{class, reason: due, responses}` (system). A close by hand tells nobody |

The sweeper's task `surveys.run_due` (every minute, `surveys.DueEvery`)
reads `app_due_surveys` (at most 200 steps a kind a run) and runs each step
in its own transaction under the survey's lock, checking it is still due:
a step is marked on the row it locks, so runs that repeat or overlap do it
once. Opening and reminder notices only for a class and org not archived,
never for a `public` survey.

## 7. Tests

`internal/surveys` covers (`validate_test.go` and `public_internal_test.go`
are unit tests; `surveys_test.go` runs on the database):

- the engine (unit): every type, each code, the bounds, patterns
  (anchoring, size, complexity), numbers (exactness, steps, decimals),
  dates in a zone, choices, grids, rankings, rules (groups, depth, hidden
  questions and pages, empty operands);
- the form checks: settings per type, keys, ids, rules, defaults;
- the professor's routes, the lock, access modes, open and close,
  duplicate and templates;
- isolation: another professor, another org, the admin, impersonation, a
  student on professor routes, an untargeted, removed or other student;
- the student's list, read, draft, submit, edit and anonymity;
- the public link: 404s (unknown, paused, regenerated, closed, full, org
  off), the honeypot, the minimum time, the one-use token, the
  proof-of-work, the device and the rate limits;
- the admin switch; the bounded reads (the lists and a form read in a fixed
  number of statements whatever their size: `TestSurveyBoundedReads`);
- SV-T02s (`results_test.go`): the summaries per type, the filters, the
  response list, a single response, the respondents and the isolation
  (`TestSurveyResults`); the anonymity floor, no member in an anonymous
  list, the group filter (`TestSurveyResultsAnonymity`); the floor on
  what a filter leaves out, on a `both` survey (`TestSurveyResultsFilterFloor`);
  the choice query's bound (`TestChoiceBound`); the opening
  notice, the reminder and the closing job, each once over repeated runs
  (`TestSurveyJobs`); the export, the merge, the member delete and the
  purge (`TestSurveyDataRights`).
- SV-T05s: the engine (unit, `export_internal_test.go`): every pipeline
  operation with its edge cases and refused parameters, the missing rules,
  the output types, one-hot, the row operations, the date patterns, the
  three formats, formula injection, the size cap, the time budget, the
  plan's checks and the column bound; on the database (`export_test.go`):
  the formats and layouts, the column control, a missing rule, a
  replacement and one-hot in the file, the identity columns, the filters,
  the preview, the audit and the isolation (`TestSurveyExport`); the
  anonymity floor, no identity, the day-only times
  (`TestSurveyExportAnonymity`); the response bound
  (`TestSurveyExportBounds`); the recipes (`TestSurveyExportRecipes`).

Elsewhere: RLS (`TestCrossTenant` in `internal/db`: `surveys`,
`survey_responses`, `survey_recipes`), the member-delete, purge and merge FK maps
(`internal/classes`, `internal/attendance`, `internal/studentmerge`), and
the server's route list (`internal/server`).

## 8. Deferred

- The file-upload question and its data-rights functions (file cleanup,
  member delete, purge): not trivial, left for a task of its own.
- A word list of the text answers (the summaries give the latest texts);
  screens (SV-T06 the export studio, SV-T07 the results).
- Export metadata not stored by the responses: a response's duration, its
  language and a survey version (a new version is a duplicate: its id).
  A localized header row (fr, ar) and sheet names: the headers are the
  keys or the professor's names.
- The member-delete preview's counts do not list survey responses.
- Calculated fields, piping, quotas, randomised blocks, skip-to-page,
  multi-language questions (plan's defaults).
- The public limits are per process (one API instance).

## 9. The export engine (SV-T05s)

`internal/surveys/export.go` (the routes, the columns, the plan),
`exportops.go` (the operations), `exportwrite.go` (the formats),
`recipes.go`. The export is generated in the request from the stored
responses (never from data the web sends), then sent; nothing is kept on
the server. A configuration (a recipe's body, `ExportConfig`):

```
{layout, multi, separator,
 columns: [{source, include, name, type, date_format, zone, missing, pipeline, onehot}],
 rows: [{op, ...}],
 format: {type, delimiter, quote, quote_all, bom, line_ending, decimal_comma, dictionary, log, lines}}
```

Unknown fields are refused (400 `bad_request`); a stored recipe is read
strictly too.

- **Library decision.** The standard library only, as the gradebook
  export: `encoding/csv` is not used for writing (its quoting is fixed),
  a small writer handles the delimiter, the quote character and quoting
  every field; JSON with `encoding/json`; XLSX with the repository's
  streaming writer `internal/xlsx` (`archive/zip`), which gains several
  sheets (`NewBook` names them up front, so the package parts, with
  `[Content_Types].xml` first, still lead the file as in the other
  exports) for the dictionary and the log. No new
  dependency in `go.mod`; `golang.org/x/text` (already there) removes the
  accents.
- **Columns.** `available` lists them. Metadata: `_response_id`,
  `_source`, `_submitted_at`, `_updated_at` (the org's zone, RFC 3339; an
  anonymous response's day only, as stored), and on an identified survey
  only the identity columns `_student_name`, `_student_id` (the confirmed
  institutional ID) and `_groups` (the group names); a public response
  has none. **Wide** (default): one column per question, named by its
  key; a choice's "other" text in `{key}.other`; `multi`: `joined`
  (default: a multiple choice's values, a ranking's order, a grid's
  `row=column` pairs, in one cell joined by `separator`, default `; `) or
  `expanded` (`{key}.{option}` 0/1 for a multiple choice, `{key}.{row}`
  for a grid, `{key}.{item}` the place for a ranking). **Long**: the
  metadata plus `question` (the key), `label` (not by default), `item` (a
  grid's row, a ranked item), `value`, `other`: one row per response and
  question (per grid row; expanded: per chosen value or ranked item). A
  header defaults to the column's id with `_` for `.` (`{column}_{value}`)
  and without the metadata's leading `_`. `columns` absent: every column
  but the identity ones and `_updated_at`, in order; given: those listed,
  in that order (`include: false` keeps a column for a row step and
  leaves it out of the file). A name is 1–100 characters; two equal
  names: 400 `duplicate_column_name`.
- **Per column, in order:** the pipeline, the output type, the missing
  rule, one-hot.
  - **Pipeline** (at most 20 steps; a list is joined by the first text
    step): text `trim`, `collapse_whitespace`, `upper`, `lower`, `title`,
    `remove_accents`, `remove_punctuation`, `remove_digits`, `truncate`
    `{length}`, `pad` `{length ≤ 1,000, char, side left|right}`,
    `regex_extract` `{pattern, group, ignore_case}` (no match: missing),
    `replace` `{rules: [{from, to, regex, ignore_case, first}]}` (1–50,
    in order; literal or RE2 with `$1` groups; every occurrence unless
    `first`; a pattern matching the empty text is refused), `lookup`
    `{pairs: [{from, to}] | csv, ignore_case}` (literal replacements in
    one pass, the longest `from` first, so a result is never replaced
    again: `a→b, b→c` turns `a` into `b`; the first of two equal `from`
    wins; the CSV is two columns, comma or semicolon, a `from,to` header
    skipped; ≤ 1,000 pairs); numbers `round` `{decimals 0–10}`,
    `floor`, `ceil`, `abs`, `clamp` `{min, max}`, `scale` `{method:
    minmax|zscore}` (a constant column gives 0), `unit` `{multiply, add}`,
    `bin` `{edges | bins, labels}` (`[a, b)`, the last closed; outside:
    missing), `to_number` `{decimal: dot|comma}` (spaces and thousands
    marks dropped; not a number: missing); categories `label_encode` (the
    declared options' order, then the others sorted, from 0; a multiple
    choice or a ranking is encoded by its joined text, one code per
    combination),
    `ordinal` `{pairs: value → number}` (unmapped: missing), `map`
    `{pairs | csv, ignore_case, default: keep|blank|value, value}`,
    `group_rare` `{min_count ≥ 2, label}`; dates `parse_date` `{format}`,
    `format_date` `{format}`, `extract` `{part: year|month|day|weekday
    (ISO, Monday 1)|hour|minute}`, `diff` `{column | date, unit:
    days|hours|minutes}` (this minus the other column's stored value or
    the date); booleans `bool_map` `{true, false}` (`true yes y 1 oui vrai
    نعم`, `false no n 0 non faux لا`); identity `anonymize` `{mode:
    pseudonym|drop}` (identity columns only; the pseudonym `P-` and an
    HMAC-SHA-256 of the member under a key random per export: stable in
    one file, never across two). A number step leaves a non-number as it
    is (logged `skipped`). Date patterns use `yyyy yy MM dd HH mm ss` and
    punctuation, no other letter or digit (≤ 50); a day that does not
    exist is refused. A result is cut to 32,767 characters (a
    spreadsheet cell).
  - **Type**: `text`, `integer`, `decimal`, `date` (`date_format` `iso`
    or a pattern, `zone` for the response times), `boolean`; none: a
    number or yes/no column whose every value still reads as one keeps
    it, else text (a text of digits stays text). A value that does not
    convert becomes missing (logged `invalid_{type}`).
  - **Missing** `{empty: spaces|exact, tokens, action, value, order_by,
    flag}`: missing is null, empty (or only spaces, the default) or one
    of the tokens (≤ 20, trimmed, any case). Actions: `blank` (default),
    `placeholder` (written as is, even in a typed column), `mean`,
    `median`, `min`, `max` (of the numbers; rounded in an integer
    column), `mode` (ties: the smallest), `ffill`, `bfill` (in
    `order_by`'s order, else the rows'), `drop_row`; `flag` adds
    `{name}_is_missing` (1/0).
  - **One-hot** `{prefix, separator, drop_first, min_count, other_label,
    missing_column}`: one 0/1 integer column per category
    (`{prefix}{separator}{value}`, default the column's name and `_`; the
    declared options first, then the others sorted; a list counts each
    value, so a multiple choice gives one column per option and its
    "other"), categories seen fewer than `min_count` times in one
    `other_label` column (default `_other`), an optional
    `{prefix}{separator}_missing` column; a category with the name of
    either is refused (400 `invalid_recipe`: set `other_label`). A one-hot
    column keeps its values as they are (no output type).
- **Rows**, after the columns (at most 10 steps, naming columns by id,
  derived ones too): `dedupe` `{columns, keep: first|last}`, `filter`
  `{conditions (1–20): [{column, op: eq|ne|lt|lte|gt|gte|contains|
  not_contains|empty|not_empty, value}], combine: and|or}` (numbers
  compared as numbers), `sort` `{by: [{column, desc}]}` (1–5, nulls
  last), `sample` `{n}` (the first n). The rows start oldest first.
- **Formats.** CSV: delimiter `,` (default), `;` or `|`; quote `"` or
  `'`; quoting when needed or every field; UTF-8 with or without the BOM;
  CRLF (default) or LF; numbers with a dot or a comma. XLSX: the
  `responses` sheet, optional `dictionary` (name, source, label, type,
  steps) and `log` (column, step, count) sheets; numbers as numbers.
  JSON: an array of records (keys the names, in order; numbers, booleans,
  texts, null) or JSON Lines.
- **Formula injection.** In CSV and XLSX (headers, cells, the dictionary
  and the log) a text starting with `=`, `+`, `-`, `@` (judged on the
  trimmed text; their full-width forms too), a tab or a carriage return
  is prefixed with `'`, as the gradebook export does. A number written as
  a number needs none; JSON is left as is.
- **Bounds.** 2,000 responses in the filtered set (409
  `too_many_responses`: narrow with the filters); 200 columns in the file
  after every expansion (400 `too_many_columns`); a table of 1,000,000
  cells and a file of 32 MiB (409 `export_too_large`), the one-hot and flag
  columns counted before they are made (a column left out of the file
  still counts in the cells); the steps may add at most 64 MiB to the
  table, and a replacement stops a cell past 128 KB before cutting it
  (409 `export_too_large`); 20 seconds (503 `export_timeout`, checked
  between steps and every 1,024 cells inside one); a body of 64 KB; 500
  `columns` entries, the per-step bounds above. Patterns are RE2, ≤ 200
  characters and 2,000 instructions (the form's bounds), so linear time.
  The answers are read in one statement whose LIMIT is the responses
  times the read questions' rows. Measured within the budget, so no
  streaming: the file is built in memory (bounded) and sent once whole,
  which also lets an error answer as JSON.
- **Anonymity.** An anonymous survey has no identity column (asking for
  one, or naming one in a step: 400 `identity_on_anonymous`); a public
  response has none on any survey. The anonymous responses of the
  filtered set follow the results' floor (§5): fewer than
  `MinAnonymousResults`, or a filter leaving one to four out, and they
  are left out (`counts.withheld`). Response ids are random and anonymous
  times (an anonymous survey's class responses and every public
  response) are kept to the UTC day, so no column ties a response to its
  author; the audit holds counts only. The row steps (`filter`,
  `sample`, `dedupe`) and `drop_row` run on the set that passed the
  floor and can leave fewer than five anonymous rows in the file: this
  is accepted, as each of those rows is already readable one by one in
  the response list and the single response once the floor is met, so a
  smaller file shows nothing the professor could not already read; the
  floor guards the set the request reads, not the file's rows.
- **Recipes** (`survey_recipes`, 00171): `{name, config}` per survey, at
  most 50; reusable on another survey whose columns exist (checked at the
  copy and at each export: 400 `unknown_column`).

## 10. Global surveys (SG-T02s)

Plan: `docs/plans/SURVEYS-GLOBAL.md`. Data: migration 00174 (`scope`,
`owner_id`, a nullable `class_id`, the four `surveys_scope_*` and
`surveys_global_*` CHECKs, the child FKs on `(survey_id, org_id)`). A
global survey belongs to no class: its `owner_id` is the professor who
created it, in the org that was active. It is answered only through its
public link, with a validity date.

**Ownership: owner only.** Every route below answers only the survey's
owner in the active org: another professor of the org, or anyone of
another org, gets 404; a student or the platform admin 403; an
impersonating admin reads, and writes answer 403. The write queries are
owner-scoped as well as id- and org-scoped, so a global write never
matches another owner's survey.

**Routes** (`authz.Professor`, in `authz.Registry`): the class routes of §2
under `/app/global-surveys` instead of `/app/classes/{id}/surveys`, served
by the same handlers: list (`{surveys, public_allowed}`), create, read,
settings, delete, form, access, `public-link/token`, `public-link`, open,
close, duplicate, results, responses, one response, export, preview and
recipes. `…/respondents` is not registered (404). No student route serves
a global survey (student queries go through class membership).

**Fixed settings** (`surveys_global_shape_check`): access `public`,
`anonymous` true, `allow_edit` and `allow_draft` false, `max_responses` 1,
no `group_ids`, no `reminder_hours`. A create or `PUT` naming another value
answers 400 `invalid_survey` with the field in the message (an omitted
`allow_draft` or `max_responses` takes the fixed value; `anonymous` must
be sent true).

- **Create** `POST /app/global-surveys`: the settings, `template` and
  `locale`, `public_cap` (1 to 5,000, default 500; 400 `invalid_access`)
  and `proof_of_work` (default true). A draft with access `public` and a
  new token. 409 `public_surveys_off` when the org does not allow public
  surveys, `too_many_surveys` past 200 global surveys per owner and org.
  `public_cap` and `proof_of_work` are refused on a class create and on
  any settings `PUT` (400 `invalid_survey`).
- **Settings** `PUT …/{sid}`: once opened (open or closed) the validity
  date stays (400 `closes_at_required` when cleared) and is at most 366
  days after `max(now, opens_at)` (400 `invalid_survey`); a draft with both
  dates has the same bound between them.
- **Access** `PUT …/{sid}/access`: only `public` (400 `invalid_access`);
  the cap and the proof-of-work change at any time, the org's switch off
  included.
- **Open**: 409 `closes_at_required` without a validity date (no default
  30 days), `closes_at_passed`, `public_surveys_off`,
  `too_many_open_surveys` past 20 open global surveys of the owner; 400
  `invalid_survey` when the date is more than 366 days after the opening.
  The owner's creates and openings are serialized by an advisory lock, so
  the bounds hold under concurrency. No student is told.
- **Pause and token**: as for a class survey; resuming needs the org's
  switch (409 `public_surveys_off`).
- **Duplicate**: the copy is global, a draft, public with a new token and
  the source's cap; 409 `public_surveys_off` when the switch is off,
  `too_many_surveys`. Copying across scopes is deferred.
- **Delete**: the form, responses, answers, devices and recipes go with it
  (the `(survey_id, org_id)` FKs cascade).

**Read-only.** The org archived: writes answer 409 `survey_read_only`
with the reason (`org_archived`) in the message; reads and the export
still work; the link stops (`app_public_survey`). The owner's membership
ended: the session leaves the org, so every route answers 404, and the
link stops. The org's switch off: the link answers 404, a draft
stays editable.

**Results and export.** The same engines. `counts.class`, `targeted` and
`respondents` are 0 and `rate` null. A global survey has no floor
(`minAnonymous` = 1, owner's request 2026-12-12): every response shows from
the first one, since no class respondents list ties an answer to a
student; `min_anonymous` answers 1. The `source` filter is accepted; `group`
answers 400 `invalid_filter`. The export file is
`{title}_enquete_{YYYY-MM-DD}_{HHmm}.{ext}` (`httpx.TitledExportDisposition`).

**Recipes.** A recipe `from` may come from any survey the caller owns, in
either scope. `GET /app/surveys/export-recipes` lists the recipes of the
caller's class and global surveys; a global survey's has `class_id` and
`class_title` null.

**Audit.** The same events, with `class: null` and `scope: global` in the
metadata (`survey.created`, `updated`, `deleted`, `form_changed`,
`access_changed`, `public_link_regenerated`, `public_link_paused`,
`opened`, `closed`, `duplicated`, `exported`, `recipe_*`). Responses stay
unaudited.

**Jobs.** `survey.opened` and `survey.reminder` are never sent for a global
survey (the opening and reminder steps join a class). The sweeper closes a
global survey at its validity date and tells its owner `survey.closed`
`{class: null, class_title: null, survey, survey_title, scope: global,
responses, class_responses: 0, public_responses}`; the web links it to the
global survey's page. Audited `survey.closed` `{class: null, scope: global,
reason: due, responses}`.

**Data rights.** A global survey has no member and no account: the
student export, the member delete, the merge and the purge leave its rows
untouched. Global surveys are not in the professor's data export
(deferred).
