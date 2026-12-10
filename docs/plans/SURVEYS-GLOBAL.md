# Surveys: class surveys and global surveys (plan)

Owner request 2026-12-10. Builds on the deployed surveys (v2.9, plan
`docs/plans/SURVEYS.md`, spec `docs/specs/surveys.md`, migrations 00171-00173).
The decisions below are taken by the planner. The owner may overturn any of them.

## Owner request (intent)

Surveys also live outside a class. There are two kinds:

1. **Class survey** (as today): it belongs to a class. Students see it once
   it is open and get a visible alert when it opens. **Anonymity stays
   optional for each survey**: the existing `anonymous` flag and its rules
   (no `allow_edit`, no institutional-ID question, the floor of 5) do not
   change. Access stays `signin`, `public` or `both`, as today.
2. **Global survey** (new), for research: it belongs to no class, is not
   meant for students, and is answered through a public link with a
   validity date.

Everything inside stays the same for both kinds: the builder, the answers,
the validation engine, the results, the export and its recipes, the
anonymity floor and the data rights.

## 1. Data model (migration 00174, additive)

`surveys` gains:

- `scope text NOT NULL DEFAULT 'class' CHECK (scope IN ('class','global'))`.
  Existing rows become `class` and stay valid.
- `owner_id uuid REFERENCES accounts(id)`: the professor who owns a global
  survey. It is set only for global surveys. A class survey's owner is
  still read from its class, so the owner is never stored in two places
  and nothing needs a backfill.
- `class_id` becomes nullable: `ALTER COLUMN class_id DROP NOT NULL`.
- `UNIQUE (id, org_id)`, the target of the new child FKs.

CHECKs on `surveys` (named, all true for existing rows):

| Constraint | Rule |
|---|---|
| `surveys_scope_class_check` | `(scope = 'class') = (class_id IS NOT NULL)` |
| `surveys_scope_owner_check` | `(scope = 'global') = (owner_id IS NOT NULL)` |
| `surveys_global_shape_check` | `scope = 'class' OR (access = 'public' AND anonymous AND NOT allow_edit AND NOT allow_draft AND max_responses = 1 AND group_ids = '{}' AND reminder_hours IS NULL)` |
| `surveys_global_validity_check` | `scope = 'class' OR status = 'draft' OR closes_at IS NOT NULL` |

`access = 'public'` already forces a `public_token` and a `public_cap`
through the existing CHECKs. A global survey therefore always has its link,
its cap and the proof-of-work setting.

**Global surveys are identity-free by construction.** This is a decision
for global surveys only and does not touch the class `anonymous` option.
A global survey has no class, no members and no accounts that answer.
Every response is `source = 'public'` with `member_id` NULL, which the
existing `survey_responses_member_check` already enforces. There are no
`survey_respondents` and no `survey_drafts` rows. `anonymous` is stored as
true so that the floor, the export's `identity_on_anonymous` check and the
day-only times apply unchanged. An institutional-ID question stays refused,
because both the public rule and the anonymous rule apply.

**`max_responses` = 1.** It only counts the answers of a student account.
On a global survey, one answer per device is the existing cookie rule.
**`public_cap`** is 1-5,000 as today, and the builder offers 500 by
default. **`reminder_hours`** does not apply and must be NULL.
**`closes_at`** is the link's validity date. It is required to open the
survey and may be at most 366 days after `max(now, opens_at)` (400 `invalid_survey`), checked at open and at every edit of a survey that is no longer a draft.
`opens_at` stays optional. If set, the link answers only from that date.

Child tables with `class_id`: `survey_pages`, `survey_questions`,
`survey_options`, `survey_logic`, `survey_responses`, `survey_answers`,
`survey_public_devices` and `survey_recipes`.

- `class_id DROP NOT NULL`.
- Add `FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON
  DELETE CASCADE`, with an index on `(survey_id)` where one is missing.
  This is needed because a composite FK with a NULL column is not checked
  and does not cascade (MATCH SIMPLE). The new FK keeps every child row in
  its survey and makes the survey delete cascade for both scopes.
