# Kourassa — context prompt for a new session

You are continuing work on **Kourassa (كراسة)**, a project at `/Users/eps/projects/aissam/lms` (GitHub `jadliaissam/kourassa`, private). Read this whole prompt before you do anything. It covers what the product is, where every document lives, the owner's standing rules, the current state, and the lessons learned so far.

---

## 1. What we are building

Kourassa is a **multi-tenant academic workspace for university professors in Morocco**. The pilot has 5–8 professors across 2 institutions. The owner pays for it and is the only person on support.

- **Platform admin** (the owner): creates institutions (orgs), invites professors, sees the audit log and system health. The admin sees student data **only through audited, read-only impersonation**, which requires a reason and re-authentication and shows a banner.
- **Professor**: one global account that can belong to several orgs (an org switcher handles this). A professor owns courses, which can be used across orgs, and classes, each of which sits in one org.
- **Student**: one account per org. Students sign up from a class join link, code or QR. They use a phone UI with three tabs: Classes · Grades · Me. They only ever see their own data.
- **TA**: dropped from the plan (owner, 2026-11-13); `class_members.role` keeps only `student`.

**Pilot scope (M0–M3):**
- **M0, Foundation + admin console** (`pilot-v0.1`): auth, authorization, RLS tenancy, design system, i18n (French and Arabic with RTL), jobs and mailer, orgs, academic years and semesters, invites, impersonation, files, WebSocket hub, admin home.
- **M1, Classes + QR attendance** (`pilot-v0.2`, the day-one hook):
  - courses, classes, groups (cours/TD/TP), and the join flow with an approval queue
  - roster import (CSV/XLSX) and roster matching on the Apogee/CNE ID
  - attendance with a rotating HMAC QR (20 s step with 1 step of grace) or a typed 6-character code, and a projector view
  - a phone remote for the live roster
  - participation +/− marks, corrections and excused absences, advisory flags
  - the attendance grid, stats, exports and a printable sheet
  - absence justifications, archiving, student data rights, a feedback form and a landing page
- **M2, Courses + materials** (`pilot-v0.3`): a Markdown editor, sections and chapters, files, video embeds, and per-class release settings (hidden / visible now / opens on a date).
- **M3, Quizzes + gradebook** (`pilot-v1.0`):
  - question bank and quizzes with a snapshot taken per attempt
  - autosave over WebSocket and batched auto-submit
  - a /20 gradebook with weighted categories, a rattrapage column for every student, and publishing
  - no Apogee CSV export (removed from M3 by the owner, 2026-11-12; dropped from the plan 2026-11-13)
- **Post-pilot, M4–M13** (revised 2026-11-13: M6 TAs dropped, M7 without PWA and web push): labs, rubrics, notifications (bell + email), calendar, chat, AI (bring your own key), sharing, engagement, projects, PhD supervision. These are coarse plans; each one gets an `M<n>.md` before work starts.

**Priorities, used to break ties:**
1. Speed and a small footprint. Go and Postgres are the only infrastructure.
2. A snappy, modern UI.
3. WebSocket-first: server events patch the client cache, the UI is optimistic, and nothing polls.
4. When a feature conflicts with these, take the lean option and record the trade-off.

**Stack:**
- **Backend:** Go 1.27 with the stdlib `net/http` mux, pgx/v5, goose migrations (run at startup), sqlc (`internal/db/queries` → `internal/db/dbq`; CI fails on drift), argon2id, coder/websocket. There is one package per domain under `backend/internal/`.
- **Database:** PostgreSQL 17 handles everything: jobs use `FOR UPDATE SKIP LOCKED`, realtime uses LISTEN/NOTIFY, and a single sweeper goroutine runs timed work.
- **Frontend:** React 19 SPA with Vite, strict TypeScript, TanStack Router and Query, Tailwind v4, and a hand-built UI kit in `web/src/ui/`.
- **Deploy:** CapRover on one 2 GB VPS (`captain-3.duckdns.org`). The apps are `kourassa-api`, `kourassa-web` (nginx), `kourassa-db` and, for now, `kourassa-minio`.
  - Live URL: https://kourassa-web.captain-3.duckdns.org (there is no domain yet).
  - Images go to GHCR as `kourassa-{api,web}:<sha>`.

