# Authorization

Code: `backend/internal/authz` (rules and route registry), harness in
`backend/internal/authz/authztest`. Who is signed in: [`auth.md`](auth.md).
Row-level isolation underneath: [`db-tenancy.md`](db-tenancy.md).

Three layers, each enforced in one place:

1. **Route access class**, declared when the route is registered.
2. **`authz.Authorize(actor, resource, action)`**, called by a handler once it has loaded the row.
3. **RLS** on the database, the second line (`db.InTx` scope).

## Route registry

Every HTTP route is registered through `authz.Registry.Handle(pattern, access, handler)`.
A test fails if code outside `internal/authz/registry.go` calls `mux.Handle` or
`HandleFunc`. The registry wraps the handler, in this order:

1. **Origin check** (mutating methods): an `Origin` header naming another host than
   `Host` is `403 bad_origin`. No `Origin` passes (curl, server-to-server).
2. **Session**: `auth.RequireSession`, `401 unauthenticated` (skipped for `Public`).
3. **Guard**: `authz.Guard(actor, access, write, impersonationWrite)`.
4. The handler.

| Access | Who | Used for |
|---|---|---|
| `Public` | anyone | health, login, logout (logout reads its own cookie, so it also works for an expired or impersonation session) |
| `Self` | any signed-in account | `/app/me`, own settings |
| `Platform` | platform admin only | the admin console: orgs, professors, invites, audit, usage, feedback |
| `Academic` | professors and students | classes, attendance, materials, quizzes, grades |
| `Professor`, `Student` | one role | narrower `Academic` routes |

The platform admin gets `403 forbidden` on every `Academic` route, reads
included (ROADMAP 2.3): academic data is reachable only through read-only
impersonation.

`Registry.Routes()` and `Registry.Mutating()` list what is registered; the tests
enumerate them.

## Read-only impersonation

An impersonation session (`sessions.impersonator_id` set, M0-T20) resolves to an
`auth.Actor` of the **impersonated** account with `ImpersonatorID` set
(`Actor.Impersonating()`). `Guard` and `Authorize` refuse every write for such an
actor with `403 read_only_impersonation`; the only exceptions are routes
registered with `authz.AllowDuringImpersonation()` (only
`POST /app/auth/impersonation/stop`; logout is `Public`). Start, stop, the
re-authentication and the banner: `docs/specs/impersonation.md`. "Reads that write" (lazily starting an attempt, marking something
read) are writes: a handler that does that must be a mutating route, or call
`Authorize(..., Update)` before writing.

As a backstop in the database, `Actor.Scope()` sets `db.Scope.ReadOnly` for an
impersonating actor, so `db.InTx` opens a `READ ONLY` transaction and Postgres
rejects any write (SQLSTATE 25006), including a "read that writes" that slipped
past the route classification; `httpx.Handle` and the WS dispatcher answer it
`403 read_only_impersonation` through `authz.ReadOnlyRefusal` (logged as an error;
the neutral `403 read_only` for an actor that is not impersonating). Anything legitimately written during
impersonation (the audit trail of the support session, M0-T20) uses its own
non-read-only scope. An impersonation session never slides: it ends at its fixed
expiry.

**WebSocket writes** use the same function: before handling a message that
writes, call `authz.Guard(actor, authz.Academic, true, false)` (adjust the access
class), and `authz.Authorize` for the resource. They are evaluated per message,
not once per connection.

## Authorize

```go
if err := authz.Authorize(actor, authz.Resource{Category: authz.OrgData, OrgID: class.OrgID}, authz.Update); err != nil {
    return err
}
```

The resource's owner comes from the row loaded from the database, never from the
request. Results: `nil`, `403 forbidden` when the actor's role can never do this,
`404 not_found` when the row belongs to another org or owner (so ids of other
tenants are not confirmed to exist; a missing id gives the same 404).

| Category | Rule |
|---|---|
| `PlatformData` | platform admin only |
| `OrgData` | professor or student whose `ActiveOrgID` equals the row's org |
| `OwnedData` | the owning professor only (students reach course content through a class) |
| `AccountData` | the account itself |

Domain packages add finer rules on top when they add their resources (class
membership, the read-only class predicate for student writes).

**Shared courses (M10-T04a):** a course route first resolves the caller's
role on the course from the database (`courses.Access`: `owner`, or the share
role `read`, `copy`, `edit`). An `OwnedData` course another professor shares
with the caller is then served per role: unknown or not shared `404`, shared
but the role is short of the route's (`read` or `copy` on a write, any
collaborator on the owner's routes: settings, uploads, sharing, releases,
uses, rubrics, AI drafts) `403 forbidden`. The table of routes per role is in
`docs/specs/courses.md` ("Sharing with named professors"); the course files'
download follows it (`docs/specs/files.md`).

## Isolation harness (`authztest`)

- `NewWorld` seeds orgs A and B (each with a professor member), a platform admin, a
  student of A, and a session cookie for each, plus an impersonation session on
  A's professor.
- `CheckRegistry(routes)` runs the access matrix on every non-public route:
  anonymous 401, each kind that the class does not permit 403, impersonation
  writes blocked, foreign `Origin` blocked. Run it on the production registry
  (`server` test) and on any test registry.
- `RunIDOR(attacker, cases)`: sends endpoints addressed by the other tenant's ids
  and requires 403/404 with no victim data in the body. **Every endpoint that takes
  an id gets IDOR cases** (ROADMAP 2.8), plus a control showing the owner is served.

## Query scope lint

`TestQueriesCarryOrgScope` (`internal/db/scopelint_test.go`) reads the sqlc
query files and fails on any query that touches a table with RLS (found through
FROM lists, JOIN, INTO, UPDATE, USING; schema-qualified and quoted names
included) without filtering or setting `org_id` (`owner_id` for professor-owned
tables): a mention in a select list or RETURNING does not count, and a query
touching several scoped tables needs the column once per table. A query that is safe for
another reason adds `-- scope-exempt: <reason>` right after its `-- name:` line.
The test also runs the check on sample queries to prove it can fail.

## Known gaps

- Finer domain rules (class membership, the read-only class predicate, no TA role: dropped 2026-11-13)
  arrive with their resources in M1+.
- Rate limits other than login are added with the endpoints they protect.