- The old FK `(survey_id, class_id, org_id)` stays. For class rows it
  still ties the child to the survey's class and still cascades from the
  class.
- Rule for the code: a child row always takes `class_id` from the loaded
  survey row, never from the request. The test in §5 checks that no child
  of a class survey has a NULL `class_id`.
- `survey_respondents` and `survey_drafts` keep `class_id NOT NULL`: they
  are for class surveys only.

Functions (replaced in 00174, the same way 00172 and 00173 replaced
`app_purge_student`):

- `app_public_survey(token)`: `LEFT JOIN classes`. The owner is
  `COALESCE(c.owner_id, s.owner_id)` and must be an active account with an
  active org membership. The class must not be archived when the survey
  has one. The org must allow public surveys and must not be archived. The
  function returns `class_id`, which may be NULL.
- `app_due_surveys(now, limit)`: the closing step uses a `LEFT JOIN
  classes`, so global surveys are also closed when due. The opening and
  reminder steps keep their inner join with classes, so global surveys are
  never in them. Add one partial index if the closing scan needs it:
  `(closes_at) WHERE status = 'open'` already covers both scopes.
- Index `surveys_owner_global_idx ON surveys (org_id, owner_id, created_at)
  WHERE scope = 'global'`.
- RLS: no change. Forced org RLS stays on every table, and ownership is
  checked in the queries, as for class surveys. The `purge_class` and
  `member_delete` policies and the purge functions act on class rows by
  `class_id` or `member_id`, so global rows are never touched by them.

### Ownership: decided **owner only**

A global survey is seen and edited only by its `owner_id`, inside the
active org. This holds for every route: list, read, write, results, export
and recipes. Another professor of the org, or anyone from another org,
gets 404. A student or the platform admin gets 403.

Why:

- Class surveys work this way already. The codebase has no co-professor
  model.
- A research survey's raw answers can be sensitive, so sharing them would
  need a permission model of its own.
- Sharing with colleagues is deferred.

The read-only state of a global survey: the org is archived (writes answer
409 `survey_read_only` with `{reason}`; reads and the export still work).
**As built (SG-T02s, reviewed):** when the owner's membership or account is
not active, the session already drops the org, so every global route answers
404, like a class a disabled professor cannot reach; the link stops through
`app_public_survey` and the admin can export after reactivating the
membership. The
admin's org switch `public_surveys_enabled` **still applies**: when it is
off, global links answer 404 like class links. Creating a global survey,
opening it and resuming a paused link answer 409 `public_surveys_off`.
Drafts stay editable while the switch is off.

Bound: at most 200 global surveys per owner and org (409
`too_many_surveys`), and at most 20 **open** at once (409
`too_many_open_surveys`). The second bound limits how much public surface
one account can expose.

## 2. Routes (authz.Registry)

**Decision:** a parallel base, `/app/global-surveys`, that reuses the same
handler functions. The class routes stay unchanged, so the deployed web
and tests keep working. The wildcard does not collide with the literal
paths `/app/surveys/templates` and `/app/surveys/export-recipes`.

Refactor (one concern, no behaviour change for class surveys): the
handlers take a resolved **holder** instead of `dbq.Class`:

```
type holder struct { OrgID uuid.UUID; ClassID *uuid.UUID; OwnerID uuid.UUID;
  Title string /* the class's title, or "" */; Semester string;
  ReadOnly string /* reason, or "" */ }
```

`classHolder` uses `classes.Owned` for reads and `classes.Locked` for
writes, as today. `globalHolder` checks the actor is a professor with an
active membership in the active org, and a write takes the survey row
`FOR UPDATE`. `ownedSurvey` becomes `holderSurvey`. It loads the survey by
`id` and `org_id`, with `class_id = $class` for class surveys or with
`scope = 'global' AND owner_id = $actor` for global ones. Every child query
then reads by `survey_id` and `org_id`. The registration helper registers
one handler with both resolvers.