**Tenancy model:**
- Org-scoped data has `org_id`, composite FKs and **RLS**. Each transaction runs `SET LOCAL app.org_id / app.account_id / app.role`.
- Professor-owned data (courses and their content) uses **owner-based RLS** and has no `org_id`.
- Authorization goes through one choke point (`authz.Authorize` plus the route registry, where every route declares an access class), and there is an IDOR test for each endpoint.
- The audit log is append-only and its `meta` holds IDs and numbers only, never PII.

**Realtime:**
- Each client has one multiplexed socket at `GET /app/ws?v=1`, and the server decides the subscriptions.
- Stored events with a per-topic seq exist only for `user:{id}` and `class:{id}`. Their payloads hold IDs and kind only, and the client refetches over REST.
- `session:{id}` and `attempt:{id}` are ephemeral channels.
- WebSocket writes are allowed only on hot paths (check-in, quiz autosave).

---

## 2. Documentation map (read the relevant parts, not everything)

| File | What it is |
|---|---|
| `README.md` | Layout, `make` targets (`db-up`, `dev`, `lint test build`, `sqlc`, `stack-smoke`, `e2e-local`, `loadtest-checkin`) and how deploys work |
| `docs/plans/ROADMAP.md` | **Authoritative build plan.** §1 product, §2 architecture baseline (2.1 stack, 2.2 deploy, 2.3 tenancy, 2.4 identity, 2.5 realtime, 2.6 data model and formulas, 2.7 frontend conventions, 2.8 testing, **2.9 engineering rules**), §3 milestones, §4 task specs with Accept checks and "Deviations" lines, §4b post-pilot, §5 gate/credentials (G1–G11), §6 accepted risks and open items, §7 traceability (decision → round), §8 issues for the owner |
| `docs/plans/STATUS.md` | Tracker: one table row per task, plus the housekeeping and gate checkboxes. **At the start of a task, read STATUS and that task's ROADMAP section, not the whole roadmap.** |
| `docs/plans/PLAN.md` | Decision history. The top is "Final summary v0.6" (older drafts sit below it). The **Interaction Log** (Round 0 → Round 101+) records every owner instruction and decision. Conflict rule: the latest round wins. |
| `docs/plans/P0.md` | Superseded pointer to ROADMAP M0 |
| `docs/specs/*.md` | One spec per feature, giving the code paths, data, API, rules and tests: `auth`, `authz`, `db-tenancy`, `impersonation`, `orgs`, `academic-years`, `invites`, `professors`, `jobs`, `files`, `realtime`, `socket-client`, `web-app`, `design`, `i18n`, `app-header`, `admin-home`, `courses`, `classes`, `class-members` (groups, members, join flow, student details page), `roster` (import and matching), `profiles`, `attendance` (sessions → check-in → projector → live roster → corrections → history → stats/exports), `participation`, `feedback` |
| `docs/ops/rollback.md` | How to redeploy an earlier sha (migrations are expand/contract, so the old binary still works) |
| `docs/ops/email.md` | Mailer env (`MAILER=log\|smtp\|dir`) and setting up delivery |
| `docs/perf/checkin.md` (+ JSON) | M1-T15 load test: 300 check-ins in 20 s with no errors, p95 8–18 ms, ~100 MB RSS (run on a laptop; the run on the real server is still open) |
| `docs/releases/` | One note per tag: `pilot-v0.0`, `pilot-v0.2-rc1` |
| `backend/.env.example` | Every env variable. A test fails if one is missing. |
| `scripts/` | `smoke.sh`, `stack-smoke.sh`, `e2e-local.sh`, `loadtest/` |
| `.github/workflows/` | `ci.yml` (calls `backend.yml` / `web.yml` by changed paths, plus `ops`), with **`ci-ok` as the required check**. `deploy.yml` runs on a push to main with ci-ok green. `e2e.yml` runs after deploy and nightly. |

---

## 3. Owner rules (standing; recorded in ROADMAP §2.9 and the PLAN log)

