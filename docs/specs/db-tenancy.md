# Database tenancy and RLS

How Kourassa isolates orgs in Postgres. Code: `backend/internal/db`
(`InTx`, `Migrate`), migrations `00001_app_role.sql` and
`00002_platform.sql`, tests in `internal/db/*_test.go`, harness in
`internal/testdb`.

## Roles

| Role | What runs as it | RLS |
|---|---|---|
| The `DATABASE_URL` user (`kourassa`, the official image's superuser in production) | Migrations, startup (seeding, creating `kourassa_api`), tests' seeding | Bypassed (superuser / owner) |
| `kourassa_api` (`LOGIN NOSUPERUSER NOBYPASSRLS`, member of `kourassa_app`; user and password from `API_DATABASE_URL`) | The request pool: every handler connection | Applies |
| `kourassa_app` (`NOLOGIN`, created by migration 00001) | Holds the table grants; every request transaction switches to it with `db.InTx` | Applies |

The request pool connects as `kourassa_api` when `API_DATABASE_URL` is set
(production). At startup, after migrating, the API creates that role (or
updates its password) as the `DATABASE_URL` user (`db.EnsureLoginRole`, under
an advisory lock), then checks that the pool's user is neither a superuser nor
`BYPASSRLS` (`db.CheckRestricted`) and refuses to start otherwise. The owner
pool is closed once startup is done, so no superuser connection serves
requests, and an injected `RESET ROLE` or `SET ROLE` lands on a role that is
still subject to RLS and cannot assume the owner. The role cannot create or
alter tables.

Without `API_DATABASE_URL` (local dev, where `DATABASE_URL` is the Postgres
superuser) the request pool uses `DATABASE_URL` and logs a warning: RLS then
holds only because every request transaction goes through `InTx`, which runs
`SET LOCAL ROLE kourassa_app`. Request code never builds SQL from strings
(sqlc queries or fixed SQL with parameters only) and never uses parameterless
`Exec`/`Query`, which would accept several statements in one call.

`kourassa_app` gets explicit per-table grants in the migration that creates
the table. `TestSchemaTenancyRules` fails when a table has no grant. Tests that
exercise the production setup use `testdb.NewAPI`, which returns an owner pool
for seeding and a pool connected as a restricted `kourassa_api_test` role.

## Scope

```go
db.InTx(ctx, pool, db.Scope{OrgID: s.ActiveOrgID, AccountID: s.AccountID, Role: db.RoleProfessor},
    func(tx pgx.Tx) error { q := dbq.New(tx); ... })
```

| Setting | SQL accessor | Source |
|---|---|---|
| `app.org_id` | `app_org_id()` uuid | `sessions.active_org_id` (a student's own org) |
| `app.account_id` | `app_account_id()` uuid | the session's account |
| `app.role` | `app_role()` text | `platform_admin`, `professor`, `student` |
| `app.locale` | `app_name(fr, ar)` (00157) | `Scope.Locale`, else the request's (`db.WithLocale`), else `fr`: the language names are shown in ([`i18n.md`](i18n.md) "Names on the server") |

Rules for the scope:

- **Impersonation** sets `Role` to the impersonated account's role (and
  `OrgID` to its org), never `platform_admin`; otherwise the admin clauses in
  the policies would widen what the impersonation can see.
- **Only transaction-local settings.** Inside `InTx` use `SET LOCAL` or
  `set_config(..., true)` only. A session-level `SET` (or
  `set_config(..., false)`) outlives the transaction and leaks to the next
  user of the pooled connection.

`Scope.ReadOnly` opens the transaction `READ ONLY` (impersonation).

Unset or empty settings read as NULL, and `org_id = NULL` is never true, so
a transaction without an org scope sees no org-scoped rows and cannot write
any. Work that happens before a scope exists (login by email, session lookup
by token hash, a failed-login audit row) still goes through `InTx` with an
empty `db.Scope{}`: it sees only the platform tables and `org_id IS NULL`
rows. Using the owner pool directly bypasses RLS: only migrations, startup
(seeding) and tests do that.

## Which tables have RLS

| Kind | Tables now | Policy |
|---|---|---|
| Platform | `orgs`, `sessions`, `jobs` (also `password_resets`, `email_verifications`, `account_emails`, `account_email_proposals`: see `TestSchemaTenancyRules`) | None. `orgs` and `sessions` are read before a scope exists (session by token hash, org by slug or join link); access control is in `authorize()` (M0-T05), and queries filter explicitly. `jobs` (migration 00005) is background work, not tenant data: the request role enqueues and the worker claims under an empty scope, with `SELECT, INSERT, UPDATE, DELETE` and no `TRUNCATE`; see [`jobs.md`](jobs.md). |
| Org-scoped | `accounts`, `org_memberships`, `audit_log` | Enabled and forced (below) |
| Org or owner (`files`, migration 00013) | `files` | Org files: the standard org rule; professor files (`org_id` NULL): `owner_id = app_account_id()`; the platform admin reads every row (usage). See [`files.md`](files.md). |
| Professor-owned (M1+: `courses`, `sections`, ...) | `courses`, `course_sections`, `course_items`, `course_files`, `questions`, ... | `SELECT app_enable_owner_rls('<table>')`; the shared course content also has the collaborator policies (below, M10-T04a) |
| Course shares (`course_collaborators`, migration 00109) | `course_collaborators` | The owner (`owner_id = app_account_id()`) for every command; the collaborator reads their own rows (`professor_id = app_account_id()`) |
| Org-scoped (M1+: `classes`, `attendance_*`, ...) | none yet | `SELECT app_enable_org_rls('<table>')` |

Every table not listed as a platform table in `TestSchemaTenancyRules` must
have RLS enabled and forced, so a new table cannot silently skip it.

Policies in place:

- **Standard org table** (`app_enable_org_rls`): one policy for all commands,
  `org_id = app_org_id()` for both `USING` and `WITH CHECK`.
- **Standard owner table** (`app_enable_owner_rls`):
  `owner_id = app_account_id()`. Students never read professor-owned rows
  through this policy; the server reads course content for them after
  checking class membership and release rules.
- **`accounts`** (migration 00004, one policy per command):
  - *select*: `org_id IS NULL` (professors and platform admins, global identities
    that login looks up with no scope), `org_id = app_org_id()` (a student in
    its org) or `id = app_account_id()`. Student rows are invisible to other
    orgs and to a scopeless transaction.
  - *insert*: a global row by the platform admin; a professor row by anyone
    (invite acceptance, authorized by the invite token in the app); a student
    row inside the scoped org. Never a `platform_admin` row outside the admin's
    own scope.
  - *update / delete*: the account itself, a student of the scoped org (only from a
    professor scope: a student cannot touch a classmate), or (platform admin) a
    global row. A password reset runs in the account's own scope after
    the reset token is verified.
  - *column grants*: `kourassa_app` may update profile, credential and status
    columns only, not `id`, `kind`, `org_id` or `created_at`.

  The login lookup is `GetGlobalAccountByEmail` (`org_id IS NULL`); a student's
  login (M1-T04) happens inside the org scope fixed by the join link. Session
  resolution reads the session by token hash first (no RLS), then the account
  under `Scope{AccountID, OrgID: sessions.active_org_id}`.
- **`org_memberships`**: the standard org rule, or `app_role() =
  'platform_admin'` (the admin manages professors in every org, ROADMAP 2.3).
  A professor can also **read** their own memberships in every org (the org
  switcher), but writes stay in the scoped org.
- **`audit_log`**: read within the org, or everything for the platform admin.
  Insert within the org, or with `org_id` NULL (platform events such as a
  failed login, written without a scope). No UPDATE/DELETE grant, and a
  trigger rejects UPDATE, DELETE and TRUNCATE for every role. The trigger
  guards against application and migration mistakes, not against the
  superuser, who can disable or drop it. Inserts do
  not use `RETURNING`, because returned rows must also pass the SELECT
  policy.

- **Course collaborators** (migration 00109, M10-T04a, `docs/specs/courses.md`
  "Sharing with named professors"): extra permissive policies, so the owner's
  `owner_isolation` is unchanged and they only add the shared courses' rows
  for their collaborator. Each asks `app_shared_courses(p_edit)` (SECURITY
  DEFINER, `search_path` pinned) through an uncorrelated sub-select, so it
  runs once per statement: the courses whose share row names
  `app_account_id()` in a professor scope (`app_role() = 'professor'`), the
  `edit` ones when `p_edit`, while both accounts are active professors
  (`app_professors_share_org`, executable by the definers only, so a request
  cannot ask it about any pair; since migration 00112, 2026-11-20, org
  memberships and orgs no longer matter: a share across orgs works, as the
  owner asked). A share row naming a student or an admin scope gives nothing.

  | Table | Every role | `edit` only |
  |---|---|---|
  | `courses` | SELECT | UPDATE (the course lock and the syllabus; the column grants are unchanged and the API keeps the title, description and language the owner's) |
  | `course_sections`, `course_items`, `questions` | SELECT | INSERT, UPDATE, DELETE (rows keep the owner's `owner_id`: the `(course_id, owner_id)` foreign keys hold it) |
  | `course_files` | SELECT | none |
  | `files` | SELECT of a professor `course_file` linked to a shared course | none (uploads, links and their release stay the owner's; the restrictive delete policy is unchanged) |

  The `files` policy (replaced by migration 00110) asks the definer
  `app_shared_course_file(id)` per candidate row, after its cheap column tests
  (`org_id IS NULL`, `purpose`, `app_role() = 'professor'`, not the caller's
  own file): one probe of `course_files_file_idx`. 00109's uncorrelated
  sub-select made every files query (the owner's, a student's, the chat's)
  build a scan of `course_files`; a definer is never inlined, so the planner
  cannot turn it back into one (checked with `EXPLAIN` as `kourassa_app`: a
  download by id is one index scan on `files`, no `course_files` scan).

  Nothing on `classes`, quizzes, attempts, rubrics, AI drafts or releases.
  `app_colleague(p)` and `app_find_colleague(email)` (definers) answer for the
  transaction's account only; `app_shared_course_class_ids(course)` lists the
  owner's classes of a course for its edit collaborators (`content.updated`).
  The definers read `course_collaborators` through `share_lookup` (SELECT to
  the migrating role), like the other `*_lookup` policies.

`FORCE ROW LEVEL SECURITY` is defense in depth: it makes a non-superuser
owner subject to the policies too. It does not affect the production
superuser. A data migration run by a non-superuser owner would then see no
rows, so the migrating user must stay a superuser (or get `BYPASSRLS`).

The platform admin's org-wide access is limited to the tables ROADMAP 2.3
lists (orgs, professors, invites, audit, usage, feedback). Academic tables use
the standard org policy only; the admin reaches them through read-only
impersonation, which sets the impersonated org's scope.

Org configuration the admin manages (academic years and semesters, M0-T11)
also uses the standard org policy, with no admin clause: an admin request
runs with `Role: platform_admin` and `OrgID` set to the org named in the URL
(`/app/admin/orgs/{orgId}/…`), so each transaction reaches that one org.
That scope is built from the URL by the admin route itself, after the
`Platform` access check; it never comes from a session or an impersonation.

Orgs are archived (`archived_at`), never deleted: `kourassa_app` has no
DELETE on `orgs`.

## Adding a table

1. In the migration: create the table, `GRANT` the needed privileges to
   `kourassa_app`, then `SELECT app_enable_org_rls('t')` or
   `SELECT app_enable_owner_rls('t')` (or write explicit policies like
   `org_memberships`, and say why).
2. Add a `testdb.CrossTenantCase` to `TestCrossTenant` and the table's
   queries to `TestRLSParity`.
3. Keep queries filtering by `org_id` explicitly as well: RLS is the second
   line, and the parity test checks that both agree.

## Migrations

- goose, embedded in the binary, run at API startup (`db.Migrate`) after the
  database answers (startup waits up to 60 s). goose's Postgres session
  advisory lock serialises concurrent starts; a waiting instance retries
  for up to 5 minutes.
- Additive only (expand/contract, ROADMAP 2.9). A rollback redeploys an
  older binary on a newer schema: when the database has versions the binary
  does not know, startup logs a warning and continues.
- Ids are UUIDv7 generated by the app (`db.NewID`): time-ordered, so inserts
  append to the primary-key index and ids sort by creation for keyset
  pagination. Postgres 17 has no `uuidv7()`; with Postgres 18 it could become
  a column default.

## Query scope lint

Every sqlc query that touches a table with RLS must name `org_id` (or
`owner_id`) itself, or carry a `-- scope-exempt: <reason>` line: see
[`authz.md`](authz.md). RLS is the second line of defence, not the only one.

## Known gaps

- Anyone can insert a *professor* account (invite acceptance has no scope yet).
  The invite flow (M0-T12/T13) checks the token in the app; a professor without
  an org membership has no power.
- `CREATE ROLE ... PASSWORD` sends the password in the statement text, so
  Postgres `log_statement = ddl` (or higher) would log it. The production
  database does not set that.