Global routes, all `authz.Professor`. Each one is the class route under
`/app/global-surveys` instead of `/app/classes/{id}/surveys`:

| Route | Notes |
|---|---|
| `GET /app/global-surveys` | `{surveys, public_allowed}`, newest first |
| `POST /app/global-surveys` | Body: settings, `template`, `locale`, `public_cap` (default 500), `proof_of_work` (default true). Creates a draft with access `public` and a token. 409 `public_surveys_off`, `too_many_surveys` |
| `GET, PUT, DELETE …/{sid}` | The `PUT` refuses global-invalid settings with 400 `invalid_survey` and a message naming the field: `anonymous` false, `group_ids`, `reminder_hours`, `allow_edit`, `allow_draft`, or `max_responses` other than 1. The web sends the fixed values. 400 `closes_at_required` when a non-draft survey's closing date is cleared |
| `PUT …/{sid}/form` | unchanged |
| `PUT …/{sid}/access` | Only `access: public` (400 `invalid_access` otherwise). `public_cap` and `proof_of_work` can change at any time |
| `POST …/{sid}/public-link/token`, `PUT …/{sid}/public-link` | unchanged |
| `POST …/{sid}/open` | 409 `closes_at_required` without a closing date (no automatic 30 days for global surveys), `closes_at_passed`, `public_surveys_off`, `too_many_open_surveys`; 400 `invalid_survey` when the closing date is more than 366 days away |
| `POST …/{sid}/close`, `POST …/{sid}/duplicate` | The copy stays in the same scope. Copying across scopes is deferred |
| `GET …/{sid}/results`, `…/responses`, `…/responses/{rid}` | Filters `source`, `from` and `to`. `group` answers 400 `invalid_filter` |
| `POST …/{sid}/export`, `…/export/preview`, recipes CRUD | unchanged. A recipe `from` may come from any survey the caller owns, in either scope |

`…/{sid}/respondents` is **not registered** for global surveys: a request
gets 404 from the mux. No student route serves global surveys: student
queries go through class membership, so they never match a NULL
`class_id`. The public routes keep the same paths; only the internal
`link.class` becomes nullable.

`GET /app/surveys/export-recipes` also lists recipes of global surveys,
with `class_id` and `class_title` null.

All new routes go into `authz.Registry`. The server's route-list test is
updated, and the impersonation rule is unchanged: writes answer 403.

## 3. Behaviour when `class_id` is NULL

- **Results:** the same engine. `counts.class` = 0, `targeted` = 0, `rate`
  null and `respondents` 0. The floor `MinAnonymousResults = 5` applies to
  every response, because all of them are anonymous. The `source` filter is
  accepted (only `public` matches anything). The filter floor rule is
  unchanged.
- **Export:** the same engine and checks. Identity columns are absent, as
  for any anonymous survey. The file name is
  `{title-slug}_enquete_{time}.{ext}`, which replaces `{class}_{semester}`.
  The audit `survey.exported` holds `{class: null, scope: global, …}`.
- **Recipes:** the same. The per-survey bounds are unchanged.
- **Data rights:** no member and no account, so the student export, the
  member delete, the purge and the merge have nothing to act on. A test
  proves they leave global rows untouched. Global surveys are not in the
  professor's data export. That is deferred and written in the release
  note.
- **Org lifecycle:** an archived org makes the survey read-only and stops
  its link. Nothing is deleted.
- **Audit:** the same events with `class: null` and `scope: global`, for
  example `survey.created {class: null, scope, template}`. Responses stay
  unaudited.
- **Notifications and sweeper:**
  - `survey.opened` and `survey.reminder` are never sent for a global
    survey: it has no students, and its access is public.
  - The auto-close at `closes_at` (the validity end) still applies.
  - `survey.closed` goes to `owner_id`, with a nil class in `notify.Account`
    and payload `{class: null, class_title: null, survey, survey_title,
    scope: 'global', responses, class_responses: 0, public_responses}`.
  - A close by hand still tells nobody.