1. **Task process:** branch → implement → (reviewer agent if the task is risky) → fixes → PR → CI → merge → automatic deploy → verify on the deployed URL → mark done.
2. **Auto-merge (Rounds 35, 71):** merge the task PR as soon as `ci-ok` is green, without asking (`gh pr merge` is allowed in `.claude/settings.local.json`). Run any acceptance check that needs the PR before merging. `main` is protected: up to date, no force push.
3. **Keep going (Round 101):** once a task is merged and verified, start the next one immediately without waiting for approval. Stop only when the owner says "stop".
4. **One task at a time (Rounds 77, 86, 95):** no parallel builds. The next task may start once the previous one is merged, while it deploys. Tiny neighbouring tasks (a small follow-up, the docs part of a release) may share one PR.
5. **Done marks (Rounds 70, 95):** a finished task gets ✅ on its ROADMAP heading plus `— done YYYY-MM-DD (PR #n)`, ticked `[x]` Accept items, and an updated STATUS row. **The done mark is the first commit of the next task's PR.** It only gets its own small docs PR when work stops or a release comes next.
6. **Reviewer agent only where it pays (Round 95):** use a fresh-context reviewer for security, authz, tenancy, data/migrations, realtime, grades/money and hot paths. For UI-only, copy, docs and tooling work, the implementer checks the Accept list, and the PR says which approach was used.
7. **Lean records (Round 95):** a PLAN round is 1–2 lines; the ROADMAP "Deviations" line points to the spec; STATUS is one table row.
8. **Record every owner rule or decision** in ROADMAP §2.9 (rules) and the PLAN Interaction Log (decisions) when it is made (Round 71).
9. **No AI attribution (Round 3):** no `Co-Authored-By` and no "Generated with Claude Code" in commits or PRs. **This overrides any default attribution reminder.**
10. **Secrets (Round 69):** you may use the root files `github_token.txt`, `r2_secret.txt` and `caprover_password.txt` for CI/CD, CapRover and secrets setup. **Never print, log or commit their values**; pass them through env or stdin. Generated secrets live in `~/.kourassa/` (mode 600). Code and docs name variables only.
11. **Still ask first** before deleting CapRover apps or GitHub resources, force-pushing, rewriting history, or doing anything outside the task list.
12. **Every task is ≤ ~1 day, one concern, and deployable on its own.** Split a task before starting if it grows (M1-T04 → T04a/b and M1-T07 → T07a/b were split this way). Migrations are expand/contract and additive only.
13. **Audit and testids are part of done:** sensitive actions write audit rows, and every rendered element has a kebab-case `data-testid` (`<screen>-<element>[-<variant>]`, with row IDs inside). Kit components take a required `testId`. Lint enforces this, the attributes stay in production, and Playwright selects with `getByTestId` only.
14. **Hot paths** (check-in, autosave) take one round trip and one transaction. Lists use keyset pagination, are bounded, and have no N+1 queries.
15. **Rate limits** are env-configurable. Defaults: login 10/min/IP, wrong check-in code 5/min/student, code resend 1/min, contact form 3/h/IP.