- **Abuse (fully public research links):** all of the existing controls
  apply unchanged: the IP and link rate limits, the HMAC form token with
  its minimum time, the proof-of-work (16 bits, on by default), the
  honeypot, the device cookie, `public_cap`, a 404 for any non-answering
  link, `noindex` and `no-referrer`, and no file question. Added:
  - the validity date is required, and at most 366 days;
  - at most 20 open global surveys per owner;
  - the public page shows a fixed line, "Kourassa ne vous demandera jamais
    votre mot de passe" (fr/ar), because these links are spread more widely
    and could be misused for phishing.

  Accepted risks:
  - the limits are per process (one API instance);
  - a bot that clears cookies and solves the proof-of-work can fill the cap;
  - the professor can pause the link or rotate the token.

  Deferred: a "report this form" link and a quota of public responses per org.

## 4. Web

**Naming (owner, 2026-12-10): in the UI, the class feature is called "Polls" and "Sondages" is kept for the global ones.** Class context (class tab, phone sections sheet, student class tab and banner, class-scoped bells/emails, class results/export screens): fr "Polls" (singular "poll", "Nouveau poll", "Polls de la classe"), ar "استطلاعات" (class polls). Global context (the professor-level nav entry and its screens, the public page of a global survey, global bells): fr "Sondages" ("sondage"), ar "استبيانات". Shared components must take their wording from the scope (separate i18n key sets or a `{scope}` variant), never a hard-coded noun; the org switch card keeps saying public surveys ("Sondages publics") since it governs both. The scope refactor (SG-T03) introduces the scope-dependent keys and switches the class copy to "Polls"; SG-T04 adds the global copy; tests and e2e selectors that match French copy are updated.

- **Navigation:** a new professor entry "Sondages" (`surveys`, icon
  `clipboardList` or the closest available) that leads to
  `/workspace/$orgId/surveys`, the list of global surveys (testid
  `global-surveys-*`). Its detail page is `/workspace/$orgId/surveys/$surveyId`.
  The list shows the state, the validity date, the response count and a
  "Nouveau sondage" button (templates are offered too). When
  `public_allowed` is false, a notice replaces the create button. Class
  surveys stay in the class tab.
- **Reuse:** `surveys-api.ts`, `surveys-results-api.ts` and
  `surveys-export-api.ts` take a `SurveyScope = {kind:'class', classId} |
  {kind:'global'}` and build the base path and query keys from it.
  `SurveyDetail`, `SurveyBuilder`, `SurveyResults`, `SurveyExport`,
  `SurveyAccess` and `SurveyFilters` take `scope` instead of `classId`. The
  class tab passes `{kind:'class'}`, and its behaviour and testids stay the
  same.
- **Hidden for global:** groups, the anonymity toggle (shown as a fixed
  line "Réponses anonymes, aucun compte"), `max_responses`, edit and draft
  options, reminders, the respondents view, and the group and class-source
  filters.
- **Global access panel:** public only (no mode selector). It shows the
  link, a copy button, the QR, the cap, the proof-of-work, pause, and
  regenerate. A required **"Valable jusqu'au"** date sits next to it,
  prefilled with today + 30 days in the form and editable, and an optional
  start date.
- **Error copy:** fr/ar messages for `closes_at_required`,
  `too_many_open_surveys`, `survey_read_only` and `public_surveys_off`.
- **Bell:** the `survey.closed` copy for a global survey (no class title)
  links to the global detail page.
- **Public page:** the fixed no-password line.
- **Class alerts (owner point 1):** students already get the
  `survey.opened` bell. To make the alert visible, the student class page
  gets a banner "Sondage ouvert : répondre" for each open survey not
  answered yet, from the existing `GET /app/me/classes/{id}/surveys`
  (`can_submit`). This needs no server change. A cross-class home card
  would need a new `GET /app/me/surveys`; it is deferred.

## 5. Tests

Server (`internal/surveys`, on the database):

- **`TestGlobalSurveyLifecycle`:** create, the template, the form, access,
  open with and without a validity date, the 366-day bound, close,
  duplicate, delete with cascade on every child table, and
  `too_many_open_surveys`.
- **`TestGlobalSurveyIsolation`:** another professor of the same org and
  another org get 404; a student and the admin get 403; impersonation
  gets 403 on writes; a global id under a class base gets 404 and the
  reverse too; `respondents` gets 404; no student route lists it.
- **`TestGlobalSurveyPublic`:** the link answers; the org switch off gives
  404; the owner made inactive and the org archived give 404 and writes
  give 409 `survey_read_only`; the cap and the device rule hold.
- **`TestGlobalSurveyResultsExport`:** the floor under 5, the `group`
  filter refused, the file name, the audit `class: null`, and a recipe
  copied across scopes.
- **`TestGlobalSurveyJobs`:** auto-close at the validity end and the bell
  to the owner, once over repeated runs; no opening notice or reminder.
- **`TestSurveyChildClassConsistency`:** after every write path of a class
  survey, no child row has a NULL `class_id`.
- **The existing data-rights tests** (purge, merge, member delete): global
  rows are left untouched.
- **Elsewhere:**
  - `TestCrossTenant` gains a global survey row;
  - the migration's CHECKs are tested (a global survey with `signin` or
    with groups is refused);
  - the route list is updated.

Web: a list and detail test for the global scope (hidden fields, the
access panel, the required validity date), the class tab unchanged, and
the student banner. E2E (`make e2e-local`): a professor creates a global
survey from the nav, sets a validity date, opens it and answers through
`/s/{token}` with no account; the results show the withheld notice under
5 responses and the counts after 5; a CSV is exported; another professor
of the org cannot reach it.

## 6. Tasks (one at a time, ROADMAP §2.9 rules)

Each task is listed with its implementer, then its reviewer.

| Task | Implementer / reviewer | Scope | Acceptance |
|---|---|---|---|
| SG-T01s | Opus / Opus reviewer | Migration 00174 (§1) and the `holder` refactor (§2) with **no new route**. Class behaviour is unchanged | All existing survey, data-rights, RLS and route tests pass. The CHECKs hold on existing rows. The child FKs and the cascade are in place. `app_public_survey` and `app_due_surveys` are NULL-safe. `TestSurveyChildClassConsistency` passes. gofmt and vet are clean |
| SG-T02s | Opus / Opus reviewer | Global routes (§2), behaviour (§3), the 20-open bound, audit, jobs, recipes list, and the spec `docs/specs/surveys.md` gains a "Global surveys" section | The §5 server tests pass. The routes are in `authz.Registry`. There is no student path. The `survey.closed` payload is as in §3 |
| SG-T03 | Sonnet / controller review | Web scope refactor of the API clients and components, with class behaviour and testids unchanged | `tsc -b`, eslint and all tests are green. No visible change in the class tab |
| SG-T04 | Sonnet / controller review | Web: nav entry, global list and detail, the global access panel with the validity date, hidden fields, fr/ar copy, bell link, no-password line on the public page | Component tests pass; `data-testid` is on every control; `tsc -b` passes; the bundle budget holds |
| SG-T05 | Sonnet / controller review | Web: the student class banner for open, unanswered surveys | Test with 0, 1 and 2 open surveys; the banner hides after submit |
| SG-T06 | Sonnet / controller review | E2E journey (§5) and the release note `docs/releases/v2.10.md`, which states that global surveys are anonymous, need the org switch, and are not in the professor's data export | `make e2e-local` passes for the new spec and `surveys.spec.ts` |

Migration number 00174 is reserved by the controller for SG-T01s.
SG-T02s adds no migration unless review asks for one (then 00175).

## 6b. Public endpoint hardening (SG-T02h, owner requests 2026-12-10)