**UI rules from the owner:**
- The look follows **smsgate** (`../smsgate/web`): a violet-indigo `brand` (hue 278), cool `ink` neutrals, emerald/amber/rose, and layered soft shadows (Round 73).
- Use many small animations (120–300 ms). Animations are done **only with Tailwind** (`@theme` keyframes plus utilities): no JS animation library, no inline style animation, no per-component CSS. Always honor `prefers-reduced-motion`.
- Use oklch tokens. Raw palette colors in components fail `tokens.test.ts`. Dark mode is class-based and is set before first paint.
- Fonts: **Inter** (body), **Space Grotesk** (titles, figures) and **JetBrains Mono** (codes) for Latin, **Cairo** for Arabic (UX decision 2; supersedes Round 87's Poppins). Use logical CSS only (`ms-*`, `pe-*`, …); lint enforces it.
- Navigation after CRUD (Round 75): **after an edit, go to the item's detail page; after a create or delete, go to the list without filters.**
- Pages always use **the full width** beside the sidebar. In the header, the org switcher is at the start, opposite the language, theme and user controls (Round 81).
- Bundle budget: 350 KB gzip JS / 60 KB CSS for the app shell. Heavy features (QR, scanner, editor, charts) load as lazy chunks.
- Dates are shown in the **org time zone** (Africa/Casablanca). Go embeds `time/tzdata`.
- i18n: French is the source of truth (`fr.json`). `ar.json` has the same keys (a missing key is a compile error), and Arabic plural forms are tested. Emails go out in the recipient's language, falling back to French.

**Key product decisions to respect:**
- The QR deep link issues a 3-minute signed check-in ticket that is redeemed after login.
- Admin sessions last 12 h and need re-authentication before impersonating.
- There is no Apogee module code anywhere.
- Student signup starts only from a class code or link; there is no public list of institutions.
- The institutional email is used for matching only and is never a login.
- One read-only class predicate applies: `archived_at IS NOT NULL OR owner disabled`.
- A missing grade counts as 0 after the deadline.
- `deadline_at = min(start + limit, closes_at) + extension`.
- Class stats are hidden when fewer than 5 grades exist.

---

## 4. Current state (2026-11-01)

- **M0:** done except **T15** Google OIDC (blocked on G4 domain and G8 OAuth client), **T22** backups (deferred by the owner, needs G5), and **T24** release `pilot-v0.1`.
- **M1:** T01–T20 and T24 are done (the last one was **M1-T20**, PR #86, verified at `0c75534`). T04b is blocked (Google). Tag `pilot-v0.2-rc1` is set.
- **In progress:** **M1-T21 absence justifications** on branch `m1-t21-justifications`.
  - Commit `3c87a0d` adds migration `00029_absence_justifications.sql`, `internal/attendance/justifications.go`, the file purpose `justification`, and fr/ar emails.
  - Uncommitted changes sit in `justifications.go`, `queries/justifications.sql` and `dbq/justifications.sql.go` (probably review fixes).
  - Inspect `git diff` before continuing. The web side and the done marks may still be missing.
  - Remember that the M1-T20 done mark must ride in this PR.
- **Next:** M1-T22 archive and deactivation effects → T23 student data rights (attendance) → T25 landing page and contact form → T26 ★ release `pilot-v0.2`. Then M2.
- **Open gate items for the owner:**
  - H1: move and rotate the root credential files.
  - Replace the GHCR pull token with a `read:packages`-only token.
  - G4 domain, G5/G6 R2 (files are on CapRover MinIO in the meantime), G7 domain sender with SPF/DKIM/DMARC (production currently sends through the owner's Gmail SMTP), G8 Google OAuth, G11 uptime monitor.
- **Owner checks still open:** review of the Arabic copy, the load test on the real 2 GB server, and the lecture-hall login limit (a whole hall shares one IP against 10/min).

---

## 5. Lessons learned during implementation

**Process and tooling**
- **Local e2e:** use `make e2e-local [ARGS="tests/x.spec.ts"]`, which brings up an isolated DB, an API with `MAILER=dir` (file mail catcher) and the production web build on its own ports.
  - An older session's API may still hold :8080/:5173. Don't kill it; use other ports and a separate database, otherwise the other API's mailer steals the emails.
  - Running every spec at once hits the 10/min login limit, so run only the specs you need.
- Mail-catcher journeys (invite, reset, impersonation) are **skipped in production e2e**, where real SMTP is used.
- **Known flake:** `internal/realtime TestMembershipChangeWithoutTopicsResyncs` failed once on main CI (it read the resync close frame instead of the event). A rerun passed.
- **The deploy job sometimes times out on a slow web rollout.** Rerun it before you assume a failure (this happened on M1-T20).
- The post-deploy e2e catches real bugs. In M1-T18 it exposed a race in M1-T07b's preferences sync (an older save's response restored older values on a slow network), which was fixed in a hotfix PR (#84).
- The first SMTP deploy crash-looped because of a lone `SMTP_USERNAME` env. The old API kept serving, because the deploy waits for `/revision.txt`. SMTP settings are now validated only when `MAILER=smtp`.
- When you change CapRover env, read the full app definition, change only the keys you need, send it back, and check that the deploy token and the other vars are unchanged.
- `DB_MAX_CONNS` must be ≥ 7 (6 before M3-T09), because the sweeper locks use their own 3-connection pool and the quiz auto-submit has its own slot.
- Pre-existing racy tests surface on main CI. Fix them in a separate small PR (as was done for the sweeper test in PR #35).

**Security and correctness (recurring review findings; check these on every task)**
- **Open redirect:** `returnTo` must be validated everywhere it is read (TanStack Router merges `validateSearch` over the raw query).
- **Throttles under concurrency:** parallel wrong codes slipped past the check-in throttle. Count attempts atomically.
- **Unlimited password guessing** on "current password" fields: count them as failed re-authentication (the 5th failure ends the session).
- **CSV formula injection:** exported text must never start a formula (`= + - @`). This came from a student's name in M1-T19.
- **No free text or PII in audit `meta`:** the correction reason stays on the record (M1-T17).
- **Lock ordering:** emit realtime events **last** in the transaction and across topics **in sorted order** (`Emit` holds the `topic_seq` row lock until commit), and keep one lock order for verify/resend flows. A login deadlock was fixed in PR #47.
- **Races with status changes:** a session start re-reads the account status under a share lock, so a login racing a deactivation starts no session. Check-ins racing a close end up present or absent, never both or lost.
- **Socket robustness:** bursts must never close the socket. There is a per-connection pump with database catch-up, and a slow consumer gets close code 4000 (resync). The session is re-checked on every message and once a minute when idle (`auth.Peek`, which does not slide the expiry).
- **Timers in the UI:** use an absolute deadline, not `refetchInterval`. On the projector, every pushed check-in restarted the interval, so in a busy room the code stopped rotating.
- A roster shown from the cache had no channel. Make sure every cached view is attached to its live channel (M1-T14).
- Invite tokens travel in the URL **fragment** (`/invite#<token>`), never in a path or query string. Only hashes are stored.
- **Files:** bytes never pass through the API. A presigned PUT signs `content-length` and `content-type`, so the storage enforces the limits. Any new storage (R2) must pass `internal/files/store_test.go` before the switch, which is a hard gate. Downloads go through a 302 to a 5-minute presigned GET after an authorization check.
- Impersonation uses `READ ONLY` transactions as a database backstop and blocks writes over both REST and WS, including "reads that write".
- Inputs are trimmed and reject control and bidi-format characters. Text limits are documented in each spec.
- Time: Go 1.27's tzdata puts Casablanca on **permanent UTC+0 since 2026-09-20**, so no Ramadan shift is expected in 2027. Tests pin the 2026-03-22 shift. Browsers with old ICU data may still show +01; the server's times are the reference.

**Design and UX lessons**
- Give a "not found" page a real heading, avoid nested headings, and have screen readers read group kinds.
- Resize photos client-side to a 256 px WebP (JPEG fallback). A replaced photo must stop being readable.
- Long lists that are cut off must say so (for example, matches over 1000 rows, cut exports).

---

## 6. Persisted assistant memory (from `~/.claude-personal/projects/-Users-eps-projects-aissam-lms/memory/`)

- **mark-roadmap-progress:** after each finished task or step, mark ✅ in ROADMAP.md and STATUS.md right away.
- **kourassa-task-process:** owner rules (auto-merge on green, auto-deploy, no AI attribution, credential files usable but never printed, rules recorded in ROADMAP §2.9). It also mentions the "batches of 3 tasks" rule from Round 77, which **was later replaced** by one task at a time (Rounds 77, 86, 95; ROADMAP §2.9 rule 10 is current).
- **kourassa-progress:** infrastructure pointers and the local e2e gotchas. Its progress line is stale (it says M1-T09); see §4 above for the real state.

**How to start:** run `git status` and `git diff` on `m1-t21-justifications`, read `docs/plans/STATUS.md`, the M1-T21 section of ROADMAP.md and `docs/specs/attendance.md`, then finish M1-T21 by following the task process in §3.