**Scope widened by the owner (2026-12-10): rate limiting also on the login page and on ALL public pages and unauthenticated endpoints**, not only surveys: sign-in (`POST /app/auth/login`, Google start/callback, signup, password reset and verification requests, student sign-in, join by code, invite lookup, contact form, check-in/QR public routes, the iCal feeds `/cal/`, `/public/...`, `/s/{token}` and the static SPA entry). The task starts with an inventory of every unauthenticated route (read `authz.Registry` for the public ones, plus the nginx locations) and a table in the spec: route, current limit (if any), new limit. Existing in-app limiters (e.g. `LoginRatePerMin`) are kept and extended with per-account-identifier throttling for sign-in (many IPs against one email), a short progressive delay after repeated failures without revealing whether the account exists, and the same bounded-memory rules. The nginx edge limits apply to `/app/auth/`, `/public/`, `/cal/` and the page entry points with separate zones per class of route.

A global survey page is open to anyone, so the public endpoints (`GET/POST /public/surveys/...` and the SPA page `/s/{token}`) must resist floods. Today: per-IP and per-link limits in memory, per process, in the API only. Add, in this order of value:

1. **Edge limit (nginx, `web/nginx/default.conf.template`)**: `limit_req_zone` per client IP on `/public/` (separate zones for reads and for POSTs, small bursts, 429 with `Retry-After`), a `limit_conn` per IP, and a request-body cap on `/public/` POSTs. The real client IP must come from the CapRover/front proxy header already trusted elsewhere (check how `TrustProxyHeaders` and the nginx `real_ip` settings work today; do not trust a spoofable header blindly).
2. **API global ceiling**: a per-process cap on all public-survey requests per second and a cap of in-flight public requests (503 with `Retry-After` beyond it) so one flood cannot starve the signed-in app; cheap rejections happen before any database access.
3. **Bounded limiter memory**: the in-memory limiters (per IP, per link, used form tokens, draft keys) must not grow without bound under many distinct IPs (cap the map size with eviction, sweep on a timer), and a test proves it.
4. **Per-link submit ceiling for global surveys**: a tighter per-link submit rate and the existing `public_cap`; an unknown or closed token costs one cheap lookup and is itself limited per IP (anti-enumeration of tokens).
5. **Headers and errors**: 429 always carries `Retry-After` and a stable `rate_limited` code, the web public page shows a friendly retry message (fr/ar), nothing leaks whether a token exists.
6. **Config and docs**: every limit is an env setting with a safe default and documented in `docs/specs/surveys.md`; a short ops note (`docs/ops/`) says that real volumetric DDoS protection needs the CDN/host layer (e.g. a proxy such as Cloudflare in front of the domain), which the app limits cannot replace.
7. **Tests**: limiter unit tests (bounded memory, window, burst), an API test that floods the public routes and still serves a signed-in request, and a check that the nginx config is syntactically valid (`nginx -t` in the ops image if the stack smoke allows).

## 7. Risks and open questions (decided defaults)

- **Nullable composite FKs:** covered by the new `(survey_id, org_id)` FK
  and the consistency test. Residual risk: a future query that filters
  child rows by `class_id` alone misses global rows. Rule: child rows are
  always filtered by `survey_id`.
- **Sharing a global survey with colleagues:** owner only for now; deferred.
- **Signed-in respondents** (colleagues answering with their account) on
  a global survey: not offered. Global surveys are public and anonymous only.
- **Copy across scopes** (class to global and back): deferred. Templates
  and recipe copy already cover the common need.
- **Export of more than 2,000 responses:** the bound is unchanged. Above it,
  export by date ranges. Raising it is a separate task.
- **The public page names no one:** a research survey identifies its author
  only through its description; the builder hints at this.
- **Professor data export** does not include global surveys: deferred and
  stated in the release note.
- **Production has no real data**, so the CHECKs and the FK validation run
  on test rows only. The migration still keeps existing rows valid.
