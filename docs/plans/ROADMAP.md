# Kourassa — Implementation Roadmap

> Status: DRAFT for owner review (written 2026-10-29 from PLAN.md v0.6, Interaction Log Rounds 0–65, P0.md, STATUS.md).
> Once approved, this file is the single source for build order and task specs. PLAN.md keeps the history and the reasons behind each decision. Section 7 links each decision to its round.
> Conventions: **(assumption)** = a point the plan leaves open, filled in here so the spec is complete. Every one of them is listed in section 8 for the owner to confirm. ★ = release task (git tag + note in `docs/releases/` + owner demo checklist).

---

## 1. Purpose and product in brief

**Kourassa (كراسة)** is a multi-tenant academic workspace for university professors in Morocco. A platform admin (the owner) creates institutions (orgs) and invites professors. Professors run their classes in one place: attendance by rotating QR code, course materials, quizzes and a /20 gradebook with rattrapage. Students join classes from their phones.

**Users**
| Role | Scope | Pilot |
|---|---|---|
| Platform admin | Global. Manages orgs, professors, invites, audit and system health. Sees student data only through audited, read-only impersonation. | yes (owner) |
| Professor | Global account, member of one or more orgs. Owns courses (across orgs) and classes (each in one org). | yes |
| Student | One account per org. Joins classes by link or code. Sees only their own data. | yes |
| TA | Per-class helper with toggleable powers. | dropped (owner, plan revision 2026-11-13, Round 106) |

**Pilot shape:** 5–8 professors across 2 institutions, free and paid for by the owner, with the owner alone on support. No success metrics and no end date have been set. Pilot-v1 = **M0 foundation + admin → M1 classes + QR attendance (the day-one hook) → M2 courses + materials → M3 quizzes + gradebook**. Real classes can start using attendance as soon as M1 ships.

**Guiding priorities (tie-breakers for every decision)**
1. **Speed and a small footprint.** Go and Postgres are the only infrastructure. Pages are light and the frontend bundle budget is strict.
2. **A snappy, modern UI** on phone and laptop: hand-built Tailwind v4 kit, dark mode, fr/ar with RTL.
3. **WebSocket-first.** Server events patch the client cache, the UI is optimistic and nothing polls.
4. When a feature competes with 1–3, take the lean option and record the trade-off.

Performance targets are goals that are reported each milestone. They are not CI gates, except the bundle budget. The goals are: API read p95 < 50 ms, WS event p95 < 100 ms, check-in confirmed < 300 ms end to end, and LCP < 1.5 s / INP < 100 ms on a mid-range phone over 4G.

---

## 2. Architecture baseline (current decisions only)

### 2.1 Stack and repository
- **Backend:** Go 1.27 (`go 1.27.0` in go.mod; local toolchain 1.27.3) with the stdlib `net/http` mux, pgx/v5, goose migrations (run at startup under an advisory lock), sqlc (`internal/db/queries` → `internal/db/dbq`), argon2id with bounded concurrency, coder/websocket. Entry point `cmd/kourassa`, one package per domain under `internal/<domain>`. Errors go through an `httpx.Handle` wrapper. REST/JSON under `/app/*` uses the cookie session, and `/public/*` holds unauthenticated endpoints.
- **Database:** PostgreSQL 17 is the only infrastructure. Jobs use `FOR UPDATE SKIP LOCKED`, realtime uses LISTEN/NOTIFY, and one sweeper goroutine handles timed work.
- **Frontend:** React 19 SPA, Vite, TypeScript strict, TanStack Router + Query, Tailwind v4, hand-built `web/src/ui/` kit, npm, Node 22.
- **Config:** env only. Every variable is listed in `backend/.env.example`, and a test fails if one is missing.
- **Layout:** `backend/` · `web/` (`web/eslint-rules/` for custom lint) · `scripts/` (`smoke.sh`, `restore-drill.sh`, `loadtest/`) · `docs/{plans,specs,releases}/` · `docker-compose.dev.yml` (Postgres 17 + MinIO as the local S3 stand-in) · `Makefile` · `.github/workflows/` · one `captain-definition` per service.

### 2.2 Deploy and operations
- **CapRover on one VPS** (2 GB, owner decision; Round 67; the API runs with `GOMEMLIMIT=400MiB`, Round 74) with apps `kourassa-api` (distroless image), `kourassa-web` (nginx: serves the SPA, proxies `/app` and the WS same-origin, strict CSP/HSTS, brotli, immutable hashed assets) and `kourassa-db` (Postgres 17 with a persistent volume). WebSocket support is on for api and web. Interim (owner decision, Round 77): `kourassa-minio` holds production files until R2 exists (G6).
- **CI/CD from day 1.** Every PR runs `backend.yml` (gofmt, vet, sqlc drift, `go test -race` against Postgres, env completeness, image build) and `web.yml` (ESLint `--max-warnings 0` including the testid rule, typecheck, Vitest, build, bundle budget). A merge to `main` pushes `ghcr.io/<owner>/kourassa-{api,web}:<sha>`, runs `caprover deploy --imageName`, polls `/revision.txt` until the new sha is live, then runs `scripts/smoke.sh`. On failure it stops and prints the previous sha. `e2e.yml` runs Playwright against the deployed URL after each deploy and nightly. Required status checks protect `main`.
- **Rollback:** redeploy the previous image sha. Because migrations are expand/contract, the old binary still works on the new schema.
- **Storage:** **Cloudflare R2 with two buckets.** `kourassa-files` holds app files under a scoped token, with CORS for PUT/GET from the app origin. The backup bucket has its own restricted token and a 30-day lifecycle. Code reaches files through a Go `Store` interface with one S3-compatible implementation. Uploads use presigned PUT with the signed `Content-Length`/`Content-Type`. Downloads use short-lived presigned GET issued after an authorization check. Allowed: documents, images and archives (env limits, overridable per org). No video upload; videos are embedded only.
- **Backups:** a cron container runs a nightly encrypted `pg_dump` to the R2 backup bucket and writes a status row (time, size) that the admin console shows. `restore-drill.sh` is run by hand monthly. App files in R2 are not copied anywhere else; this is accepted risk 8.
- **Monitoring:** an external uptime ping on `/healthz` alerts the owner. Errors are read from CapRover logs.
- **Email:** the owner's own SMTP server. `MAILER=smtp|log`, the mailer is pluggable, templates exist in fr and ar, and each email goes out in the recipient's UI language with French as the fallback.

### 2.3 Tenancy and authorization
- **Org-scoped data** (classes, members, groups, roster, attendance, marks, assessments, attempts, grades, org files, feedback) carries `org_id`, with composite FKs `(class_id, org_id)`. **RLS is on** for all of these tables. Each request transaction runs `SET LOCAL app.org_id` (from `sessions.active_org_id`) plus `app.account_id` and `app.role`.
- **Professor-owned data** (courses, sections, items, questions, professor files) has **no `org_id`**. It is owned by `owner_id` and protected by an owner-based RLS policy. A student reads course content only through a class they belong to, and the class's release rules are evaluated on the server.
- **One authorization choke point:** `authorize(actor, resource, action)`, plus an IDOR test per endpoint.
- **Platform admin:** trusted, and documented as such. Admin DB access covers only org, professor, invite, audit, usage and feedback tables, plus each org's configuration: academic years and semesters (M0-T11), which the admin manages in a scope set to the org named in the URL (never inherited from an impersonation). Academic data is reachable **only inside read-only impersonation** (reason required, banner, audit). A REST and WS write allow-list blocks every write, including "reads that write" such as lazily starting an attempt or marking something read.
- **Read-only class predicate** (one function, used by every student write path): `class.archived_at IS NOT NULL OR owner.status = 'disabled'`.
- Audit log: append-only, `meta` holds IDs and numbers only (no PII), never pruned by the sweeper.

### 2.4 Identity
- **Professors:** global accounts. They join an org by an invite (7 days, resendable; a resend revokes the old token) and then log in with a password or Google. A professor in two orgs gets an **org switcher**. The choice is stored in `sessions.active_org_id`, and switching also moves the WS subscriptions. A direct link into the other org switches automatically after an authorization check.
- **Students:** one account per org, unique on `(org_id, lower(email))` and `(org_id, google_sub)`. Google sign-in comes first, with email+password as the alternative. An email+password account must verify its email (6-digit code plus link, 30 min, throttled resend) before it can join a class. Joining by link or code fixes the org. Later logins resolve by identity, and a picker appears when the same identity exists in several orgs.
- **Institutional identity:** `student_profiles` holds an optional Apogee/CNE ID and an optional institutional email that the student can add later. The institutional email is verified by code and is never a login identifier. Both fields are used for roster matching, and a match is confirmed by the professor. Changing an ID after a match needs professor review.
- **Linking:** a login is never linked automatically to an unverified email. A Google account links to an existing account only on a verified email match.
- **Sessions:** server-side, hashed token in an httpOnly cookie, 7-day sliding TTL (`SESSION_TTL=168h`); platform admin 12 h (`ADMIN_SESSION_TTL=12h`) and re-authentication before starting an impersonation (Round 66); a devices list and "sign out other devices".
- Photo and phone are optional everywhere. The photo is resized on the client (256 px WebP) before upload.

### 2.5 Realtime
- **One multiplexed WebSocket per client:** `GET /app/ws?v=1`, authenticated by the session cookie, origin checked, with heartbeats. Envelope: `{v, type, topic, seq, id, ts, data}`. Client messages carry an `id` and are answered with `{type:"ack", id, ok, error?}`.
- **Server-driven subscriptions only.** Topics are recomputed on login, membership change and org switch, and clients cannot request topics.
- **Stored events with a per-topic seq exist only for `user:{id}` and `class:{id}`.** The event row is written in the same transaction as the change, with one coalesced `NOTIFY` per transaction carrying event ids. Payloads hold IDs and kind only, never grade values or personal text, and the client refetches over REST. On reconnect the client sends `{type:"resume", topics:{t:last_seq}}`, and the server answers `resync` when the gap is older than the 7-day replay window. The sweeper prunes events after 7 days.
- **Ephemeral channels** (never stored; state is refetched over REST on reconnect):
  - `session:{id}` (attendance): a **projector stream** to the owner's projector connection only (rotating token, count, names ticker) and a **staff stream** to professor connections (roster deltas, marks).
  - `attempt:{id}`: timer sync and autosave acks.
  - `assessment:{id}:staff`: the live quiz panel.
  - v1.1 adds `lab:{id}`.
- **WS writes are allowed only for the hot paths:** check-in and quiz autosave (later chat, typing and presence). They call the same service functions as REST and re-authorize on every message. Idempotency comes from natural keys (`attendance_records` PK; `attempt_answers` PK + `rev`) or `ws_dedupe(account_id, msg_id, result, created_at)` with a TTL. Rate limits apply per connection. Send queues are bounded, and a slow consumer is closed with a "resync required" close code.
- Frontend: a single socket client with reconnect (backoff + jitter) patches the TanStack Query cache and shows a thin "Offline — reconnecting…" banner.

### 2.6 Data model outline (latest decisions; columns abbreviated)
**Platform (M0)**
- `orgs(id, name, slug, timezone='Africa/Casablanca', locale_default, logo_file_id, upload_max_bytes NULL, upload_types NULL, grade_email_enabled=true, archived_at)`
- `academic_years(id, org_id, label, starts_on, ends_on)`, `semesters(id, org_id, year_id, label, starts_on, ends_on)`: admin CRUD; professors pick from them.
- `accounts(id, kind[platform_admin|professor|student], org_id NULL except students, email, email_verified_at, password_hash NULL, google_sub NULL, display_name, locale, theme, phone NULL, photo_file_id NULL, status[active|disabled|pending_deletion], deletion_requested_at, last_seen_at)`
- `org_memberships(org_id, professor_id, status)`, `invites(id, org_id, email, token_hash, expires_at, accepted_at, revoked_at, invited_by)`
- `sessions(id, account_id, token_hash, expires_at, active_org_id, impersonator_id NULL, impersonation_reason NULL, ip, user_agent, last_used_at)`
- `email_verifications`, `password_resets` (hashed codes/tokens, expiry, attempts)
- `audit_log(id, at, org_id NULL, actor_id, impersonator_id NULL, action, target_type, target_id, meta jsonb /* IDs and numbers only */)`
- `events(id, topic, seq, type, payload)`, `topic_seq(topic, last_seq)`, `ws_dedupe(...)`
- `jobs(id, kind, payload, run_at, attempts, state, locked_until)`
- `files(id, owner_kind[org|professor], org_id NULL, owner_id, purpose, object_key, name, mime, size, sha256, ref_count, created_at)`: usage is aggregated per org and per professor.
- `feedback(id, org_id, account_id, page, app_sha, body, file_id NULL, created_at, handled_at)`, `backup_status(at, size, ok)`

**Classes and attendance (M1)**
- `courses(id, owner_id, title, description, language, syllabus_md)` (professor-owned; syllabus filled in M2)
- `classes(id, org_id, course_id NOT NULL, semester_id, owner_id, title, join_code, join_enabled, join_auto_approve=false, projector_show_names=true, default_session_minutes=120, default_late_after_minutes=10 (assumption), qr_step_seconds=20, grade_release[manual|auto], grading_config jsonb{scale 20, pass_mark 10, rattrapage_rule[best_of_two|replace_exam|capped_at_pass], final_rounding}, archived_at, purge_at)`
- `class_groups(id, org_id, class_id, kind[cours|td|tp], name)`, `class_members(id, org_id, class_id, account_id, role[student] (a TA role was reserved; TAs dropped 2026-11-13), status[pending|active|removed], professor_note NULL, joined_at)`, `member_groups(member_id, group_id)`
- `student_profiles(account_id, org_id, institutional_id NULL, institutional_id_confirmed_at, institutional_email NULL, institutional_email_verified_at, filiere, level)`
- `roster_imports(id, org_id, class_id, file_id, mapping, state, summary)`, `roster_entries(id, org_id, class_id, institutional_id, name, email, groups, claimed_by NULL, state)`
- `attendance_sessions(id, org_id, class_id, group_id NULL, planned_for NULL, opened_at, ends_at, late_after_minutes, secret, status[planned|open|closed], closed_by)`
- `attendance_records(session_id, member_id, org_id, status[present|late|absent|excused], checked_in_at, source[qr|code|manual|auto_close], corrected_by, correction_reason)` PK `(session_id, member_id)`
- `absence_justifications(id, org_id, member_id, session_id, file_id, note, state[pending|approved|rejected], reviewed_by)`, `attendance_flags(id, org_id, session_id, kind, detail)` (advisory only)
- `participation_marks(id, org_id, class_id, session_id NULL, member_id, value smallint CHECK (value IN (-1,1)), tag[participation|behavior|activity|other], note ≤200, created_by, created_at)`

**Course content (M2)**
- `sections(id, course_id, parent_id NULL /* chapter = one nesting level */, title, position)`
- `items(id, section_id, kind[page|file|video|link], title, body_md, file_id, url, position)`
- `class_section_release(class_id, org_id, section_id, opens_at)`: no row means hidden. A chapter is visible only when its parent is too.
- `item_progress(org_id, member_id, item_id, done_at)`

**Assessments and grades (M3)**
- `questions(id, course_id, kind[single|multiple|true_false|numeric|short_text|word_bag], prompt_md, data jsonb, answer_key jsonb, default_points, tags text[], copied_from NULL)`: one bank per course.
- `grade_categories(id, org_id, class_id, name, weight, position)`
- `assessments(id, org_id, class_id, category_id, kind[quiz|manual], title, max_points, opens_at, closes_at, time_limit_s NULL, max_attempts, scoring_policy[best|last|average], navigation[free|sequential], shuffle_questions=true, shuffle_choices=true, is_rattrapage=false, replaces_assessment_id NULL, state[draft|scheduled|open|closed], published_at NULL)`
- `assessment_items(assessment_id, question_id, points, position)`, `assessment_extensions(assessment_id, member_id, extension_s)` (assumption, see issue 9)
- `attempts(id, org_id, assessment_id, member_id, attempt_no, started_at, deadline_at, extension_s, submitted_at, state[in_progress|submitted|scored], score, device_log jsonb)`
- `attempt_questions(attempt_id, position, question_id, snapshot jsonb /* prompt, choices in the shuffled order, key */)`, `attempt_answers(attempt_id, question_id, rev, answer, score)` PK `(attempt_id, question_id)`
- `grades(id, org_id, assessment_id, member_id, value numeric(7,3))` for manual columns; quiz cells are derived from attempts.
- `grade_overrides(class_id, member_id, assessment_id, org_id, value, reason, by, at)`, `grade_publications(id, org_id, class_id, assessment_ids, by, at)`
- Final grade: computed on read, stored exact, displayed with 2 decimals, rounded by the class rule.

**Formulas and rules to implement exactly**
- Attempt deadline: `deadline_at = min(started_at + time_limit, closes_at) + extension`. The extension can go past the window close (Round 58).
- Missing grade: excluded until the deadline, then counts as 0. Excused cells are excluded. The professor can override.
- Rattrapage: an extra column for **every** student, linked to the exam column it replaces and combined by the class rule (default best-of-two).
- Class stats (average, median, distribution) are hidden when fewer than 5 grades exist.

### 2.7 Frontend conventions
- **Look and feel (UX decision 4, 2026-11-20; supersedes the smsgate look and palette of Round 73):** the mockups of `docs/ui-redesign/` (`design-spec.md`): warm neutrals (canvas `#F6F6F3`, white surfaces, `#E7E6E1` borders), ink text `#15151A`/`#5F5E66`, the indigo accent `#4F46E5`, the green/amber/orange/red status families, the avatar and category palettes, and **flat surfaces with borders instead of layered shadows** (shadows only for popovers, dialogs and sheets, the floating action and the focus halo). The dark theme is derived from the same aliases and its text pairs are checked at WCAG AA by `contrast.test.ts`. **Many small animations** (Round 73, kept) make the UI feel snappy and responsive: press feedback on buttons, hover and focus transitions, pop-in for dialogs and menus, slide-in drawers, toast enter/exit, skeleton shimmer, content that steps in on navigation, success pops and value flashes after a save. Durations stay short (120–300 ms, `--ease-snappy`).
- **Animations are handled entirely by Tailwind (owner rule, Round 73):** keyframes and `--animate-*` tokens live in `@theme` in `index.css`; components use only Tailwind utilities (`animate-*`, `transition-*`, `duration-*`, `ease-*`, `hover:`/`active:`/`focus-visible:`/`open:`/`starting:`/`group-*` variants). No JS animation library, no inline `style` animation, no per-component CSS. Every animation honors `prefers-reduced-motion` (`motion-safe:` / `motion-reduce:`).
- **Tokens:** oklch scales under `@theme` with `--color-*: initial`, the design-spec semantic aliases (canvas/surface/surface-muted/surface-subtle/border/divider/fg/fg-secondary/fg-muted/accent…, UX0-T01) with a `.dark` override for each, flat elevation tokens, the design-spec radii and type scale (`text-title-1` …). `tokens.test.ts` fails the build on raw palette colors. Dark mode is class-based and set before first paint.
- **i18n:** a small in-house runtime with one dictionary file per language (fr, ar). French is drafted first and the Arabic draft is reviewed by the owner. `dir` switches to RTL. **Logical CSS only** (`ms-*`, `me-*`, `ps-*`…), enforced by lint. Arabic font: a self-hosted woff2 subset (~30–60 KB) loaded only in Arabic (default IBM Plex Sans Arabic; final pick at M0-T07). Latin (UX decision 2, 2026-11-20; supersedes Round 87's Poppins): self-hosted woff2 Latin subsets of **Inter** (body, 400–700), **Space Grotesk** (titles and figures, 500–700) and **JetBrains Mono** (codes, 500 and 700), each with a metric-matched fallback; Arabic keeps Cairo. Dates and times are formatted in the **org time zone**, not the browser's, and `time/tzdata` is embedded in the Go binary.
- **`data-testid` on every rendered element** (Round 45):
  - Naming is kebab-case `<screen>-<element>[-<variant>]`, and row IDs go inside the testid (for example `roster-row-<memberId>`).
  - Every `ui/` kit component has a required `testId` prop and derives its parts from it.
  - The custom ESLint rule in `web/eslint-rules/` flags missing and duplicate literal IDs, and a Vitest helper asserts no duplicates in a rendered screen.
  - The attributes stay in production builds.
  - Playwright selects only with `getByTestId`.
- **Bundle budget:** 406 KB gzip JS / 60 KB CSS for the app shell, enforced in CI (raised from 200/40 by the owner, Round 74; JS to 360 KB by the owner 2026-12-03 for UX6-T05, to 400 KB by the owner 2026-12-04, to 404 KB on 2026-12-14 when main was already 0.1 KB over, to 406 KB on 2026-12-16 when main sat at 404.0 KB); the Latin web fonts within 128 KB together and 56 KB per file (UX0-T01). Heavy features are separate lazy chunks with their own reported sizes: Markdown editor, QR renderer, QR scanner, charts (hand-rolled SVG preferred). Routes are code-split and prefetched on intent.
- **Layouts:** `AuthLayout`, `AppShell` (sidebar on laptop; for students a **bottom tab bar Classes · Grades · Me**, mirrored in RTL), `PageHeader`. Skeletons match the final layout. Long lists are virtualized.
- The UI is optimistic and reconciled by the server ack or event, with no polling.
- **Navigation after management actions (owner rule, Round 75; applies to every management CRUD screen unless a task says otherwise):** after **editing** an item, show that item's detail page; after **creating** an item, go to its list **without filters**; after **deleting** an item, go to its list **without filters**. A child item listed on its parent's page (semesters on their year's page) treats that page as its list.
- **Page layout (UX decision 5, 2026-11-20; supersedes Round 81's full-width rule for professor pages):** below 768 px the phone patterns (bottom nav, app header with back, bottom sheets, sticky action bars, scrolling chip rows); from 768 px up the desktop patterns (rail, panels), fluid as the `expand: fill` artboards, with content in a `max-width: 1400px` column. Until UX1+ restyles a screen it keeps Round 81's full width. In the app header the org switcher sits at the start, opposite the language, theme and user controls at the end.

### 2.8 Testing strategy
| Layer | Tool | Must cover |
|---|---|---|
| Backend unit + integration | `go test -race` against a real Postgres (`internal/testdb`) | business rules, formulas (deadline, gradebook, rattrapage, normalization), RLS on/off parity, cross-tenant suite, IDOR per endpoint, read-only-admin suite (403 on every mutating academic route and 403/404 on academic reads outside impersonation), impersonation write block (REST + WS), "every tenant query carries org scope" lint test |
| WS protocol | Go tests | resume, resync, idempotent acks, topic authorization, slow consumer, impersonation write block |
| Frontend | Vitest + Testing Library | components, i18n keys present in fr and ar, no duplicate testids, RTL rendering |
| End to end | Playwright against the deployed URL (`getByTestId` only) | one journey per release: admin creates org → invite → professor accepts; student joins → check-in; release material → student reads; take quiz → publish grade |
| Load | Go or k6 script in `scripts/loadtest/` | 300 simultaneous check-ins (gate for the first real class), 300 quiz autosaves + auto-submit at one deadline (before the first real quiz); results recorded, not CI-blocking |
| Time | Go tests | org time zone, Morocco's Ramadan shift to UTC+0 (around Feb 2027), session close and quiz deadlines across the change |

### 2.9 Engineering rules
1. **Task process:** branch → implementer → reviewer when the task needs one (below) → fixes → PR → CI green → merge to `main` → automatic deploy → verify on the deployed URL → mark the task done in this roadmap and `STATUS.md` with the date and PR (owner rule, Round 70).
   - **Done mark rides on the next PR (owner rule, Round 95):** once task N is verified on the deployed URL, its done mark (roadmap, STATUS, the PLAN round) is the first commit of task N+1's PR, not a PR of its own. Only when work stops after N (or N is the last task before a release) does it go in a small docs PR.
   - **Reviewer agent only where it pays (Round 95):** a separate fresh-context reviewer runs for tasks that touch security, authz, tenancy, data or migrations, realtime, money/grades, or hot paths. UI-only, copy, docs and tooling tasks get the implementer's own check of the acceptance list instead; the PR says which.
   - **Lean records (Round 95):** the PLAN round is one or two lines (what the owner said, what was decided); the roadmap's "Deviations" line points to the spec rather than repeating it; STATUS is the table row. At the start of a task, read STATUS and that task's section, not the whole roadmap.
   - **Keep going (owner, Round 101):** once a task is merged and verified on the deployed URL, the next task starts at once, without waiting for approval (until the owner says stop).
   - **Local e2e in one command (Round 95):** `make e2e-local` runs the whole Playwright suite (including the mail-catcher journeys) against an isolated database, API and production web build; see `scripts/e2e-local.sh`.
2. **Every task is ≤ ~1 day, one concern and independently deployable.** `main` stays green and deployable. Inert endpoints or features behind a flag are fine; broken screens are not. Split a task before starting it if it grows.
3. **Migrations follow expand/contract** and are additive. Nothing needs downtime coordination, and rollback is redeploying the previous sha.
4. **Auto-merge and auto-deploy (owner rules, Rounds 35 and 71):** once a task's PR is created and CI (`ci-ok`) is green, the assistant merges it without asking, and the merge to `main` runs the deployment automatically; the assistant then verifies the deployed URL and marks the task done. Every acceptance check that needs the PR (e.g. a deliberately failing test turning it red) is run before merging. `main` is protected: `ci-ok` required, branch up to date, no force pushes or deletions. Still ask the owner before deleting CapRover apps or GitHub resources, force-pushing, rewriting history, or doing anything outside the task list.
5. **No AI attribution** (no `Co-Authored-By` or similar lines) in commits or PRs. This is the owner's rule from Round 3.
6. **Secrets (owner exception, Round 69):** the owner authorized the assistant to use the credential files at the repo root (`github_token.txt`, `r2_secret.txt`, `caprover_password.txt`) to set up and operate CI/CD, CapRover apps and GitHub/CapRover secrets. Values are passed to APIs without ever being printed, logged or committed; the files are git-ignored by name; generated secrets live in `~/.kourassa/` (mode 600) and in CapRover env. Code and docs reference variable names only.
7. **Each task adds audit entries** for its sensitive actions (invites, role and membership changes, grade overrides, publishes, exports, impersonation, deletions, attendance corrections) and testids for its UI. Audit is part of the definition of done, not a late task.
8. Hot paths (check-in, autosave) are one round trip and one transaction. Lists use keyset pagination, there is no N+1, and every list is bounded (a review checklist item).
9. Default rate limits, all env-configurable: login 10/min/IP, wrong check-in code 5/min/student, verification-code resend 1/min, contact form 3/h/IP.
10. **One task at a time (owner rule, Round 77; refined in Rounds 86 and 95):** a task is merged, deployed and verified on the deployed URL before the next task is merged (its done mark then rides on the next PR, rule 1). The next task may start once the previous one is merged, while it deploys. No parallel builds. **Grouping (Round 95):** tiny neighbouring tasks that touch different code (a small follow-up, the docs part of a release) may share one PR as one task, with each task's acceptance checked and marked. Rule 14's parallel work was tried on 2026-11-20 and withdrawn the same day; one task at a time applies again (rule 14).
11. **Local-first (owner rule, Round 102; supersedes rule 4's auto-push for now):** work happens on the local stack (`make db-up`, `make seed`, `make dev`: API :8080, web :5173, seeded data, logins printed by the seed). Tasks are committed locally, one branch per task merged into the local `main`. Nothing is pushed, no PR is opened and nothing deploys until the owner says "deploy"; then the local commits go up together, CI runs and the deploy is verified as before. Local verification replaces the deployed-URL check: unit tests, `make e2e-local` for the touched journeys, and the running local app.
12. **Notification emails are opt-in on both sides (owner, 2026-11-15):** every notification email has a switch and is off by default. A student turns each category on in "Me"; a professor turns each class-event email on per class in the class settings (M7-T01d4); a student is emailed about a class event only when both are on. The account emails (invite, reset, verification codes, the deletion confirmation) and the warning before an archived class is purged are not notifications and always send.
13. **Dates always in the org's time zone (owner, 2026-11-15):** every date shown and every wall-clock field in the web uses the org's zone (the active org for a professor, the class's org for a student, the org for the admin), as the server does; never the browser's zone or a hard-coded default for a signed-in user's data (M7-T09).
14. **Parallel work withdrawn (owner, 2026-11-20):** parallel tasks in separate worktrees were tried for M10-T01c, T02b and T03a; once those ended the owner returned to one task at a time (rule 10, with rule 11 for local work): one task in flight, Implementer and context-fresh Reviewer, fixes, local merge, dev server restarted after each merge to `main`. The controller alone edits `STATUS.md` and plan records and reserves migration numbers. Model routing is unchanged (Sonnet routine, Opus for decisions and reviews).
15. **Every AI key screen has a test button (owner, 2026-12-03):** wherever a screen manages an AI key, in the admin space and in the professor space (the professor's keys on `/account`, the admin's org keys, any future place), each saved key has a "Tester la clé" button that runs the key test (`docs/specs/ai.md` "Key test screen") and shows the result under the row. This replaces the v1.6 exclusion of the admin's org keys (AI-T01, below).

---

## 3. Milestones overview

| # | Milestone | Release tag | Tasks | Value delivered |
|---|---|---|---|---|
| M0 | Foundation + admin | `pilot-v0.1` | 24 | Admin onboards orgs and professors; platform is secure, bilingual, deployed, backed up |
| M1 | Classes + QR attendance | `pilot-v0.2` (checkpoint `pilot-v0.2-rc1`) | 26 | **Day-one hook:** professors take attendance by QR in real classes |
| M2 | Courses + materials | `pilot-v0.3` | 10 | Course materials released per class; students read on phone |
| M3 | Quizzes + gradebook | `pilot-v1.0` | 20 | Auto-graded quizzes, /20 gradebook with rattrapage → **pilot-v1 complete** (the Apogee export is out of M3: owner, 2026-11-12) |
| M4 | Labs (live + normal) | `v1.1` | ~9 | Live labs tied to sessions, normal labs, lab grades |
| M5 | Open answers + rubrics | `v1.2` | ~7 | Essay/code questions, file submissions, rubrics, speed grading |
| M6 | ~~Teaching assistants~~ **dropped** (owner, 2026-11-13) | — | 0 | Not built; the number is kept so later milestones keep their names |
| M7 | Notifications, calendar, alerts | `v1.4` | 6 | Bell (in-app + email), announcements, calendar/iCal, timetable, absence alerts (no PWA, no web push: owner, 2026-11-13) |
| M8 | Class chat | `v1.5` | ~6 | Group chat + professor↔student DMs with moderation |
| M9 | AI assist (BYOK) | `v1.6` | ~8 | Question generation and grading suggestions with safety controls |
| M10 | Assessment depth + sharing | `v1.7` | ~6 | Pools, more question types, sharing between professors |
| M11 | Engagement + early warning | `v1.8` | ~4 | Points/badges/leaderboard, transparent at-risk flags |
| M12 | Projects / internships | `v2.0` | ~7 | Supervision of PFE/internships |
| M13 | PhD supervision | `v2.1` | ~6 | Thesis stages, yearly reports, publications |

The owner's "v1.1 (parked)" bucket is delivered across releases v1.1–v1.8. The order of M4–M13 is a recommendation; reorder it after pilot feedback.

**Plan revision 2026-11-13 (owner, Round 106):** every post-pilot milestone was reviewed task by task. Kept: M4 (T05–T09), M5, M8, M9, M10, M11, M12, M13 as listed. Dropped: all of M6 (teaching assistants, and the TA role anywhere in the plan), M7-T03 (PWA install) and M7-T04 (web push), M3-T18 (Apogee CSV export). Milestone numbers and release versions are kept (M6 stays marked dropped). Google sign-in (M0-T15, M1-T04b) stays, blocked on G4 and G8; backups (M0-T22) stay deferred until G5. Defaults recorded for later detail: file-submission assignments (M5-T02) stay separate from labs; whether rubrics also grade labs is settled in `M5.md`; M7 notifications go through the in-app bell and email only; M8 chat notifies the same way.

**General entry rule for every milestone:** the previous milestone is tagged, `STATUS.md` is updated, and the owner has accepted the demo. From M4 on, a detailed `M<n>.md` (task specs like the ones below) is written and approved before the first task starts.

---

## 4. Pilot milestones and tasks (full detail)

Task format: **ID Title** · Depends · Scope · Accept (testable) · Needs (gate items, section 5).

**Progress markers (Round 70):** a finished task's heading starts with ✅ and ends with `— done YYYY-MM-DD (PR #n)`; a task in progress starts with 🔄; finished acceptance checks and demo-checklist items are ticked `[x]`. Gate and housekeeping rows get a Status column value.

### M0 — Foundation + platform-admin console (`pilot-v0.1`)

**Goal:** a secure, deployed, bilingual platform where the owner creates orgs and onboards professors, with CI/CD, RLS, WS, R2 and backups in place.
**Entry:** gate items 1, 2, 3, 10 and housekeeping H1 done.
**Exit / demo checklist:**
- [ ] Admin logs in, creates an org (time zone, language, upload limits, logo), adds a year and semesters.
- [ ] Admin invites a professor. The professor accepts by password **and** by Google (two test accounts) and sees an empty workspace in fr/ar, light/dark, phone and laptop. A professor in two orgs sees the switcher.
- [ ] Forgot-password works by email. Admin deactivates and reactivates a professor, and the sessions are revoked.
- [ ] Impersonation shows the banner, and every REST/WS write is rejected. Audit entries are visible.
- [ ] Admin home shows backup freshness, R2 usage, DB size, sha, WS connections and pending onboarding, and updates live.
- [ ] Cross-tenant, RLS parity, IDOR and read-only-admin suites are green. WS reconnect and resume work.
- [ ] A nightly backup is in R2 and a restore to a scratch DB is recorded in `docs/`.
- [ ] `go test -race`, Vitest, WS protocol tests and the Playwright smoke pass. Bundle is within 400 KB JS / 60 KB CSS.

✅ **M0-T01 Repo scaffold + PR checks** · Depends: — · Needs: G1, G10, H1 — done 2026-10-29 (PR #1)
- Scope:
  - `git init`, monorepo layout (2.1), Go `/healthz` + `/revision.txt` (sha from the `REVISION` build arg), React shell page showing the sha.
  - Makefile, `docker-compose.dev.yml` (Postgres + MinIO), `.env.example` + config loader + completeness test.
  - ESLint with the custom `data-testid` rule (shell page compliant from the first commit), bundle-budget script.
  - `backend.yml` and `web.yml` PR jobs, `.gitignore` (includes `*.txt` secrets patterns and `.env`).
- Accept:
  - [x] CI runs on a PR and is a required check on `main` (`ci-ok`, strict).
  - [x] A deliberately failing test turns the PR red (tried once, reverted).
  - [x] A JSX element without `data-testid` fails lint.
  - [x] `make dev` runs both apps locally.

✅ **M0-T02 ★ Deploy pipeline (hello world live)** · Depends: T01 · Needs: G2, G3 (G4 optional; a CapRover subdomain works) — done 2026-10-29 (PRs #2, #3; tag `pilot-v0.0`)
- Scope:
  - Dockerfiles (distroless api; nginx web with API/WS proxy, CSP/HSTS, brotli), `captain-definition` per app.
  - Deploy job: GHCR push, `caprover deploy`, `/revision.txt` polling, `scripts/smoke.sh`, failure prints the previous sha.
  - `e2e.yml` skeleton (Playwright opens the shell page by testid).
  - `docs/ops/rollback.md`.
  - Tag `pilot-v0.0`.
  - Deviation (M0-T02 review): **gzip only, no brotli**; the official nginx image has no brotli module and Alpine's module conflicts with it. Revisit only if transfer sizes matter.
  - From the M0-T01 review: bake the web build's own sha (`VITE_REVISION`) and show both the web and API shas on the shell page, so a failed web deploy is visible; the deploy job builds and deploys both images on every merge to `main`, independent of `ci.yml` path filters.
- Accept:
  - [x] A merge to `main` deploys both images and the deployed page shows the new sha (11d4137, then 435e99d from a docs-only merge).
  - [x] A red CI blocks the deploy (deploy runs only when `ci-ok` succeeded; proven red on PR #1).
  - [x] Rollback to the previous sha is performed once and documented (2026-10-29: 435e99d → 11d4137 in 50 s, then forward again; `docs/ops/rollback.md`).

✅ **M0-T03 DB foundation + RLS pattern** · Depends: T02 — done 2026-10-29 (PR #5)
- Carried from the M0-T02 review: (1) goose at startup must not fail when the DB has migrations newer than the binary (rollback redeploys an older sha); (2) add a `kourassa -healthcheck` mode for a Docker HEALTHCHECK on the distroless image; (3) WS handlers must clear the `http.Server` 30 s read/write deadlines, and the WS heartbeat stays under 60 s (CapRover front nginx timeout); (4) CI does not lint workflows/scripts or smoke-test the images on PRs yet — add an `ops` job (actionlint, shellcheck, compose both images + `scripts/smoke.sh`) in M0-T03 or the next task touching CI.
- Scope:
  - goose runner under an advisory lock at startup, sqlc config + drift check, `internal/testdb`.
  - Tables `orgs`, `accounts`, `org_memberships`, `sessions`, `audit_log`.
  - Transaction helper that sets `app.org_id/app.account_id/app.role` with `SET LOCAL`, RLS enabled on org tables, owner-RLS helper ready for professor-owned tables.
  - `/healthz` DB check.
- Accept:
  - [x] Migrations run on deploy (production log 2026-10-29: `database migrated`, applied 2, versions 1–2; `/healthz` → db up).
  - [x] RLS on/off parity test and cross-tenant skeleton are green.
  - [x] A query run without `app.org_id` returns no tenant rows.

✅ **M0-T04 Auth core (password + sessions)** · Depends: T03 · Needs: G9 — done 2026-10-29 (PR #7)
- Carried from the M0-T03 review (decide/do before request-path queries): (1) the request pool must connect as a non-superuser LOGIN role (`kourassa_api`: NOSUPERUSER, NOBYPASSRLS, member of `kourassa_app`) with its own `DATABASE_URL`; the superuser URL is used only for migrations (needs one new CapRover env var, set by the assistant). Until then no string-built SQL and no parameterless `Exec`/`Query` in request code. (2) `accounts` holds org-scoped student PII: enable RLS (`org_id IS NULL OR org_id = app_org_id() OR id = app_account_id()`) with pre-scope login lookups through a narrow `SECURITY DEFINER` function, or extend the org-scope lint to `accounts` (see `docs/specs/db-tenancy.md`, known gaps).
- Scope:
  - argon2id with a bounded worker pool, hashed session tokens in an httpOnly Secure SameSite=Lax cookie, 7-day sliding TTL (`SESSION_TTL`); platform-admin sessions `ADMIN_SESSION_TTL=12h`.
  - `POST /app/auth/login|logout`, `GET /app/me`, `RequireSession`, in-process rate limiter.
  - `kourassa seed-admin` command reading `SEED_ADMIN_EMAIL/PASSWORD`.
  - Audit on login failures (IDs only).
- Deviations (M0-T04 review): the platform-admin session does **not** slide (a fixed 12 h from login); the `accounts` pre-scope lookups use RLS with `org_id IS NULL` visible to every scope instead of a `SECURITY DEFINER` function; `API_DATABASE_URL` is optional (dev falls back to `DATABASE_URL` with a warning).
- Accept:
  - [x] The seeded admin logs in through the deployed API (2026-10-29, `scripts/smoke.sh` with the seeded admin against 9a8f739: login, cookie flags incl. Secure, `/app/me`, logout, dead session). Production runs with `API_DATABASE_URL` (restricted `kourassa_api` role, password in `~/.kourassa/api_db_password`) and `TRUST_PROXY_HEADERS=true`.
  - [x] Tests are green for the login rate limit, cookie flags, sliding expiry and logout invalidation.

✅ **M0-T05 Authorization layer + isolation harness** · Depends: T04 — done 2026-10-29 (PR #10)
- Scope:
  - Roles, `authorize(actor, resource, action)` choke point, platform-admin read-only guard (REST middleware + a reusable guard for WS writes).
  - Route registry that lists mutating routes.
  - IDOR/403 test harness.
  - "Every tenant query has org scope" lint test over the sqlc queries.
- Carried from the M0-T04 review: (1) the `accounts` RLS policy lets any scope read, insert and update `org_id IS NULL` rows (forging an admin, or changing `kind`/`password_hash` of one's own row): tighten the write side or guard it in `authorize()`; (2) `auth.Resolve` trusts `sessions.active_org_id` without re-checking the professor's active membership, so a removed professor keeps org scope until the session ends; (3) add an Origin check to any future non-JSON mutating endpoint (uploads), since JSON-only content type is the only CSRF defense besides `SameSite=Lax`.
- Deviations (M0-T05 review): the carried `accounts` item was closed with per-command policies and column grants (migration 00004) instead of only `authorize()`; impersonating actors get `READ ONLY` transactions as a database backstop, and impersonation sessions never slide; the Origin check applies to every mutating route (host comparison).
- Accept:
  - [x] A test enumerates mutating routes and proves the admin is denied on academic ones (`TestMutatingRoutesAdminDeniedOnAcademic`, `CheckRegistry`; production run 2026-10-29: login still works after migration 00004).
  - [x] The lint test fails on a sample query without org scope (`TestScopeLintCatchesUnscopedQuery`).

✅ **M0-T06 Design tokens + UI kit base + layouts** · Depends: T01 · *(moved before any screen; see section 8, issue 2)* — done 2026-10-29 (PR #9)
- Scope:
  - oklch tokens, semantic aliases, shadows, dark mode before first paint, `tokens.test.ts`.
  - Kit: Button, Input, Select, Checkbox, Modal (native `<dialog>`), Drawer, Toast, Badge, Skeleton, Table, Tabs, EmptyState, each with a required `testId` and derived part IDs.
  - `AuthLayout`, `AppShell` (sidebar + bottom-bar variant), `PageHeader`.
  - Kit gallery route available in dev only.
- Deviations (M0-T06 review): the shell's theme labels are French placeholders until M0-T07; Inter Variable and the Arabic font are not bundled yet (system font fallback); `tailwind-merge` joined the bundle (shell JS 110 KB gzip, CSS 6 KB); dark mode is set by the same-origin `public/theme-init.js` (CSP unchanged); dev-only gallery pages are guarded out of the production bundle by `check-bundle.mjs`.
- Accept:
  - [x] Vitest per component, including no duplicate testids (149 tests).
  - [x] The theme toggle works on the deployed shell (2026-10-29, `ec96af6`: `shell-theme` toggle and `/theme-init.js` served, gallery code absent; 2026-10-30: owner confirmed dark mode in a browser on CapRover).
  - [x] The tokens test fails on a raw color.

✅ **M0-T07 i18n + RTL + Arabic font + time formatting** · Depends: T06 — done 2026-10-30 (PR #12)
- Scope:
  - Small i18n runtime, `fr.json`/`ar.json` (French copy, first Arabic draft), `dir` switching, logical-CSS lint rule.
  - Arabic font chosen by a visual comparison of IBM Plex Sans Arabic, Noto Sans Arabic and Cairo, subset and lazy-loaded.
  - Formatting helpers in the org time zone.
  - Locale preference saved for the anonymous visitor (cookie).
- Deviations (M0-T07 review): Latin digits and the Gregorian calendar in both languages (`fr`, `ar-MA` for Moroccan month names); the logical-CSS check is `web/scripts/logical-css.mjs`, run by `npm run lint` and by Vitest, because it also scans `.css`; the default Arabic font is IBM Plex Sans Arabic and swapping it means copying a subset into `web/src/fonts/` and editing two imports and `ARABIC_FACES` (steps in `docs/specs/i18n.md`); Casablanca offsets depend on the engine's tzdata (the Go binary embeds its own), so tests pin only Ramadan 2026; the `theme.system` label reads "تلقائي".
- Accept:
  - [x] Language toggle on the deployed shell (2026-10-30, `6180ea9`: `shell-language` ids and the Inter font served; Arabic font fetched only in Arabic in headless Chromium; the Playwright test `e2e/tests/shell.spec.ts` covers `lang`/`dir`).
  - [ ] fr/ar × light/dark × phone/laptop screenshots reviewed by the owner. Open (to be redone after M0-T08a's visual refresh).
  - [x] Arabic font picked by the owner: **Cairo** (2026-10-30, PR #17; variable 400–700, one 19 KB subset).
  - [x] The lint fails on `ml-*` (297 tests; shell JS 112 KB gzip, CSS 6.2 KB).
  - [x] A Vitest check fails on a missing `ar` key.

✅ **M0-T08 Frontend app wiring + login screen** · Depends: T04, T07 — done 2026-10-30 (PR #16)
- Scope:
  - TanStack Router/Query, typed API client with error mapping, `/me` bootstrap, guarded routes per role.
  - Login screen (email+password; Google button inert until T15) with the language/theme switch.
  - Session-expiry redirect that keeps a `returnTo`.
  - Admin landing placeholder.
- Deviations (M0-T08 review): the shell page is gone; the web/API revisions and the switches moved to the login page (e2e ids `login-revision-*`, `login-prefs-*`); professors and students land on a `/home` placeholder; a wrong role is redirected to its own home instead of a 403 page; `accounts.locale`/`theme` are not applied or saved yet (cookie and localStorage stay the source until account settings exist); `returnTo` is checked in three places because TanStack Router merges `validateSearch` over the raw query (an open-redirect bug found and fixed before merge). Spec: `docs/specs/web-app.md`. The separate reviewer-agent step was skipped for this task.
- Accept:
  - [x] The admin logs in and out on the deployed site (2026-10-30, `345984a`: e2e run after deploy, 4/4 passed).
  - [x] Playwright login journey (`e2e/tests/login.spec.ts`; secrets `E2E_ADMIN_EMAIL`/`E2E_ADMIN_PASSWORD`).
  - [x] `returnTo` is honored after login (Vitest + Playwright: `/admin?from=e2e` → login → back).

✅ **M0-T08a Visual refresh: smsgate look, palette and motion** · Depends: T06, T08 · *(owner requirement, Round 73)* — done 2026-10-30 (PR #19)
- Scope:
  - Palette and shadows from smsgate (`../smsgate/web/src/index.css`) behind the existing semantic aliases, light and dark; contrast tests still pass.
  - Motion tokens and keyframes in `@theme` (fade, pop, slide, toast, shimmer, step-in, success-pop, flash); kit components get press, hover, focus and enter/exit animations through Tailwind utilities only, with reduced-motion resets.
  - Login and admin screens polished to the new look; the login subtitle is removed (owner request).
  - A Vitest guard: no JS animation library, no inline `style` animation, and every motion utility has a reduced-motion counterpart.
- Deviations (M0-T08a review): new aliases `brand-strong` (gradient end) and `accent` (brand-colored text; `brand` is now the fill in both themes); status scales named `emerald`/`amber`/`rose`; enter animations fill `backwards`; the motion guard checks each class string on its own; `success-pop` and `flash` are defined for later screens; links styled as buttons share `ui/button-styles.ts`. Spec: `docs/specs/design.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge).
- Accept:
  - [ ] Owner reviews the deployed login and admin pages in light and dark. Open.
  - [x] Motion guard and tokens test fail on a deliberate violation (2026-10-30: `animate-pop-in bg-ink-500` in Badge turned both red; reverted).
  - [x] Bundle stays within budget (shell JS 118.4 KB, CSS 7.9 KB gzip). Deployed 2026-10-30 at `367cf70`; e2e 4/4.

✅ **M0-T09 Jobs queue + sweeper + mailer** · Depends: T03 · Needs: G7 + G4 for the live check (log mailer until then) — done 2026-10-30 (PRs #13, #14)
- Scope:
  - `jobs` table, `SKIP LOCKED` worker with retries/backoff, sweeper goroutine (registrable timed tasks, ≤ 1 s tick).
  - `MAILER=smtp|log`, fr/ar HTML+text templates in the recipient's locale.
  - `docs/ops/email.md` (SPF/DKIM/DMARC checklist).
- Deviations (M0-T09 review): migration 00005; `jobs` has extra columns (`max_attempts`, `locked_by`, `last_error`, timestamps) and finished jobs are deleted; `DB_MAX_CONNS` must be at least 6 (sweeper locks use their own 2-connection pool); `kourassa send-test-email --to <addr>` sends directly, `--queue` enqueues; SMTP settings are checked only when `MAILER=smtp` (PR #14: the first deploy crash-looped on production's lone `SMTP_USERNAME`, so the old API kept serving until the fix).
- Accept:
  - [ ] A test email from the deployed app reaches the owner's mailbox and a university inbox. Owner's mailbox: done 2026-10-30 (production invite email through Gmail SMTP, confirmed by the owner). University inbox: open (needs an address to test with; a domain sender waits for G4/G7).
  - [x] The job retry test is green (`TestRetryWithBackoffThenSuccess`, `TestDeadAfterMaxAttempts`; `-race -count=10` clean). Deployed 2026-10-30 at `d0aebf7`: migration 5 applied, worker and sweeper start with `mailer=log`.

✅ **M0-T10 Orgs + org settings (admin)** · Depends: T05, T08 — done 2026-10-30 (PR #22)
- Scope:
  - Org create, edit and archive.
  - Settings: name, slug, time zone, default language, upload limits override, grade-email on/off.
  - Admin console orgs list and detail.
  - Audit.
- Deviations (M0-T10 review): admin routes under `/app/admin/orgs` (list keyset-paginated, 50 per page; whole-object `PUT` for settings; archive/unarchive idempotent and reversible); upload overrides are per-org size (1 B–1 GiB) and file extensions, `null` = server default; archiving only hides the org from the active list for now (what it blocks is decided by the tasks that add logins and invites); `time/tzdata` is now embedded (it was not before); the e2e reuses one production org, `e2e-org`, and adds three audit rows per run. Spec: `docs/specs/orgs.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge).
- Accept:
  - [x] The admin creates and edits an org on the deployed site (2026-10-30, `38c7c89`: post-deploy e2e `orgs.spec.ts` created `e2e-org`, edited, archived and restored it; 5/5).
  - [x] A professor or student is denied (403) (`TestOnlyThePlatformAdmin`, `TestProductionRoutesFollowAccessRules`).
  - [x] Playwright journey (`e2e/tests/orgs.spec.ts`).

✅ **M0-T11 Academic years + semesters** · Depends: T10 — done 2026-10-30 (PR #24)
- Scope: admin CRUD under org settings (dates validated, no overlap within a year), read endpoint for professors.
- Deviations (M0-T11 review): years of one org do not overlap either (both rules enforced by `btree_gist` exclusion constraints, inclusive ranges); a semester must lie inside its year, a year cannot shrink past its semesters or be deleted while it has any; the admin works in a scope set to the org in the URL (ROADMAP 2.3 and `db-tenancy.md` updated); professors read through `GET /app/years`; screens follow the owner navigation rule (Round 75); the e2e uses a second fixed production org, `e2e-years`. Spec: `docs/specs/academic-years.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge).
- Accept:
  - [x] CRUD works on the deployed site (2026-10-30, `5b768c6`: migration 6 applied; post-deploy e2e `years.spec.ts` created, edited and deleted a year and a semester; 6/6).
  - [x] Overlap is rejected (`TestYearCRUDAndOverlap`, `TestSemesters`, and the e2e journey on production).
  - [x] A professor can read but not write (`TestProfessorReadsButCannotWrite`, `TestProductionRoutesFollowAccessRules`).

✅ **M0-T12 Professor invites (admin)** · Depends: T09, T10 — done 2026-10-30 (PR #26)
- Scope:
  - `invites` table; invite by email (7 days); resend creates a new token and revokes the old one; revoke.
  - Inviting an existing professor adds an org membership on acceptance.
  - Invite email in fr/ar, invite dialog and pending list in the admin console.
  - Audit.
- Deviations (M0-T12 review): acceptance itself (account creation, membership) is M0-T13; this task ships the link check `POST /public/invites/lookup` (the token travels in the link fragment, `/invite#<token>`, never in a URL path) and `invites.Lookup` for T13; non-professor, disabled and already-member accounts are refused, an expired invite is replaced on re-invite; `PUBLIC_BASE_URL` added (public https required when `MAILER=smtp`); nginx/Vite proxy `/public/`; no production Playwright journey creates invites (each sends a real email). Spec: `docs/specs/invites.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge).
- Accept:
  - [x] An invite email arrives (2026-10-30, `dec6e06`: production invite to the owner's address via Gmail SMTP, received and confirmed by the owner; the invite was then revoked).
  - [x] Expired and revoked tokens are refused (`TestExpiredRevokedAndUsedLinksAreRefused`).
  - [x] A resend invalidates the old link (`TestResendInvalidatesTheOldLink`).

✅ **M0-T13 Invite acceptance + professor workspace + org switcher** · Depends: T12 — done 2026-10-30 (PR #28)
- Scope:
  - Accept-invite page (set password), empty professor workspace (Classes and Courses empty states).
  - Org switcher shown only with 2+ orgs; `sessions.active_org_id`; auto-switch on a deep link after an authorization check.
- Deviations (M0-T13 review): acceptance is `POST /public/invites/accept` (new address → account with the invite's language, verified email, signed in; existing professor → membership added or re-activated, account never touched, signs in as usual); switcher endpoints `GET /app/me/orgs`, `POST /app/me/active-org`; the workspace lives at `/workspace/$orgId` (no switch on link preload); `/home` is students only; `MAILER=dir` (file mail catcher, refused for a public https site) lets the Playwright invite journey read links locally — in CI against production it is skipped (real SMTP). Google acceptance is M0-T15. Specs: `docs/specs/invites.md`, `docs/specs/auth.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge). The first automatic deploy of `1b3e653` failed its smoke check while CapRover was still swapping the web container; a re-run of the deploy for the same sha passed (smoke + e2e 6/6).
- Accept:
  - [x] A professor completes the flow on the deployed site (2026-10-30, `1b3e653`: production invite to the owner's mailbox, account created and signed in, confirmed by the owner).
  - [x] A second-org invite for the same professor adds a membership and shows the switcher (Playwright `e2e/tests/invite-accept.spec.ts`, run locally with `MAILER=dir` + `E2E_MAIL_DIR`: 7/7 on 2026-10-30; Go `TestAcceptNewProfessorThenSecondOrg`).

✅ **M0-T14 Password reset + devices** · Depends: T09, T13 — done 2026-10-30 (PR #30)
- Scope:
  - Self-service "forgot password" (email link, 30 min, single use, throttled) for all account kinds.
  - Signed-in devices list and "sign out other devices".
  - Admin-triggered reset email for a professor.
- Deviations (M0-T14 review): self-service reset covers global accounts (professors, the admin); students reset with their per-org accounts in M1-T04; the admin's reset button comes with the professor list (M0-T16; the endpoint exists); forgot answers never before 250 ms; a reset and "sign out other devices" also end impersonation sessions the account started; `RESET_RATE_PER_MIN` (5). The e2e reset journey runs with the `MAILER=dir` catcher (skipped against production). Spec: `docs/specs/auth.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge).
- Accept:
  - [x] The reset flow works end to end (2026-10-30, `fa2552d`: the owner reset the professor account's password on production; `TestResetEndToEnd`; e2e `reset.spec.ts` locally).
  - [x] Old sessions are revoked after a reset (`TestResetEndToEnd`, including impersonation; the owner's other browser was signed out).
  - [x] No account-enumeration leak (`TestForgotDoesNotRevealAccounts`: same status, body and headers, 250 ms floor).

**M0-T15 Google OIDC** · Depends: T13 · Needs: G4, G8
- Scope:
  - Start and callback with state/nonce/PKCE and ID-token verification.
  - Professor login with Google; accepting an invite with Google (the Google email must equal the invited email; assumption, issue 8); linking Google from the account page by verified email only.
  - The generic resolver is ready for students (used in M1-T04).
- Accept:
  - "Sign in with Google" works with the owner's client on the deployed domain.
  - An unverified email is never linked (test).

✅ **M0-T16 Professor account actions + audit log UI** · Depends: T14 — done 2026-10-30 (PR #32)
- Scope:
  - Deactivate (status disabled + revoke sessions) and reactivate.
  - Resend invite and admin reset from the professor detail page.
  - Audit log view with filters (org, actor, action, date) and keyset pagination.
- Deviations (M0-T16 review): a global professor directory (`/admin/professors`, search + status filter) leads to the detail page; deactivation also ends impersonation sessions of the professor; reactivation does not revive ended sessions; a session start re-reads the account status under a share lock, so a login or invite acceptance racing a deactivation starts no session; the audit actor filter takes an email; the date filter uses days of the app's time zone, the "to" day included; the org filter offers the first 50 orgs. Migration 00009 adds an admin read policy on invites and an audit actor index. Spec: `docs/specs/professors.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge). Owner check on production still open.
- Accept:
  - [x] A deactivated professor cannot log in, and existing sessions die (`TestDeactivateAndReactivate`: own and impersonation sessions get 401, login refused, a stale session start refused).
  - [x] Each action appears in the audit view (same test; `TestAuditFilters`; e2e `audit.spec.ts` on production after the deploy of `5edd012`).
- Class read-only effects are wired in M1-T22.

✅ **M0-T17 WS hub core** · Depends: T05 — done 2026-10-30 (PR #34)
- Scope:
  - `GET /app/ws?v=1`, cookie auth at upgrade, origin check, heartbeats.
  - Server-driven subscription registry (recomputed on demand), ephemeral channel publish API.
  - Client-message dispatcher with per-message re-authorization, acks, `ws_dedupe` with a TTL sweeper task, per-connection rate limit, bounded queues with a slow-consumer close code.
  - Connection-count metric.
- Deviations (M0-T17 review): package `internal/realtime`; close codes 4000 (resync required, slow consumer) and 4401 (session ended); the session is re-checked per message and once a minute on an idle socket without sliding its expiry (`auth.Peek`), so revocations reach an idle socket within about a minute; dedupe claims the message id before running (a concurrent retry gets `in_progress`, never a second run) and stores only final outcomes; graceful shutdown with 1001; M0 topics are `user:{id}` only; `Hub.Connections()` is the metric (shown in M0-T23); no per-account connection cap yet. The smoke checks the upgrade through nginx. Spec: `docs/specs/realtime.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed before merge). Main CI first failed on a pre-existing racy sweeper test, fixed in PR #35.
- Accept:
  - [x] WS protocol tests (topic authorization, idempotent ack, slow consumer, rate limit) are green on CI (`internal/realtime/hub_test.go`; main CI run for `e928cb1`; deploy smoke: `/app/ws` reaches the API on production).

✅ **M0-T18 Stored events (class/user topics)** · Depends: T17, T09 — done 2026-10-30 (PR #37)
- Scope:
  - `events` + `topic_seq`, outbox helper used inside service transactions, one coalesced `NOTIFY` per transaction.
  - Listener with resync after a LISTEN outage, resume from `last_seq`, `resync` beyond the window, 7-day prune task.
- Deviations (M0-T18 review): the NOTIFY carries the transaction's topic names (or `*` past 7900 bytes), not event ids (§2.5); after a LISTEN outage the listener catches up every subscribed topic instead of sending resync; each connection has a pump that sends stored events at the socket's pace and reads a burst over 256 events (or a lagging topic) from the database itself, so bursts never close the socket with 4000; resume acks `{resync, ignored}` first, then replays (client rule in `docs/specs/realtime.md`); `Emit` holds the topic's row lock until commit, so services emit last and in sorted topic order; `events.created_at` is `clock_timestamp()`. Migration 00011. Reviewed by a separate agent (one blocking item — bursts over the send queue closed the socket — and the should-fix items fixed before merge).
- Accept:
  - [x] Protocol tests (resume, gap → resync, NOTIFY coalescing, no lost events across a listener restart) are green (`internal/realtime/events_test.go`, plus bursts larger than the send queue, live hole, concurrent emitters, `*`; main CI run for `7c5c2e9`, deployed).

✅ **M0-T19 Frontend socket client** · Depends: T18, T08 — done 2026-10-30 (PR #39)
- Scope:
  - Single socket client with reconnect (backoff + jitter), resume with last seqs, event → TanStack Query cache patch registry.
  - Offline banner, ack/pending helper for optimistic writes.
- Accept:
  - [x] Killing the server connection shows the banner, and on reconnect state is resumed.
  - [x] Vitest with a mock socket.

✅ **M0-T20 Read-only impersonation** · Depends: T16, T17 — done 2026-10-30 (PR #40)
- Scope:
  - Start with a required reason and a fresh re-authentication (password or Google, within the last 5 minutes; Round 66), and stop.
  - Impersonation session flag; REST + WS write allow-list (blocks "reads that write"); banner in the UI.
  - Academic reads are allowed only inside impersonation.
  - Audit start and stop.
- Accept:
  - [x] The impersonation suite proves every mutating REST route and WS write type is rejected.
  - [x] Outside impersonation, academic reads return 403/404.
  - [x] The banner is visible.

✅ **M0-T21 Files service (R2)** · Depends: T05 · Needs: G6 — done 2026-10-30 (PR #43; production storage is MinIO on CapRover until G6, Round 77)
- Scope:
  - `Store` interface + S3 implementation (R2 in prod, MinIO in dev).
  - `files` table (`owner_kind`, `ref_count`).
  - `POST /app/files` → presigned PUT with signed size/type and limits from env or the org override; `GET /app/files/{id}` → authorization → presigned GET.
  - Usage per org and per professor.
  - First consumer: org logo upload in the admin org settings.
- Accept:
  - [x] A logo uploads and displays on the deployed site (production e2e `logo.spec.ts`, 2026-10-30).
  - [x] Oversize and wrong-type uploads are refused by the storage (production MinIO, 2026-10-30; must pass against R2 before switching, docs/specs/files.md).
  - [x] The download URL expires.

**M0-T22 Backups + restore drill** · Depends: T03, T21 · Needs: G5 · **Deferred by the owner (Round 78)**
- Scope:
  - Cron container: nightly encrypted `pg_dump` to the backup bucket, `backup_status` row.
  - `scripts/restore-drill.sh` + `docs/ops/restore.md`.
- Accept:
  - A backup object appears after the first night.
  - A restore to a scratch DB is performed and recorded, and R2 files are still readable from the restored DB.

✅ **M0-T23 Admin home** · Depends: T19, T21, T22 (Round 78: built before T22; the backup line shows "not set up" until it lands) — done 2026-10-30 (PR #45)
- Scope:
  - System health (last backup time and size, R2 usage per org and per professor, DB size, app sha, WS connections).
  - Pending onboarding (unaccepted and expired invites with one-click resend; professors with no class, live from M1).
  - Activity counters for what exists (active professors this week).
  - Recent audit events.
  - Aggregates are cached ~60 s, counts only (no student names), and refresh live via the admin's `user:` topic.
- Accept:
  - [x] The page renders on the deployed site (production e2e `admin-home.spec.ts`, 2026-10-30).
  - [x] The counters change live after an invite is accepted (backend event test, Vitest over the mock socket, local e2e with the mail catcher).

**M0-T24 ★ M0 release (`pilot-v0.1`)** · Depends: all of M0 · Needs: G11
- Scope:
  - Hardening pass (CSP/HSTS, cookie flags, rate limits reviewed, headers test).
  - `docs/` (architecture, ops, env).
  - Full Playwright smoke; Lighthouse report recorded.
  - Release note and tag.
  - Uptime ping configured by the owner.
- Accept: the M0 exit checklist passes on the deployed site.

### M1 — Classes + QR attendance (`pilot-v0.2`)

**Goal:** professors run real classes. Students join from their phones, check in by QR or code in seconds, and professors see, correct and export attendance and give +/− participation marks.
**Entry:** `pilot-v0.1` tagged; domain, SMTP and Google live (G4, G7, G8), since students need email verification and Google login.
**Checkpoint `pilot-v0.2-rc1` (first real class):** M1-T01…T15 done (including the load test). The owner can then run attendance in a real class while the rest of M1 lands.
**Exit / demo checklist:**
- [ ] Professor creates a course shell and a class (semester, groups), imports a roster CSV/XLSX with groups, shares the join link.
- [ ] A student signs up (Google, and email with verification), joins from a phone, waits for approval. Bulk approve works, and auto-approve lets a student in at once.
- [ ] A student adds an Apogee ID and institutional email, the roster match is confirmed by the professor, and the student lands in the right groups.
- [ ] Start now → projector shows QR + code + count + names ticker. 20 students check in by camera deep link and typed code, and late arrivals show orange.
- [ ] The professor's phone remote marks a student present and gives a +/− mark. The session auto-closes at 2 h, and absentees get `absent` rows.
- [ ] Corrections and excused status, justification review, sessions list + grid, stats, CSV/XLSX export, printable sheet.
- [ ] Student class details page. Archive makes the class read-only. A deactivated professor's classes are read-only.
- [ ] Student self-service export and deletion request (7-day grace). Professors send feedback. The landing page is live.
- [ ] 300-simultaneous check-in load test recorded. Ramadan time-zone tests green.

✅ **M1-T01 Courses (shell)** · Depends: M0 (Round 79: started while M0-T15/T22/T24 wait on the owner) — done 2026-10-30 (PR #48)
- Scope:
  - `courses` (professor-owned, owner-RLS): title, description, language.
  - Courses screen (list, create, edit) next to Classes.
- Accept:
  - [x] Owner RLS test: another professor and the admin outside impersonation can't read it.
  - [x] Playwright creates a course (`courses.spec.ts`, run locally with the mail catcher; skipped in production e2e, which has admin credentials only).
- *(Moved from M2 because a class requires a course at creation; issue 3.)*

✅ **M1-T01a App header + collapsible sidebar** · Depends: M0-T08a · *(owner requirement, Round 80)* — done 2026-10-30 (PR #50)
- Scope:
  - A slim header at the top of the signed-in shells (professor, admin; student shell when it exists) with the org switcher, the theme switch, the language switch and the current user as a round avatar with initials (menu: account, sign out).
  - The sidebar collapses to icons only with a toggle button, like claude.ai: labels hidden, tooltips on the icons, the choice remembered per browser, phone layout unchanged (drawer). RTL mirrors it. Animations through Tailwind only, reduced motion honoured.
- Accept:
  - [x] The header shows on every signed-in page in fr/ar, light/dark; the org switcher, theme and language work from it.
  - [x] Collapsing and expanding keeps every page usable; the state survives a reload; Vitest and an e2e cover the toggle (`header.spec.ts`, green on production 2026-10-30).

✅ **M1-T01b Header order and full-width pages** · Depends: T01a · *(owner rules, Round 81)* — done 2026-10-30 (PR #52)
- Scope: the org switcher moves to the header's start, opposite the language, theme and user controls; the signed-in shells' main area uses the full width (no `max-w-6xl` column), the student shell's too.
- Accept:
  - [x] The switcher is in the header's start area, not among the user controls (Vitest).
  - [x] On a 1280 px window the page fills the width beside the sidebar, expanded or collapsed (e2e `header.spec.ts`).

✅ **M1-T02 Classes + class page shell** · Depends: T01, M0-T11 — done 2026-10-31 (PR #54)
- Scope:
  - `classes` (org-scoped, course link required, semester, settings from 2.6), create and edit forms, professor class list.
  - Class page: Overview + tabs strip (Students, Attendance, Materials, Quizzes, Grades with empty states; tabs scroll on phone).
  - Join code generate and regenerate.
  - Read-only predicate helper (with tests, used from T11 on).
  - Course link cannot change once the class has a released section or a quiz (assumption, issue 18).
- Accept:
  - [x] Cross-tenant and IDOR tests (RLS harness; `internal/classes` `TestAccess`).
  - [x] The class is visible only in the active org.
- Deviation: the course link stays changeable until M2/M3 bring released sections and quizzes (issue 18); spec `docs/specs/classes.md`.

✅ **M1-T03 Groups + members + Students tab** · Depends: T02 — done 2026-10-31 (PR #56)
- Scope:
  - `class_groups` (cours/TD/TP), `class_members`, `member_groups`.
  - Students tab: list with group chips, "unassigned" filter, multi-select bulk move ("Move to TD2"), remove student.
  - Membership change emits a `user:` event that triggers a WS resubscribe.
  - *(Owner request, Round 82)* Join QR code on the class's join card: the join link `/join?code=<CODE>` with the code built in, copy link, enlarged view; `/join` public, filled by T05.
- Accept:
  - [x] Bulk move of 50 members is one request and one transaction (`internal/classes` `TestBulkMove`).
  - [x] Removal revokes topic access live (WS test `TestRemovalRevokesTopicLive`).
  - [x] The join QR encodes the join link with the code; a new code changes it (Vitest).
- Spec: `docs/specs/class-members.md`; QR in `docs/specs/classes.md`.

✅ **M1-T04a Student accounts: email + password** · Depends: M1-T03 · *(owner rule, Round 87: split from M1-T04; Round 88: signup from a join link or code)* — done 2026-10-31 (PR #67)
- Scope:
  - Student signup from a class's join link or code (the class fixes the org) with email + password and verification (6-digit code + link, 30 min, throttled resend).
  - Login with email + password; a picker when the password matches accounts in several orgs.
  - Students' password reset.
  - `returnTo` survives signup and verification. Verified status is required to join (enforced by M1-T05).
- Accept:
  - [x] A student signs up from a join link, verifies and logs in again (e2e with the mail catcher, `students.spec.ts`).
  - [x] The same address in two orgs gets the picker (test).

**M1-T04b Student Google sign-in + linking** · Depends: M1-T04a, M0-T15 · Needs: G4, G8
- Scope:
  - Google sign-in for students; linking Google to an existing account by verified email (the same account), and a Google-created account adding a password later (owner rule, Round 87).
  - Org resolution by identity with a picker for several orgs or account kinds (issue 7).
- Accept:
  - A student signs up with Google on the deployed site, and adds a password; another links Google to a password account.
  - The same Google identity in two orgs gets the picker.

✅ **M1-T05 Join flow + approval queue** · Depends: T03, T04a — done 2026-10-31 (PR #68)
- Scope:
  - Link/code → confirmation screen (class name, professor) → pending, or active when auto-approve is on. The link is `/join?code=<CODE>`, the join QR's target (Round 82).
  - Professor queue on the Overview tab with bulk approve and reject; approve/reject emails.
  - `join.requested` to the professor's `user:` topic (live), membership event to the student.
  - Archived or read-only classes refuse joins.
- Accept:
  - [x] Playwright: join → professor approves → the student sees the class live without a refresh (`students.spec.ts`; needs the mail catcher, so it runs locally, skipped on production).
  - [x] Auto-approve joins instantly (`TestJoinRefusals`).
  - [x] A regenerated code invalidates the old one (`TestJoinRefusals`).

✅ **M1-T06 Student app shell** · Depends: T05 — done 2026-10-31 (PR #70)
- Scope:
  - Bottom tab bar Classes · Grades (empty state) · Me (mirrored in RTL), sidebar on laptop.
  - Classes home (class cards with group, "+ Join a class").
  - Student class page skeleton (header, sections to be filled by later tasks).
- Accept:
  - [x] Phone and laptop screenshots in fr/ar reviewed (`students.spec.ts` with `E2E_SHOTS`).
  - [x] Bundle within budget (app shell 163 KB gzip of 350 KB; student pages a 1.1 KB lazy chunk).

✅ **M1-T07a "Me" tab: profile + institutional identity** · Depends: T06, M0-T21 · *(split from M1-T07 before starting, rule 2.9.2; Round 91)* — done 2026-10-31 (PR #72)
- Scope:
  - Profile: name, optional photo (client-side resize → R2) and phone.
  - Apogee ID and institutional email (code-verified; never a login identifier; unique per org among verified values).
  - Changing a confirmed ID opens a review request (the professor reviews it in M1-T09).
- Accept:
  - [x] The institutional email cannot be used to log in (`TestInstitutionalEmailIsNotALogin`).
  - [x] Changing a confirmed ID creates a review request instead of an overwrite (`TestConfirmedIDChangeOpensReview`).
- Spec: `docs/specs/profiles.md`.

✅ **M1-T07b Account and security + saved preferences** · Depends: T07a · *(split from M1-T07, Round 91)* — done 2026-11-01 (PR #80)
- Scope:
  - Account and security on the Me tab: password change (current password required; other sessions signed out), devices (already there), linked Google once M1-T04b exists.
  - Language and theme saved on the account and applied at sign-in (`accounts.locale`, `accounts.theme`; web-app.md "Not done yet").
- Accept:
  - [x] A language picked on one device is the language on the next sign-in elsewhere (Go `TestPreferences`, web `AccountSecurity.test.tsx`).
  - [x] A password change signs the other sessions out (`TestChangePassword`).
- Deviations (review): a wrong current password counts as a failed re-authentication (the 5th ends the session); `prefs_saved_at` (migration 00024) lets an account that never saved keep the device's choice; the current session's token is not rotated. Linked Google waits for M1-T04b. Spec: `docs/specs/auth.md` (Account and security).

✅ **M1-T08 Roster import** · Depends: T03 — done 2026-10-31 (PR #56)
- Scope:
  - CSV/XLSX upload (server-side streaming parse with a memory cap).
  - Column mapping (ID, name, email, cours/TD/TP groups) → preview with errors → commit; unknown groups are created on confirmation.
  - `roster_imports`, `roster_entries`.
- Accept:
  - [x] A 400-row XLSX imports within the memory cap (`TestFourHundredRowsWithinMemoryCap`, `TestImportJourney`).
  - [x] Malformed rows are reported in the preview, not committed (`TestImportJourney`).
- Spec: `docs/specs/roster.md`. The XLSX reader is our own (zip + XML, streamed sheet, 16 MiB per part, 2 000 rows, 20 columns); CSV must be UTF-8.

✅ **M1-T09 Roster matching** · Depends: T07a, T08 — done 2026-10-31 (PR #74)
- Scope:
  - Match a student's institutional ID or verified institutional email against `roster_entries` → suggested match on the professor's Students tab → confirm → groups applied, `claimed_by` set.
  - The professor reviews students' requests to change a confirmed ID (`identity_reviews`, M1-T07a): approve (the new ID becomes the confirmed one) or reject.
  - Unmatched students are listed.
- Accept:
  - [x] A match needs professor confirmation (`TestMatchJourney`: nothing claimed before a confirmation; e2e `students.spec.ts`).
  - [x] One roster entry cannot be claimed twice (`TestMatchJourney`: `entry_claimed`, `member_claimed`).

✅ **M1-T10 Attendance sessions core** · Depends: T03 — done 2026-10-31 (PR #58)
- Scope:
  - `attendance_sessions` and `attendance_records`.
  - "Start now" for a group (`ends_at` = start + class default 2 h, editable before or during) and planned sessions for a date and time (opened by the professor).
  - Late window from the class default.
  - Manual close, plus a sweeper auto-close at `ends_at` (≤ 1 min) that writes `absent` rows for every roster member of the group without a record.
  - Embedded `time/tzdata`; Ramadan shift tests.
  - "Start session" button in the class header.
- Accept:
  - [x] Auto-close writes absent rows exactly once (`internal/attendance` `TestAutoCloseWritesAbsentOnce`: four concurrent runs and a fifth).
  - [x] A session spanning the time-zone change closes at the right UTC instant (`TestRamadanShift`, the 2026-03-22 shift with the embedded tzdata).
- Deviations (review): the sweeper's auto-close writes no audit row (no actor; `closed_by` NULL records it); planned sessions never open or expire by themselves (M1-T18 lists past ones); a session can also cover the whole class (`group_id` NULL); a group with sessions cannot be deleted (`409 group_has_sessions`). Spec: `docs/specs/attendance.md`.

✅ **M1-T11 Check-in core (REST)** · Depends: T10 — done 2026-10-31 (PR #60)
- Scope:
  - Per-session HMAC secret, 20 s time step, 1-step grace, 6-character code from an unambiguous alphabet, deep-link URL `https://<domain>/c/<session>#t=<token>`.
  - `POST /app/attendance/check-in` with the roster gate (active member of the session's group), present/late by time, idempotent on the PK, wrong-code throttle 5/min, read-only predicate.
  - Pre-login check-in ticket (assumption, issue 1): a valid token presented before login yields a signed 3-minute ticket redeemed after login.
  - Advisory IP/device notes recorded.
- Accept:
  - [x] Token expiry and grace (`internal/attendance` `TestTokenExpiryAndGrace`, step boundaries).
  - [x] Roster gate (`TestCheckInRosterGate`).
  - [x] Double check-in returns the same result, also concurrently (`TestCheckInJourney`, `TestConcurrentCheckIns`).
  - [x] Throttle (`TestWrongCodeThrottle`).
  - [x] Archived class refusal (`TestCheckInRefusals`, also a deactivated owner).
  - [x] A ticket redeemed after a 2-minute login (`TestTicketAfterLogin`).
- Deviations (review): routes `POST /app/attendance/check-in`, `POST /public/attendance/tickets` (failures limited to 60/min/IP), and the professor's `GET …/sessions/{id}/code` for the projector (an impersonation can read it, as every read); token 16 base64url characters, code 6 of `ABCDEFGHJKMNPQRSTUVWXYZ23456789`; the step is the class's `qr_step_seconds`; a recent code answers `code_expired`, and expired codes count toward the throttle (`CHECKIN_WRONG_RATE_PER_MIN`); the ticket is not bound to a student (anyone holding it checks in for 3 minutes, at the scan time); advisory notes are the IP and user agent; no audit row or event per check-in (M1-T12/T14 add the stream). Production check: the routes answer on the deployed site; a full student check-in there waits for student signup (M1-T04). Spec: `docs/specs/attendance.md`.

✅ **M1-T12 Projector view** · Depends: T11, M0-T19 — done 2026-10-31 (PR #62)
- Scope:
  - Full-screen projector page: QR (lazy renderer) refreshed from the `session:{id}` projector stream (token sent only to this connection), typed code, late countdown, live count.
  - Names ticker (first name + last initial, checked-in only; hidden when `projector_show_names=false`).
  - "Remote" button showing a QR for the professor's phone.
- Accept:
  - [x] The token never appears on student connections or in `events` (`internal/attendance` `TestProjectorStream`).
  - [x] The ticker updates within one frame of the event (`ProjectorPage.test.tsx`, asserted after a 16 ms frame).
- Deviations (review): the projector asks over the socket each step (`attendance.projector`; the ack, to that connection only, carries the token, code and counts) and is attached to the ephemeral `session:{id}:projector` channel by the handler (`realtime.Attach`; dropped on org change, detached when the page closes); check-ins are pushed there after commit, in process (one API instance); the refresh runs from an absolute deadline (a `refetchInterval` would be restarted by every push); a read-only class or a planned session shows why there is no code; the ticker initial skips an article (ال, El-, Al-); "Télécommande" opens the class's Présence tab on the phone until M1-T14. Production check: deploy smoke (`/revision.txt` = `/web-revision.txt` = `cf5fba6`) and the post-deploy e2e passed; the projector e2e step needs the mail catcher (run locally). Spec: `docs/specs/attendance.md`.

✅ **M1-T13 Student check-in UX** · Depends: T11, T06 — done 2026-10-31 (PR #76)
- Scope:
  - Deep-link landing → (login via ticket) → full-screen confirmation (class, group, exact time; green, orange if late; stays until dismissed).
  - In the class page, a "Check in" button only while a session of the student's group is open, with the lazy QR scanner and the typed-code field.
  - WS `attendance.check_in` with REST fallback.
  - "No connection, try again" and "Code expired" states.
- Accept:
  - [x] Playwright deep-link check-in and typed-code check-in on a phone viewport (`e2e/tests/students.spec.ts`, mail catcher: local run 17/17; production e2e 11 passed, 6 skipped at `02274ed`).
  - [x] The scanner chunk is not in the main bundle (`npm run budget`: "QR scanner is lazy").
- Deviations (review): socket `attendance.check_in` throttle answers `too_many_attempts`; student list `GET /app/me/classes/{id}/attendance`; a signed-out deep link keeps a ticket in `sessionStorage` and the login redeems it. Spec: `docs/specs/attendance.md` (Student check-in).

✅ **M1-T14 Live roster + phone remote + close** · Depends: T12, T13 — done 2026-10-31 (PR #78)
- Scope:
  - Staff stream on `session:{id}`: roster with live status, filter, one-tap "mark present" (`source=manual`, audited), close session.
  - The phone remote is a second professor connection with the same actions.
  - Both screens stay in sync.
- Accept:
  - [x] A check-in on one device shows on the projector, laptop roster and phone within 1 s (Go `TestLiveRoster`; e2e `students.spec.ts`, local 17/17; production e2e 11 passed, 6 skipped at `7dff343`).
  - [x] A manual mark is audited (`attendance.marked_present`, once).
- Deviations (review): a manual mark is counted on the projector without the name; the roster is asked on every mount. Spec: `docs/specs/attendance.md` (Live roster and phone remote).

✅ **M1-T15 Check-in load test (gate for the first real class)** · Depends: T14 — done 2026-11-01 (PR #79; tag `pilot-v0.2-rc1`)
- Scope:
  - `scripts/loadtest/checkin`: 300 clients connect and check in within 20 s against a staging-sized deploy.
  - Measure p95 confirm latency, memory and DB locks; fix hot spots; record results in `docs/perf/`.
  - Tag `pilot-v0.2-rc1`.
- Accept:
  - [x] No errors, no lost check-ins (300/300 in each of three runs).
  - [x] p95 confirm < 300 ms (8–18 ms).
  - [x] RSS within budget (~100 MB; budget proposed at ≤ 256 MB, none was set).
- Deviations: run on a staging-sized local stack (a laptop), not the real 2 GB server (accepted risk 9, owner decision pending); no hot spots, no code change. Results: `docs/perf/checkin.md`.

✅ **M1-T16 Participation +/− marks** · Depends: T14 — done 2026-11-01 (PR #81)
- Scope:
  - `participation_marks`: +1 or −1 with a quick tag and optional note (≤ 200).
  - Given from the live roster (tap student → + / −) and from the student class details page (no session).
  - Undo in the toast; delete from history.
  - Professor-only (never in student APIs); audited.
- Accept:
  - [x] Student endpoints never expose marks (`TestStudentsNeverSeeMarks`).
  - [x] Undo removes the row (`TestMarksJourney`, web `Participation.test.tsx`).
- Deviations (review): a mark's session is an opened one; the history shows the latest 50, deleted without a confirm; the student class details page's dialog comes with M1-T20. Spec: `docs/specs/participation.md`.

✅ **M1-T17 Corrections, excused, advisory flags** · Depends: T14 — done 2026-11-01 (PR #82)
- Scope:
  - Professor changes any record (present/late/absent/excused) with a required reason (audited).
  - Advisory flags on the session (many check-ins from one IP or device, timing outliers) shown to the professor.
- Accept:
  - [x] A correction after close works (`TestCorrections`, web `Corrections.test.tsx`).
  - [x] Flags never block a check-in (`TestFlagsNeverBlock`).
- Deviations (review): the reason stays on the record, not in the audit; `same_device` uses a per-browser id (hashed, migration 00026); `other_network` only when the room's network has half the check-ins. Spec: `docs/specs/attendance.md` (Corrections and advisory flags).

✅ **M1-T18 Attendance tab: sessions list + grid** · Depends: T17 — done 2026-11-01 (PR #83)
- Scope:
  - Sessions list (date, group, counts) ⇄ students × sessions grid (virtualized), group filter, click a cell to correct.
  - Planned sessions are listed and editable.
- Accept:
  - [x] A grid with 300 students × 30 sessions scrolls smoothly (web `AttendanceHistory.test.tsx`: a window of rows, row-boundary updates, memoized rows).
  - [x] A cell edit updates the counts live (same test).
- Deviations (review): a closed session's empty cell is "not concerned"; table semantics; check-ins reach an open grid at the next refetch. Spec: `docs/specs/attendance.md` (History).

✅ **M1-T19 Stats + exports + printable sheet** · Depends: T18 — done 2026-11-01 (PR #85)
- Scope:
  - Per-student totals and rate per group; class average on Overview; absence trend (hand-rolled SVG).
  - CSV/XLSX streaming export; print stylesheet for the sign-in sheet.
- Accept:
  - [x] Export columns match the grid (`TestStatsAndExport`, CSV fr and XLSX ar).
  - [x] The print preview is readable in fr and ar (e2e `students.spec.ts` in print media; screenshots checked).
- Deviations (review): rates over closed sessions, a group's over its own and the whole class's sessions; CSV text never starts a formula; a cut export is flagged. Spec: `docs/specs/attendance.md` (Stats, exports and the sign-in sheet).

✅ **M1-T20 Student class details page (professor)** · Depends: T16, T18, T09 — done 2026-11-01 (PR #86)
- Scope:
  - Attendance history (status, justifications, rate per group), +/− history with net count.
  - Profile and identity (emails, IDs, groups, roster match, join date).
  - Private professor note (≤ 2,000).
  - Grades section reserved for M3.
- Accept:
  - [x] The note and marks are never returned to the student (`TestMemberDetails`).
- Deviations (review): the phone is not shown; group rates as M1-T19 (by group id, with whole-class sessions); justifications on the page with M1-T21. Spec: `docs/specs/class-members.md`.

✅ **M1-T21 Absence justifications (student upload + professor approval)** · Depends: T17, T07a · *(kept in the pilot, Round 67)* — done 2026-11-05 (PR #87)
- Scope:
  - The student submits a justification (file via R2 + note) for an absent or late record from their class page.
  - The professor approves (→ excused) or rejects from the details page and Attendance tab.
  - Email to the student on the decision.
- Accept:
  - [x] Only the student's own records can be justified; approval sets excused and is audited (`TestJustifications`).
- Deviations (review): a read-only class takes no justification; approval refused once the record was corrected; an impersonating admin sees no note or file; approval is pushed to the live roster. Spec: `docs/specs/attendance.md`.

✅ **M1-T22 Archive + deactivation effects** · Depends: T14 — done 2026-11-05 (PR #88)
- Scope:
  - Archive and unarchive a class (`purge_at` = archive + 1 year; purge job in M3-T19).
  - Archived and deactivated-owner classes are read-only on every student write path; students keep read access.
  - Deactivating a professor closes their open sessions.
- Accept:
  - [x] The read-only predicate is covered for join, check-in and justification (tests); reactivation restores writes.
- Deviations: the sweeper closes a read-only class's open sessions (≤ ~15 s, migration `00030`), also on an org archive or a disabled membership; the student's class carries `read_only`. Spec: `docs/specs/classes.md`.

**M1-T23 Student data rights (attendance scope)** · Depends: T20 · *(moved earlier from P3; issue 13)* — split into T23a and T23b (Round 102)

✅ **M1-T23a Student data export** · Depends: T20 — done 2026-11-05 (PR #89, #90)
- Scope: self-service export, a JSON + CSV zip: account and profile, classes, attendance, justifications. Not the professor's private notes nor participation marks (Round 102).
- Accept:
  - [x] The export holds the student's own data only, in their org; another student's data never appears (`TestStudentExport`).
- Deviations: streamed at once (no job, stored file or 24 h link); the files' bytes are not in the zip. Spec: `docs/specs/data-rights.md`.

✅ **M1-T23b Student account deletion** · Depends: T23a — done 2026-11-05 (PR #91, #92)
- Scope:
  - Deletion: re-authentication + typed confirmation → 7-day grace, account frozen (logging in cancels) → account, profile, photo, phone, emails, R2 files and sessions deleted; memberships and records re-pointed to "Former student #n".
  - Warning that professors keep anonymized results.
  - M3-T19 extends both to quiz and grade data.
- Accept:
  - [x] After the grace period no PII remains (`TestStudentDeletion` scans every table); class stats are unchanged; cancellation works (login or password reset).
- Deviations: the request is re-auth + the email typed; the purge is one SECURITY DEFINER function (no new write grants); the professor's imported roster row stays, unclaimed; signing in or a password reset within the 7 days cancels (Round 102). Spec: `docs/specs/data-rights.md`.

✅ **M1-T24 Feedback form (professors)** · Depends: M0-T21 — done 2026-10-31 (PR #64)
- Scope:
  - In-app form (page, app sha, text, optional screenshot), stored and emailed to the owner, rate-limited.
  - Admin list with a "handled" toggle.
- Accept:
  - [x] Students do not see it (`internal/feedback` `TestSendRefusals`, `FeedbackPage.test.tsx`; restrictive RLS keeps students and other professors off the rows).
  - [x] A submission arrives by email (`TestSendAndEmail`; `e2e/tests/classes.spec.ts` reads the delivered email from the mail catcher, run locally; on production it goes to the platform admin's address through the owner's Gmail).
- Deviations (review): "Envoyer un retour" sits in the account menu (the header order is fixed by Round 81); the email goes to every active platform admin; the screenshot is a `feedback_screenshot` org file (png/jpg/webp ≤ 5 MiB) read by its uploader and the platform admin; `FEEDBACK_RATE_PER_HOUR` (10), only stored feedback counts; handled/reopened are audited and written in the row's org scope. Production check: deploy smoke at `b912e18` and the post-deploy e2e passed. Spec: `docs/specs/feedback.md`.

✅ **M1-T25 Landing page + contact form** · Depends: M0-T09 · Needs: G4, G7 · *(moved from M0; issue 4)* — done 2026-11-05 (PR #94, #95, #96)
- Scope:
  - Static fr/ar page (professors and students sections, separate calls to action, wordmark).
  - Honeypot + rate-limited `POST /public/contact` → email to the owner.
- Accept:
  - [ ] Live at the domain root: waits for G4 (live at the CapRover URL's root meanwhile).
  - [ ] The form delivers: owner check of a real message on production open.
  - [x] Lighthouse recorded (`docs/perf/landing.md`).
- Deviations: live at the CapRover URL's root until the domain (G4); professors' call to action is "Demander un accès" (the contact form), as they are invited; contact messages are not stored (the email is the record). Spec: `docs/specs/landing.md`.

✅ **M1-T26 ★ M1 release (`pilot-v0.2`)** · Depends: all of M1 — done 2026-11-05 (PR #97); the tag waits for the owner's checks
- Scope:
  - Admin home counters (classes, students, sessions this week; professors with no class).
  - Playwright journeys (join + approve, deep-link check-in).
  - Release note, Arabic copy reviewed by the owner, tag.
- Accept:
  - [ ] The M1 exit checklist passes on the deployed site: see `docs/releases/pilot-v0.2.md` (owner checks, Google sign-in G4/G8 and the domain G4 open).
- Deviations: the counters are read on load (no push); the join + approve and deep-link check-in journeys are `students.spec` (they need the mail catcher, so they run locally, not against production); the tag waits for the owner's checks. Release note: `docs/releases/pilot-v0.2.md`.

### M2 — Courses + materials (`pilot-v0.3`)

**Goal:** professors write a course once (syllabus, sections/chapters, materials). Each linked class decides when each section or chapter appears, and students read on their phones and mark items done.
**Entry:** `pilot-v0.2` tagged.
**Exit / demo checklist:**
- [ ] Course with a syllabus, 3 sections, 2 chapters, a Markdown page with code and a table, a PDF, a YouTube embed and a link.
- [ ] Two classes linked to the course: chapter 2 opens on different dates in each. Hidden by default; a chapter is hidden while its section is hidden.
- [ ] A student reads on a phone, opens the PDF, plays the video inline and marks items done. The professor sees progress.
- [ ] Editing the course updates both classes live. Deleting a released section warns and lists the affected classes.
- [ ] A section is copied from one course to another.

✅ **M2-T01 Markdown editor + renderer + syllabus** · Depends: M1-T01 — done 2026-11-05 (PR #98)
- Scope:
  - Lazy chunk: `<textarea>` + small toolbar (bold, list, link, code) + live preview.
  - Small Markdown parser (GFM tables, fenced code highlighting on render only), vetted sanitizer, `dir="auto"` per block.
  - Testid on the rendered container only (assumption, issue 19).
  - Course syllabus edited with it and shown to students in every linked class (always visible; assumption, issue 17).
- Accept:
  - [x] XSS test corpus is sanitized; the editor is not in the main bundle (budget gate); mixed fr/ar paragraphs render with the right direction (`render.test.ts`).
- Deviations: marked + DOMPurify + highlight.js (pinned) rather than a home-made parser, for a vetted sanitizer; raw HTML is escaped; images only from `/app/files/`; the student reads the syllabus when the page opens (live updates with M2-T07). Spec: `docs/specs/markdown.md`, `docs/specs/courses.md`.

✅ **M2-T02 Sections + chapters** · Depends: T01 — done 2026-11-05 (PR #99)
- Scope:
  - `sections` (one nesting level), create, rename, reorder (keyboard-accessible), delete.
  - Deleting a section that any class released asks for confirmation and lists those classes.
- Accept:
  - [x] Owner-RLS tests; nesting deeper than one level is rejected (API and database; `TestSections`).
- Deviations: reorder is up/down buttons sending the whole sibling order; the delete confirmation lists the releasing classes from M2-T06 (no releases yet). Spec: `docs/specs/courses.md`.

✅ **M2-T03 Page + link items** · Depends: T02 — done 2026-11-06 (PR #100)
- Scope: `items` of kind page (Markdown) and link; reorder within a section.
- Accept: CRUD works on the deployed site; links open with `rel=noopener`.
- Deviations: items stay in their section (no move between sections in M2). Spec: `docs/specs/courses.md`.

✅ **M2-T04 File items + images in pages** · Depends: T03, M0-T21 — done 2026-11-06 (PR #100)
- Scope:
  - File items via R2 (professor-owned, `owner_kind=professor`, per-professor usage).
  - Upload an image from the editor toolbar (inserted as Markdown).
  - Reference counting so a copied section shares the object.
- Accept: a student outside the class can't get a presigned URL (test); the per-professor usage line updates on the admin home.
- Deviations: MinIO locally and in production until R2 (G5/G6); the upload goes through course routes (sign, then confirm), not `POST /app/files`; students of every class of the course read the files until M2-T06 adds the release settings. Spec: `docs/specs/files.md`, `docs/specs/courses.md`.

✅ **M2-T05 Video embeds** · Depends: T03 — done 2026-11-06 (PR #100)
- Scope:
  - Video item from a URL (YouTube → youtube-nocookie, Vimeo, Google Drive), sandboxed iframe.
  - CSP `frame-src` allow-list from env; unknown hosts are rejected.
- Accept: CSP test; the embed plays inline on a phone viewport.
- Deviations: the providers are on/off per env (`VIDEO_PROVIDERS`) and the API stores the embed URL; the CSP test is `scripts/smoke.sh` (on the built images with `make stack-smoke`); playing inline on a phone is the 16:9 `aspect-video` frame, checked on the local stack. Spec: `docs/specs/courses.md`.

✅ **M2-T06 Class release settings** · Depends: T02, M1-T02 — done 2026-11-06 (PR #100)
- Scope:
  - Class Materials tab (professor): tree of course sections and chapters, each with "hidden / visible now / opens on <date>" (`class_section_release`; no row = hidden).
  - Server-side visibility query (chapter needs its parent).
  - Sweeper emits `content.released` on `class:{id}` when a scheduled date passes; immediate release emits it at once.
- Accept: release-evaluation tests including the parent rule and time zone; students never receive hidden items through any endpoint.
- Deviations: `content.hidden` too when a visible section is hidden; the course files' student read narrowed to released content now (M2-T04's deviation closed); the delete confirmation's class list (M2-T02) comes with this task. Spec: `docs/specs/materials.md`.

✅ **M2-T07 Student materials reader** · Depends: T06, T04, T05 — done 2026-11-06 (PR #100)
- Scope:
  - Student class page Materials: released sections and chapters as an expandable list → clean reader for pages; files open in the phone viewer; videos inline.
  - "Mark as done" at the end of each item (`item_progress`).
  - Live unlock on `content.released`.
- Accept: Playwright: professor releases → student sees it without a refresh → marks done.

✅ **M2-T08 Progress for the professor** · Depends: T07, M1-T20 — done 2026-11-06 (PR #101)
- Scope: per-item completion counts on the class Materials tab; per-student progress section on the student class details page.
- Accept: counts match `item_progress`; no N+1 (query count test).

✅ **M2-T09 Copy sections between courses** · Depends: T04 — done 2026-11-06 (PR #101)
- Scope:
  - Pick a source course (own courses) → select sections and chapters → deep copy into the target course.
  - Files are re-referenced (`ref_count`++); release settings are not copied (they belong to classes).
- Accept: the copy is independent (editing one does not change the other); file objects are shared, not duplicated.

🔄 **M2-T10 ★ M2 release (`pilot-v0.3`)** · Depends: all of M2 — journey, Lighthouse and release note done 2026-11-06 (PR #101), with M2-T10a (course edits pushed live, class page layout shift); the tag waits for the owner's production checks
- Scope: Playwright journey (release → read), Lighthouse on the reader, release note, tag.
- Accept: the M2 exit checklist passes.

### M3 — Quizzes + gradebook (`pilot-v1.0`)

**Goal:** auto-graded quizzes taken on phones under reliable timing, plus a /20 gradebook with categories, overrides, rattrapage and publication. Pilot-v1 is complete. The Apogee export is not part of M3 (owner, 2026-11-12).
**Entry:** `pilot-v0.3` tagged.
**Exit / demo checklist:**
- [ ] Bank with all 6 types (single, multiple, true/false, numeric ± tolerance, short text with fr/ar normalization, word-bag fill-in-the-blank).
- [ ] Quiz with window, 20 min limit, 2 attempts (best), shuffles on, sequential navigation.
- [ ] Students take it on phones (one question per screen, sticky timer, "Saved ✓"). One student switches device mid-quiz and continues. Another loses connection; answers queue and resend.
- [ ] The live panel shows progress. The professor extends one student past the window close. Auto-submit at the deadline for the others.
- [ ] Quiz imported into a class of another course (questions copied into that course's bank).
- [ ] Gradebook: quiz column auto (read-only, override with reason), typed paper-exam and oral columns, category averages, final /20, missing = 0 after the deadline, rattrapage column with best-of-two.
- [ ] Publish one assessment → students get one email and see the score, category averages and class stats (hidden < 5). Nothing is visible before publishing.
- [ ] Student export and deletion include quiz and grade data. 300-student autosave and auto-submit load test recorded.

✅ **M3-T01 Question bank + choice types** · Depends: M2-T01 — done locally 2026-11-10
- Scope:
  - `questions` per course (owner-RLS); course "Question bank" tab with a tag filter.
  - One form per question with a Markdown prompt (preview, images); types single, multiple (partial credit option), true/false.
- Accept: owner-RLS tests; choice IDs are stable (grading never uses positions).
- **Done locally 2026-11-10** (rule 11; goes up with the next deploy). Reviewed by a separate agent (nothing blocking; fixes applied). Spec `docs/specs/questions.md`. Deviations: the bank is a second tab of the course page and a question has its own form page; choices are plain text (the prompt is Markdown); `data` (what a student may see) and `answer_key` are separate columns; a prompt's images are course files and count as a use of them; grading of the choice types lives here (`questions.Grade`), M3-T09 applies it.

✅ **M3-T02 Numeric + short-text types** · Depends: T01 — done locally 2026-11-10
- Scope:
  - Numeric: exact or ± tolerance.
  - Short text: several accepted answers; normalization library ignoring case, accents, extra spaces, Arabic diacritics and letter variants (alef/hamza forms, ta marbuta/ha, alef maqsura/ya; tatweel removed).
- Accept: normalization table tests in fr and ar.
- **Done locally 2026-11-10** (rule 11). Reviewed by a separate agent (two blocking grading bugs fixed: `≠` compared equal to `=`; an exact number accepted near-misses when large). Spec `docs/specs/questions.md` (Normalization). Decisions: `œ`/`æ`/`ß` equal `oe`/`ae`/`ss`; punctuation closing an answer is ignored; two seats of one hamza (`مسؤول` / `مسئول`) stay two spellings (owner to confirm).

✅ **M3-T03 Word-bag fill-in-the-blank** · Depends: T01 — done locally 2026-11-10
- Scope:
  - Prompt with `[[blank]]` markers; correct word per blank plus distractors.
  - Student UI tap mode (phone) and drag (laptop); grading per blank with partial credit.
- Accept: grading tests; the tap flow is usable on a 360 px viewport.
- **Done locally 2026-11-10** (rule 11). Reviewed by a separate agent (blocking, fixed: the bag's time-ordered IDs gave the key away; blanks in highlighted code or after escaped brackets took the wrong number). Spec `docs/specs/questions.md` (Word bag). Deviations: a blank is written `[[word]]` and stored as a numbered marker; there is no student quiz screen before M3-T07, so the answer component (tap and drag) is delivered as the form's student preview and reused there. Drag was checked by hand in Chromium only (tap works everywhere).

✅ **M3-T04 Grade categories + class grading config** · Depends: M1-T02 — done locally 2026-11-11
- Scope:
  - `grade_categories` (name, weight, order) on the class Grades tab.
  - Class grading config: pass mark (10), final rounding rule, rattrapage rule (best-of-two / replace exam / capped at pass), `grade_release` manual|auto.
- Accept: weights validation (positive; normalized over counted items).
- **Done locally 2026-11-11** (rule 11). Reviewed by a separate agent (nothing blocking; should-fix applied). Spec `docs/specs/grading.md`. Decisions: weights are relative (share = weight / sum of the counted ones); the final grade is rounded to 0, 0.25 (default), 0.5 or 1, a half going up; pass is judged on the rounded final (owner to confirm before M3-T15). Known gap: an archived org is not shown as read-only on the page (server refuses).

✅ **M3-T05 Quiz builder** · Depends: T01–T04 — done locally 2026-11-11
- Scope:
  - Class Quizzes tab: create a quiz, hand-pick questions from the linked course's bank (tag filter), points per question.
  - Settings: window, time limit, attempts, scoring policy, navigation, shuffle questions and choices (default on), category; states draft → scheduled/open → closed.
  - Per-student extension entry before start (assumption, issue 9).
- Accept: a quiz can't open without questions; editing the bank after opening does not affect started attempts (guaranteed by T06).
- **Done locally 2026-11-11** (rule 11). Reviewed by a separate agent (blocking, fixed: worktree links committed; a quiz closed by hand could not be renamed). Spec `docs/specs/quizzes.md`. Decisions: the state that counts is derived from the window and the clock; once open, only the title, category and closing date change; a used question or category cannot be deleted; a class's course is fixed once it has a quiz (issue 18; released sections do not fix it yet). For M3-T06: take the quiz's row lock before the snapshot; refuse extensions of inactive members.

✅ **M3-T05a Retire questions** · Depends: T05 (owner, Round 103) — done locally 2026-11-11
- Scope:
  - A question can be retired instead of deleted: hidden from the bank and the quiz picker, kept by the quizzes that use it, restorable; a "Retirées" filter; retired questions do not count toward the bank's 2,000.
  - A refused delete (`question_in_use`) lists the quizzes using it (title, class); from a quiz not yet open, the question can be taken out and deleted.
- Accept: a question used by an opened quiz can be retired and restored, never deleted; a retired question is not offered to a quiz.
- **Done locally 2026-11-11** (rule 11). Spec `docs/specs/questions.md` (Retiring). A question can be taken out only of a quiz of the active institution (another institution's is named; switch to it).

✅ **M3-T06 Attempt engine** · Depends: T05 — done locally 2026-11-11
- Scope:
  - Start: read-only predicate, attempt count, window (plus the student's extension), snapshot of questions with the permutation into `attempt_questions`.
  - `deadline_at = min(start + limit, closes_at) + extension`.
  - `GET /app/attempts/{id}` returns state and server time; device fingerprint appended to `device_log`.
  - Lazy start is blocked while impersonating.
- Accept: deadline formula tests (late start, extension past close, no limit); resume returns the same order.
- **Done locally 2026-11-11** (rule 11). Spec `docs/specs/attempts.md`. Decisions: an attempt left in progress past its deadline is submitted as it stood when the next one starts (the sweeper of M3-T09 does it otherwise); the device fingerprint is a hash of the user agent and a client device id, never the IP.

✅ **M3-T04a Two-decimal rounding** · Depends: T04, T05 (owner, Round 103) — done locally 2026-11-11
- Scope: "rounding should be two decimals unless the professor decides on another rounding strategy for that quiz": a class's final grade and a quiz's score round to two decimals by default; 0.25, 0.5 or 1 stay the professor's choice (class Grades tab; quiz settings, locked once open).
- Accept: 9.875 is 9.88 by default and 10 at 0.25; a new quiz and a new class default to two decimals; an out-of-list rounding is refused.
- **Done locally 2026-11-11** (rule 11). Specs `docs/specs/grading.md`, `docs/specs/quizzes.md`. Migration 00051 (`assessments.score_rounding`; untouched class configs move from 0.25 to two decimals). M3-T09 applies the quiz's rounding.

✅ **M3-T07 Student quiz UI** · Depends: T06, T03 — done locally 2026-11-11
- Scope:
  - One question per screen, large targets, sticky timer synced to the server, Next/Previous, question map (hidden in sequential mode).
  - Renderers for all 6 types; submit confirmation.
  - Open quizzes listed on the class page.
- Accept: Playwright takes a quiz on a phone viewport in fr and ar; no layout shift.
- **Done locally 2026-11-11** (rule 11). Spec `docs/specs/attempts.md` (Student screens). Additions: `GET /app/me/classes/{id}/quizzes`; prompt images readable during the student's own attempt (migration 00052). Deviation: answers stay in `sessionStorage` and the confirmation's submit stays off until M3-T08 (save and submit). Reviewed by a separate agent (nothing blocking; should-fix applied). For M3-T08: sequential order is only kept by the browser (enforce it on save); the server's deadline is the authority (the timer may show about one round trip more).

✅ **M3-T08 Autosave over WS + resume + submit** · Depends: T07, M0-T19 — done locally 2026-11-12
- Scope:
  - `answer.save {question_id, rev, answer}` on `attempt:{id}`, acked with rev; stale revs ignored; writes after `deadline_at` rejected.
  - Offline queue in memory + `sessionStorage`, "Not saved yet" → "Saved ✓".
  - Resume on any device (device switch recorded); REST submit with the rev map check.
- Accept: protocol tests (out-of-order, duplicate, post-deadline); a reload during an outage loses nothing.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/attempts.md` (Saving answers and submitting). Migration 00053. Decisions: the message is `attempt.answer_save` (the server never lets a client name a topic, so no `attempt:{id}` subscription); sequential order enforced on save (`sequential_locked`); a submit past the deadline takes what is stored; an archived class still takes an attempt already started. Reviewed by a separate agent (blocking, fixed: a refused save blocked the submit; should-fix applied: one save in flight per question, a higher stored rev resent above, retries, ownership tests). M3-T09's sweeper submits attempts left open at their deadline.

✅ **M3-T09 Scoring + batched auto-submit + results** · Depends: T08 — done locally 2026-11-12
- Scope:
  - Scoring engine for all types; scoring policy across attempts.
  - Sweeper batch auto-submit at `deadline_at` (≤ 1 s precision) from the last saved revs; attempt result pushed.
  - Student sees the **score only** once published (no answers, no keys).
- Accept: 300 attempts expiring together are all submitted within 5 s (test); scoring table tests.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/attempts.md` (Scoring and results). Migration 00054. Decisions: an attempt's score is in points (its own total), the quiz result on 20 by policy then the quiz's rounding; "published" means `grade_release = auto` until M3-T16 adds manual publishing. Reviewed by a separate agent (nothing blocking; should-fix applied: the auto-submit's own sweeper slot, so `DB_MAX_CONNS` is now at least 7; a failing batch retried one by one; narrower live refresh; more tests).

✅ **M3-T10 Open-quiz badges** · Depends: T05, M1-T06 — done locally 2026-11-12
- Scope:
  - `quiz.opened` / `quiz.closed` events (IDs only), including scheduled openings emitted by the sweeper.
  - Student class list badges ("Quiz open · ends 18:00"); classes with something open sort to the top.
- Accept: the badge appears live when the window opens; it disappears at close.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/quizzes.md` (Open-quiz badges). Migration 00055. Decisions: the sweeper announces every 5 s (on the main sweeper; the auto-submit keeps its own); the badge's close is the student's own (extension included), and the list is read again at that time; the badge row is reserved on active class cards (no layout shift). Reviewed by a separate agent (blocking, fixed: a web test depending on the machine's time zone; should-fix applied: announcements re-checked at write time, no burst of old news at the migration, the class page lists a hand-closed quiz during an extension).

✅ **M3-T11 Live progress panel + on-the-spot extension** · Depends: T08 — done locally 2026-11-12
- Scope:
  - `assessment:{id}:staff` ephemeral channel: started, answered count, time left, submitted count per student.
  - Extend one student (writes the extension and recomputes `deadline_at`, may pass the close); audited.
- Accept: the panel matches the DB after a reconnect (REST refetch); an extension past the close lets the student continue (test).
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/attempts.md` (Live progress). No migration. Decisions: the channel carries each student's row (start, saves, submit, the sweeper's scoring, and the professor's moved deadlines and extensions), only after the commit; once the quiz is closed, only a longer extension for a student still answering (less would cut them off); the student's quiz screen follows a deadline change at once (`attempt.updated`). Reviewed by a separate agent (nothing blocking; should-fix applied: the professor's deadline changes and extensions reach the panel, rows merged only into their own quiz, an older attempt scored late no longer overwrites the current one, the sweeper's push carries the submit time, shortening an extension after the close refused, tests for each). Open risk: pushes are local to one API process (as attendance's).

✅ **M3-T12 Quiz import between classes** · Depends: T05 — done locally 2026-11-12
- Scope:
  - From the Quizzes tab, import quizzes from another own class: deep copy with dates cleared.
  - When the target class's course differs, questions are copied into the target course's bank tagged "copied from …".
- Accept: imported quizzes have no attempts or results; no duplicate questions within the same course.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/quizzes.md` (Quiz import). No migration. Decisions: both classes are the professor's, in the same institution; an imported quiz is a draft without dates or category; the same course keeps the same questions, another course gets copies named by their origin (`copied_from` is the first question of a chain, so a third course or a copy brought back never duplicates), shown in the bank as "Copiée de « cours »" instead of a tag (tags stop at 10); retired questions are left out and counted; the images of copied prompts are shared with the target course. Reviewed by a separate agent (nothing blocking; should-fix applied: duplicates through a chain of three courses, the dialog's class list looping on a failed page, a vanished quiz staying ticked). No e2e test.

✅ **M3-T13 Gradebook engine** · Depends: T09, T04 — done locally 2026-11-12
- Scope:
  - Server computation per class:
    - Quiz cells derived from attempts (policy), manual cells from `grades`, overrides applied.
    - Missing = 0 after the deadline, excused excluded.
    - Category averages weighted over counted items, final /20 exact, rounding by the class rule.
  - Computed on read, cached per request.
- Accept: a table-driven test suite covering every rule; one query plan per class (no N+1).
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/gradebook.md`. Migration `00056_grades.sql` (`grades`, `grade_overrides`; additive, org RLS). Backend only: `GET /app/classes/{id}/gradebook` (the class's owner); the routes that write grades and overrides come with M3-T14. Decisions: every cell is on 20; an empty quiz cell is pending until the close plus the student's extension and while an attempt of theirs is unfinished, then missing (0); an empty manual cell is missing only from the column's `closes_at` on (none: never; M3-T14 sets it); a category without a counted cell for a student is left out of that student's final; columns without a category are shown and do not count; an override is on 20 for a quiz and in the column's points for a manual column; nothing is cached across requests. Eight queries per read whatever the class's size (test: the same statements for an empty class and 500 × 60). Reviewed in a separate pass (nothing blocking). No e2e test (no screen yet).

✅ **M3-T14 Gradebook grid UI + manual columns + overrides** · Depends: T13 — done locally 2026-11-12
- Scope:
  - Students × assessments grouped by category, category average and final columns, sticky names, group filter, virtualized.
  - Keyboard entry (arrows, Enter); add a manual column (paper exam, oral…).
  - Quiz cells are read-only, with override + reason (marked in the cell, audited).
  - Markers for missing and below-pass.
- Accept: keyboard-only entry of 40 grades works; an override shows its marker and audit entry.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/gradebook.md` (Writes, Web). No migration (a manual column is an `assessments` row of kind `manual`). Decisions: the grid is the first block of the class's Notes tab; a manual cell is typed in the column's points, a quiz cell is read-only; an override (a value or an excusal, reason required) is open on any cell, and an overridden manual cell is no longer typed in; a manual column has an optional date from which its missing grades count 0; a manual column can be renamed, moved to another category, rescaled (not under a grade it holds) and deleted with its cells; the group filter is client side; every grade written is audited by IDs (no grade, no reason in the log), and the admin's audit page has a "Carnet de notes" filter. Reviewed in a separate pass (nothing blocking). For M3-T19: clear an override's reason on a student's deletion. Checked: backend and web suites, `make e2e-local` (`gradebook.spec.ts`; the browser check of the running app was done through it, the Chrome extension being unavailable).

✅ **M3-T15 Rattrapage column** · Depends: T14 — done locally 2026-11-12
- Scope: an extra manual column linked to the exam it replaces (`is_rattrapage`, `replaces_assessment_id`), editable for **every** student, combined by the class rule.
- Accept: tests for all three rules, including a student without a rattrapage grade.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/gradebook.md` (Rattrapage). Migration `00057_rattrapage.sql` (`assessments.replaces_assessment_id`; additive; the link is what makes a column a rattrapage, there is no separate `is_rattrapage`). Decisions (owner to confirm): a rattrapage replaces a manual column or a **closed** quiz, one per column, with no category and no date of its own, and the link never changes; an empty rattrapage cell is never a 0; a student with nothing counted at the exam (no grade yet, or excused) and a rattrapage grade gets the rattrapage alone (still capped under `capped_at_pass`); the exam is not deleted before its rattrapage. M3-T13 to M3-T15 were reviewed together by a separate agent (nothing blocking; six should-fix applied: a manual column no longer fixes the class's course link, the active row keeps its place in the DOM, a cell answer names its columns and a mismatch reads the gradebook again, a cell stays in the tab order after its column is deleted, a removed member's entry no longer holds a column's points, the counted grade is written `/20`). Left for M3-T19: clear an override's reason on a student's deletion. Known: in a full parallel `make e2e-local` run, `quiz-take.spec.ts`'s layout-shift measure sometimes passes its 0.01 limit (0.013 once) and passes alone; not from this task.

✅ **M3-T16 Publishing + grade email** · Depends: T14 — done locally 2026-11-12
- Scope:
  - Publish one assessment or "publish all" (`grade_publications`); auto mode publishes when an assessment is fully scored after it closes.
  - One email per student per publish action (no grade value; org on/off), sent through jobs.
  - `grade.published` on the `user:` topic.
- Accept: drafts are invisible to students on every endpoint (test); a bulk publish sends one email per student.
- **Done locally 2026-11-12** (rule 11). Spec `docs/specs/gradebook.md` (Publishing), `docs/specs/attempts.md` (Results). Migration `00058_grade_publications.sql` (`assessments.grades_published_at`, `grades_withheld`, `grade_publications`; additive, org RLS; the quizzes of `auto` classes already scored or closed are published silently). Decisions: every column is a draft until published, whatever the class's mode; `auto` publishes closed, fully scored quizzes through the sweeper (every 15 s), never a manual column; a publication can be withdrawn at any time, and a withdrawn quiz is not released again automatically (owner); on a published quiz the student sees their own result and the professor's override, never its reason (owner); the email names the class and its teacher, never a grade. Reviewed by a separate agent (nothing blocking; four should-fix applied: the migration no longer leaves old closed quizzes for the first automatic release to email about, the events are emitted last in the publish transaction, the dialog publishes the listed columns by id instead of the server's `all`, the draft test also covers the submit's answer and an override on a draft). Open risks: an address the mailer refuses fails the whole action; the release condition is written twice (`app_due_grade_publications`, `AutoReleaseQuizIDs`); a class switched from manual to auto has its closed quizzes published at the next run, without a warning in the settings; the draft test covers the quiz and attempt routes, the class list, class page and export were read, not tested. For M3-T17: a column and its rattrapage are published separately. Checked: lint, backend and web suites, `gradebook`, `quiz-take` and `quiz-badges` e2e specs locally.

**M3-T17 Student Grades tab + stats** · Depends: T16, M1-T20
- Scope:
  - Grades tab per class: published grades by category, average /20 once the final is published, class stats next to each grade (average, median, distribution; hidden < 5).
  - The grades and attempts section of the professor's student details page (scores, attempt times, device-switch log).
- Accept: stats never expose another student's identity; the hidden-below-5 test passes.
- **Done locally 2026-11-13** (rule 11). Spec `docs/specs/gradebook.md` (Student grades), `docs/specs/class-members.md`. No migration. Decisions: one engine (the professor's gradebook reduced to the student's line); published columns only; a category's average and the final only once every column behind them is published; the class's numbers are a count, mean, median (two decimals) and four buckets, null under 5 counted grades, never a minimum, a maximum, a name or an id. Reviewed by a separate agent (nothing blocking; one should-fix applied: the mean and median are rounded to two decimals). Open risks, for the owner: two reads around one more grade still give about that grade away; a missing cell (a 0) counts toward the five; a draft column added to a category, a rattrapage included, takes the average and the final back from every student until published; each student read computes the class's whole gradebook (a publication to a large class: for M3-T20's load test). Checked: lint, backend and web suites, `gradebook` and `students` e2e specs locally.

**M3-T22 Gradebook export (CSV)** (Round 104, decided under the owner's delegation) · Depends: T13, T14
- Scope: `GET /app/classes/{id}/gradebook/export` (the class's owner): one CSV of the gradebook as the professor sees it (students, every column with its grades on 20 and in points, category averages, the final), drafts included and marked; UTF-8 with a BOM, formulas neutralized; audited `gradebook.exported`. A button on the gradebook; the purge email names it.
- Accept: the CSV equals the grid (the engine's numbers), another professor's class `404`, a student `403`, audited.
- **Done locally 2026-11-13** (rule 11). Spec `docs/specs/gradebook.md` (Export). Reviewed by a separate agent (nothing blocking; four should-fix applied: a rattrapage shown as in the grid, confirmed institutional IDs only, a decimal comma (the attendance export's rate too), a cut class flagged). Open: `0 (Absent)` is text in a spreadsheet's sums; an all-digit ID may be reformatted by Excel; (the file name, once the same for every class, now carries the class, semester, year and export date and time: EXPORT-NAMES, 2026-11-22).
- **M3-T22a, owner (Round 104): "use excel file and comma for decimals".** The export is Excel by default (number cells, shown with a comma in French), CSV on request with decimal commas; the XLSX writer moved to `internal/xlsx` (number cells added) and the attendance export uses it. Checked: the export tests (CSV lines and the Excel sheet), a real export of the dev class "1A Génie logiciel — Bases de données" (313 rows, the test students' scores as number cells).

**M3-T23 Class stats: five graded cells** (Round 104) · Depends: T17
- Scope: a column's class numbers show only once at least five cells are graded (missing zeros still count in the mean, median and buckets then).
- Accept: one graded student and four missing see no numbers; five graded and one missing see numbers over six cells.
- **Done locally 2026-11-13** (rule 11). `TestStatsGradedThreshold` (one graded and four missing, four and three: nothing; five and one: numbers over six); `TestMyGrades` adapted. Self-check (a one-line rule in the reduction, privacy-tightening only).

**M3-T18 Apogee CSV export**: removed from M3 by the owner (2026-11-12) and dropped from the plan (plan revision 2026-11-13, Round 106). Not built; the task numbers after it are kept. The Apogee/CNE ID on student profiles and the roster matching stay.

**M3-T19 Data rights, deactivation, purge, audit review** (M3-T06: clear attempts' `device_log` on a student's deletion) · Depends: T17, M1-T23
- Split before starting (rule 2: four concerns, each deployable alone): **T19a** export and deletion extended to attempts and grades; **T19b** deactivating a professor closes open quiz windows; **T19c** the purge of archived classes at `purge_at` (the owner's export prompt, their files); **T19e** unreferenced files (split from T19c: a separate concern); **T19d** the audit coverage review.
- **T19a done locally 2026-11-13** (rule 11). Spec `docs/specs/data-rights.md` (Quizzes and grades). Migration `00059_student_deletion_quizzes.sql` (`app_purge_student` replaced, same signature; additive). Decisions: the export gains attempts, answers and grades, a score, grade or override only once its column is published, never an override's reason; the purge keeps attempts, answers, scores, grades and overrides with the former member, clears the device logs and replaces the overrides' reasons with `-`. Reviewed by a separate agent (one blocking: a flaky assertion matching a timestamp, fixed; applied: the gradebook's records compared before and after, exact CSV cells). Open, for the owner: per-attempt scores in the export; the answers are kept (free text included). Checked: lint, backend and web suites locally.
- **T19b done locally 2026-11-13** (rule 11). Spec `docs/specs/quizzes.md` (A deactivated professor). Migration `00060_inactive_owner_quizzes.sql` (a definer, ids only; additive). Decisions: a sweeper task (every 5 s) closes each open quiz of an inactive owner exactly as a close by hand (shared `closeNow`), so the attempts end and are submitted by `attempts.submit_due`; a student's extension is kept (assistant's choice: usually an accommodation; say so if a deactivation should cut it); reactivation reopens nothing. Reviewed by a separate agent (nothing blocking; two should-fix applied: the audit row carries the org, the extension decided, documented and tested). Open: a quiz opening while its owner is inactive is live up to 5 s; a membership disabled in one org does not trigger it. Checked: lint, backend suite locally.
- **T19c done locally 2026-11-13** (rule 11). Spec `docs/specs/classes.md` (Purge). Migration `00061_class_purge.sql` (`classes.purge_notice_at`, three definers; additive). Decisions: the owner's export prompt is an email 30 days before the purge, and the purge never comes sooner than 30 days after this archiving's prompt; one transaction deletes the class and all of it, and queues a `files.delete_object` job per object it held; the course, the bank and the students' accounts stay. Reviewed by a separate agent (one blocking applied: the email's link used the org's slug where the workspace takes its id; should-fix applied: the email gives the real purge day, a notice of an earlier archiving does not count, the function reports the purge itself, more of the class's tables seeded in the test). Open: listed in the spec. Checked: lint, backend suite locally (MinIO).
- **T19e done locally 2026-11-13** (rule 11). Spec `docs/specs/files.md` (Unreferenced org files). Migration `00062_unreferenced_files.sql` (two definers, four indexes on file references; additive). Decisions: an org file nothing points to is deleted after 24 h with its object; course files keep their own cleanup. Reviewed by a separate agent (nothing blocking; applied: a test that the foreign keys to `files` are the six checked, the re-check and a feedback screenshot tested, the count after commit, stop at shutdown). Open: in the spec. Checked: lint, backend suite locally (MinIO).
- **T19d done locally 2026-11-13** (rule 11). Checklist `docs/specs/audit.md`, signed off by a separate reviewer (two rounds: wrong test citations and unasserted actions fixed). Added: the private member note audited (`class.member_note_set`/`_cleared`), a scheduled material release audited when it happens, `gradebook.auto_published`, `student.deletion_cancelled` and `student.signed_up` written in their org, assertions for `class.joined`, `attendance.justification_rejected`, `quiz.item_removed`, `semester.deleted`, `class.material_release`; the admin's audit filter gains the quiz, student and file families. Noted: `TestStudentSignupVerifyLogin`'s 5 ms timing check fails without `-race` (pre-existing; CI and `make backend-test` use `-race`). Checked: lint, backend and web suites locally.
- Scope:
  - Export and deletion extended to attempts and grades (anonymized, stats unchanged).
  - Deactivating a professor closes open quiz windows (attempts auto-submit).
  - Retention job purges archived classes at `purge_at` (after the owner's export prompt) and unreferenced R2 files.
  - A class's definitive deletion (the purge) deletes its files from the bucket: justifications, roster imports and any other file tied to it, through the `files.delete_object` job. An org's definitive deletion, if one is ever built, deletes all its files. Archiving deletes nothing (owner, Round 102).
  - Audit coverage review against the 2.9 list.
- Accept: deletion test across all tables; purge test, including the class's files gone from the bucket; the audit checklist is signed off by the reviewer.

**M3-T20 Quiz load test + exam-day notes** · Depends: T09, T11
- Scope:
  - `scripts/loadtest/quiz`: 300 students autosaving every 10 s for 20 min with a shared deadline; measure, fix, record.
  - `docs/ops/exam-day.md`: what to do if the server fails mid-exam (paper fallback, window extension, restore). Documented only; the risk is accepted.
- Accept: no lost answers, auto-submit complete within 5 s, results recorded.
- **Done locally 2026-11-13** (rule 11). `scripts/loadtest/quiz` (`make loadtest-quiz`; `-class` runs it in an existing class), `docs/ops/exam-day.md`, results `docs/perf/quiz.md`. 300 students × 20 min on the dev server: 35,454 saves, 0 errors, 0 lost answers, save p95 19 ms, every attempt submitted at its deadline and scored. Deviation: the time to score 300 attempts at the deadline was not measured in a 20-minute run (the tool's first version could not time it with an extended student; the owner stopped the isolated rerun); 30 students: 0.17 s; M3-T09's test: 300 in about 1 s. The owner's report of a frozen countdown on the live panel was fixed on its own (merged before). Self-check of the acceptance list (tooling and docs; no reviewer, rule 1).

**M3-T21 ★ M3 release (`pilot-v1.0`)** · Depends: all of M3
- Scope: admin home quiz counters, full Playwright suite, Lighthouse report, release note, tag.
- Accept: the M3 exit checklist passes; the pilot is ready for quizzes.
- **Done 2026-11-13**, deployed with PR #104. Admin home quiz counters (migration 00063, `docs/specs/admin-home.md`), the full Playwright suite locally (22 passed), Lighthouse on the quiz screen (`docs/perf/quiz.md`: 81–82 mobile, 99 desktop), release note `docs/releases/pilot-v1.0.md` with the exit checklist (auto items checked; owner items on production). The `pilot-v1.0` tag waits for the owner's checks, as for `pilot-v0.3`. Self-check of the acceptance list (no reviewer: the counters are a numbers-only definer like M1-T26's, the rest is docs).

---

## 4b. Post-pilot milestones (coarse; each is detailed in `M<n>.md` before starting)

**Entry for each:** previous release tagged, pilot feedback reviewed with the owner, priority order reconfirmed, detailed task specs approved. **Exit:** a demo checklist written in the detailed plan, with a Playwright journey and a release note.

### M4 — Labs (`v1.1`)
**Goal:** live labs tied to a session and normal labs with optional dates (design from Rounds 46–48).
| ID | Task | One-line scope |
|---|---|---|
| M4-T01 | Lab model + authoring ✅ | `labs` (live/normal; the CHECK ties live labs to a session), exercises written in Markdown or as an attached file, lab files |
| M4-T02 | Normal labs + submissions ✅ | Open/due dates optional; text + image submissions (client-side resize) with revision history; edit until close |
| M4-T03 | Live labs ✅ | Tied to a session; only checked-in or present students may submit; release exercises one by one; closes with the session |
| M4-T04 | `lab:{id}` channel + progress grid ✅ | Ephemeral channel; students × exercises grid filling live; a cell opens the submission and its revisions |
| M4-T05 | Quick feedback ✅ | OK / to redo + short comment, seen live by the student |
| M4-T06 | Per-student reopen ✅ | `lab_extensions` for excused or missed students |
| M4-T07 | Lab grade → gradebook ✅ | Optional /20 per lab in a category (e.g. TP) |
| M4-T08 | Import labs between classes ✅ | Deep copy with dates cleared |
| M4-T09 ★ | Release `v1.1` | Badges "Live lab", load check, tag |

### M5 — Open answers + rubrics (`v1.2`)
| ID | Task | One-line scope |
|---|---|---|
| M5-T01 | Essay + code question types | Answered in the editor; code highlighted, never executed |
| M5-T02 | File-submission assignments | Assessment kind with R2 uploads and a due date |
| M5-T03 | Rubrics | Reusable criteria × level descriptors, owned by the professor |
| M5-T04 | Speed grading | One-page grader: next/previous student, rubric click, override, comment |
| M5-T05 | Student feedback view | Total + feedback; per-criterion detail as a per-assessment toggle |
| M5-T06 | Quiz review modes | Optional per-quiz review beyond score-only |
| M5-T07 ★ | Release `v1.2` | — |

### M6 — Teaching assistants (`v1.3`) — dropped
Dropped by the owner in the plan revision of 2026-11-13 (Round 106): no TA role, no per-TA permissions, no validation of TA grades. Was: M6-T01 TA role + invite to class · M6-T02 per-TA toggles · M6-T03 optional professor validation of TA grades · M6-T04 release. The number is kept; `v1.3` is not used.

### ✅ M7 — Notifications, calendar, alerts (`v1.4`)
M7-T01 notification center (bell, unread, preferences) · M7-T02 announcements per class ✅ (local) · ~~M7-T03 PWA install~~ dropped · ~~M7-T04 web push~~ dropped (owner, 2026-11-13) · M7-T05 calendar view + per-user iCal feed ✅ (local; T05a view, T05b feed) · M7-T06 weekly timetable generating planned sessions ✅ (local; T06a server, T06b screens) · M7-T07 absence threshold alerts (student + professor) ✅ (local; T07a server, T07b screens) · M7-T09 the org's time zone everywhere in the web (owner, 2026-11-15) ✅ · M7-T08 ★ release ✅ (T08a data rights, T08b journey + checks + note; tag `v1.4` set 2026-11-17)
Notifications reach users through the in-app bell and email only (no PWA, no web push). Detailed plan and decisions: `docs/plans/M7.md` (2026-11-15).

### M8 — Class chat (`v1.5`)
M8-T01 group channel + messages over WS (client_id dedupe) ✅ (local) · M8-T02 professor↔student DMs ✅ (local) · M8-T03 attachments via R2 ✅ (local) · M8-T04 moderation: delete with tombstone, mute, report, chat off per class ✅ (local) · M8-T05 unread counts, typing, presence (ephemeral) ✅ (local) · M8-T07 web fixes: dialogs, focus, form errors ✅ (local) · M8-T08 web fixes: control sizing, fonts, images ✅ (local) · M8-T09 Trusted Types + security headers ✅ (local) (T07–T09 from the modern-web-guidance audit, owner 2026-11-18) · M8-T06 ★ release ✅
Detailed plan and decisions: `docs/plans/M8.md` (2026-11-17): one class channel and one DM per student, both switched off by default; ids-only events, bodies fetched over REST; no chat emails.

### M9 — AI assist, BYOK (`v1.6`) — plan `docs/plans/M9.md` (2026-11-19)
M9-T01 key storage (AES-GCM, AAD bound to owner, `key_version`, last-4 only) per professor + org default; the org default key serves a class only when an admin turns it on for that class (off by default; owner, 2026-11-19), a professor's own key needs no switch; also: stop reading the old `kourassa_session` cookie name (`legacyCookieRollout = false`, from M8-T09) · M9-T02 OpenAI-compatible adapter (OpenAI/ChatGPT), with an SSRF guard (block private IPs, pin the resolved address) · M9-T03 native adapters for Anthropic (Claude) and Google Gemini — required (owner, 2026-11-18): all three providers ship in v1.6 · M9-T04 question generation into the bank (professor reviews) · M9-T05 grading suggestions clamped to rubric levels, never auto-published for essay/code, pseudonymized prompts · M9-T06 caps + usage/cost visibility · M9-T07 per-class AI language + student disclosure, optional: a switch in the class settings, on by default, the professor's choice (owner, 2026-11-18) · M9-T08 ★ release

### M10 — Assessment depth + sharing (`v1.7`) — plan `docs/plans/M10.md` (2026-11-19)
M10-T01 question pools (pick N) · M10-T02 matching + ordering types · M10-T03 cloze type · M10-T04 course/bank sharing with named professors (read/copy/edit) · M10-T05 drop-lowest per category (if wanted) · M10-T06 progress-prerequisite release ("opens after item X is done", moved from the pilot in Round 66) · M10-T07 admin merge of duplicate student accounts (same org; preview; refuse when both have records in the same session/assessment; re-point memberships, records and marks; audited; moved from the pilot in Round 67) · M10-T08 ★ release

### M11 — Engagement + early warning (`v1.8`)
M11-T01 points with professor-defined rules (optional per class) · M11-T02 badges + leaderboard · M11-T03 transparent at-risk flags (attendance, missed deadlines, grade trend; rules, no ML) · M11-T04 ★ release

### M12 — Projects / internships (`v2.0`)
M12-T01 project model + supervisor/student links · M12-T02 goals and milestones with deadlines · M12-T03 meetings with agenda and minutes · M12-T04 versioned report submissions · M12-T05 feedback on versions · M12-T06 project messaging (reuses chat) · M12-T07 ★ release

### M13 — PhD supervision (`v2.1`)
M13-T01 PhD record + minimal co-supervisor (view + comment) · M13-T02 thesis stages · M13-T03 yearly progress reports · M13-T04 publications and conferences · M13-T05 timeline/history view · M13-T06 ★ release

**Backlog (no milestone yet):** billing and public signup, QTI import/export, LTI 1.3, xAPI, plagiarism check, peer review, outside-platform activity tracking, institution SSO.

---

## 5. Gate and prerequisites (owner actions; the assistant never sees values)

### Housekeeping (before M0-T01)
| # | Action |
|---|---|
| H1 🔄 git-ignored 2026-10-29 (files still in the folder; move + rotate pending) | Move `github_token.txt` and `r2_secret.txt` **out of the project folder** before `git init` (git-ignoring them is the weaker fallback). These secrets have been sitting in plain files, so consider rotating the GitHub token and the R2 key once they are moved. |
| H2 ✅ done 2026-10-29 | Reconcile `PLAN.md`, `P0.md` and `STATUS.md` with this roadmap (task IDs, MinIO leftovers, "summary v0.5" reference). |

### Credentials checklist (updated for R2)

**Status (Round 69):** G2, G3 and G9 are done on CapRover server **captain-3.duckdns.org**; the app is served at **https://kourassa-web.captain-3.duckdns.org** until a domain is bought (CapRover refuses custom subdomains of its own root domain). R2, SMTP and Google values are `CHANGE_ME` placeholders in the `kourassa-api` env. Live status is in `STATUS.md`.
| # | Item | What to create | Secret goes to | First needed by |
|---|---|---|---|---|
| G1 ✅ done 2026-10-29 (`main` protected, `ci-ok` required) | GitHub | Private repo, Actions on, branch protection on `main` (required checks), GHCR private | — | M0-T01 |
| G2 ✅ done 2026-10-29 (Round 69) | GitHub Actions secrets | `CAPROVER_URL`, `CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`; variable `PUBLIC_BASE_URL` (GHCR uses `GITHUB_TOKEN`) | GitHub secrets | M0-T02 |
| G3 ✅ done 2026-10-29 (captain-3; Round 69) | CapRover | TLS-reachable server, **2 GB RAM** (owner decision, Round 67; reviewers recommend 4 GB, see accepted risk 9), apps `kourassa-api`, `kourassa-web`, `kourassa-db` (Postgres 17 + volume), WebSocket support on, app tokens. **No MinIO app** (exception, Round 77: `kourassa-minio` serves files until G6). | Tokens → G2; runtime env in CapRover | M0-T02 |
| G4 | Domain + DNS | `.ma` or `.app` domain, A/CNAME to CapRover, HTTPS | — | M0-T09 (live mail), M0-T15, M1 entry |
| G5 | R2 backup bucket | Bucket + token scoped to it, 30-day lifecycle | CapRover env `BACKUP_S3_*` (+ backup encryption key) | M0-T22 |
| G6 (interim: CapRover MinIO, Round 77) | R2 files bucket | `kourassa-files` + scoped token + CORS PUT/GET from the app origin | CapRover env `S3_ENDPOINT/BUCKET/ACCESS_KEY_ID/SECRET_ACCESS_KEY` | M0-T21 |
| G7 | SMTP | Host/port/user/password, sender on the domain, SPF/DKIM/DMARC | CapRover env `SMTP_*`, `MAILER=smtp` | M0-T09 live check, M1 entry |
| G8 | Google OAuth | Personal GCP project, production consent screen (openid/email/profile), web client with redirect `https://<domain>/app/auth/google/callback` | CapRover env `GOOGLE_CLIENT_ID/SECRET` | M0-T15 |
| G9 ✅ done 2026-10-29 (Round 69) | Seed admin | `SEED_ADMIN_EMAIL`, strong `SEED_ADMIN_PASSWORD`; remove the password after first login | CapRover env | M0-T04 |
| G10 ✅ done 2026-10-29 (Go 1.27.3, Node 25 local / 22 CI) | Local tooling | Go 1.26, Node 22, Docker, `gh` | local | M0-T01 |
| G11 | Uptime monitor | Free external monitor on `https://<domain>/healthz` alerting the owner | monitor account | M0-T24 |

Other runtime env (names only): `DATABASE_URL`, `SESSION_TTL`, `ADMIN_SESSION_TTL`, `SESSION_SECRET`/cookie settings, `PUBLIC_BASE_URL`, `UPLOAD_MAX_BYTES`, `UPLOAD_TYPES`, `EMBED_FRAME_SRC`, `QR_STEP_SECONDS`, rate-limit variables. All of them are listed in `.env.example`.

### Before the first real class (M1 checkpoint)
- G4, G7 and G8 are live, and a test mail has been delivered to a university inbox.
- The check-in load test (M1-T15) has been run and recorded.
- The owner has reviewed the Arabic copy for student-facing screens.

---

## 6. Accepted risks and open items

### Accepted-risk register (owner decisions against reviewer advice)
| # | Risk | Source | Cheap mitigation still available |
|---|---|---|---|
| 1 | Summative exams on one small VPS, with no deploy freeze, no pre-exam backup and no runbook | R28, R30 | Deploy freeze during quiz windows, manual backup before an exam, `exam-day.md` (M3-T20 writes it) |
| 2 | No consent text, no CNDP declaration, no written institutional approval; student files hosted by Cloudflare outside Morocco; 2 institutions | R29, R30, R37 | Short privacy notice at signup; CNDP declaration |
| 3 | ~~MinIO footprint~~ **resolved** (R2) | R37 | — |
| 4 | Pilot wider than recommended (5–8 professors, 2 institutions) | R29 | Start with the owner's own classes for 2 weeks |
| 5 | Owner alone on support, best effort | R31 | Published support hours |
| 6 | No success metrics and no go/stop date | R32 | 3 numbers + a date |
| 7 | Self-run SMTP deliverability to university inboxes | R33 | Swap in a transactional provider (the mailer is pluggable) |
| 8 | Uptime ping only, no error alerting; files and backups with one provider (R2), app files not copied elsewhere | R37 | Error-log digest email; R2 object versioning or an occasional off-provider copy |
| 9 | VPS stays at 2 GB RAM although reviewers say Postgres + backend + nginx + CapRover do not fit with headroom for 300 simultaneous check-ins and quiz deadlines | R67 | Resize to 4 GB before the first real class or first quiz; the M1 and M3 load tests on the real server decide |
| 10 | Students upload health documents (justifications) with no consent text, stored on Cloudflare R2 | R67 | Short notice on the upload screen; delete justification files at class purge |

Items 1–2 carry the legal and reputational weight.

**Schedule risk (updated Round 84):** the tzdata embedded in Go 1.27 has Casablanca on permanent UTC+0 since 2026-09-20, so no Ramadan shift is expected in 2027. Keep rebuilding with current Go/tzdata (Morocco may change its clock again); the M1-T10 and M3-T06 tests use the last recorded shift (2026-03-22). Browsers with older ICU data still show +01 after 2026-09-20 until they update: the server's times are the reference.

### Open items
- Domain name (blocks M0-T15 and the M1 entry).
- Arabic font final pick (decided in M0-T07).
- Pilot start date, success metrics, end date.
- Owner review of the Arabic copy (before each release).
- The decisions listed in section 8.

---

## 7. Traceability appendix (decision → Interaction Log round)

| Decision | Round(s) |
|---|---|
| Name Kourassa; branding as a wordmark | 8, 34 |
| Stack identical to smsgate; Postgres only | 2b, 2d |
| Priorities: speed, footprint, snappy UI; perf targets are goals, not gates | 2c, 13b, 14 |
| WebSocket-first, event-driven | 10b |
| fr + ar (RTL); dark mode | 1, 12 |
| smsgate look and palette (violet-indigo), many small snappy animations, animations by Tailwind only | 73 (replaces the teal/blue look of 12) |
| Arabic font: self-hosted subset, pick at M0 | 14, 33 |
| Platform admin creates orgs and invites professors; no org admin | 3, 10 |
| Professors global, students per org; login routing by identity + picker | 16, 17 |
| `org_id` + composite FKs + RLS backstop | 28 (reverses 16) |
| Courses professor-owned (no org_id), owner RLS | 55 |
| Student auth Google-first, email+password alternative; professors by invite + password/Google | 7, 8 |
| No email-domain restriction | 8 |
| Email verification before joining; 6-digit code | 38 |
| Institutional email: matching/contact only, never login | 39, 40 |
| Sessions 7 days, sliding; sign out other devices | 38 |
| Join by link/code + approval; roster match by institutional ID; no auto-link before verification | 2, 30 |
| Bulk approve + per-class auto-approve (everyone with the code) | 49, 50 |
| Groups cours/TD/TP from roster + bulk moves; students never choose | 6, 50 |
| Roster CSV/XLSX with mapping | 9, 50 |
| Org settings (name, logo, tz, years/semesters, language, upload limits) | 23, 43 |
| Admin home contents | 43 |
| Deactivation → classes read-only; invites 7 days resendable; admin reads only via impersonation; feedback form | 44 |
| Feedback form professors only | 63 |
| Read-only impersonation: reason, audit, banner, hard write block | 19, 27b, 44 |
| Admin may merge duplicate students (same org) | 11, 30 |
| Org switcher for two-org professors | 41 |
| QR: HMAC rotating 20 s + 1-step grace, roster gate, advisory flags, deep-link URL | 16, 27b, 63 |
| Typed short code + manual marking for students who can't scan | 37 |
| Start now + planned sessions; manual or automatic close; explicit absent rows | 40, 41, 42 |
| Start now default 2 h | 62 |
| Late window, corrections with reason, excused with justification | 12 |
| Absence threshold alerts deferred to v1.1 | 38 |
| Projector: QR + code + count + names ticker; `projector_show_names` default on | 49, 64 |
| Phone as remote for the live roster | 49 |
| Participation +/− marks, professor-only, not linked to grades | 42b, 43 |
| Attendance tab: sessions list + grid; stats, exports, printable sheet, trend | 21, 51 |
| Class page Overview + tabs | 49 |
| Student class details page incl. private note | 50 |
| Archived class read-only until 1-year purge | 10, 39 |
| Course = syllabus + sections/chapters + materials + question bank; live link to classes | 52–55 |
| Release per section and chapter per class; hidden by default | 54, 55 |
| Sections copy between courses; quizzes/labs import between classes; cross-course quiz copies questions | 53, 54 |
| No Apogee module code anywhere (owner: "do not handle apogee module") | 66 |
| Markdown editor with live preview | 39 |
| Video embeds only; uploads documents/images/archives with env limits | 23, 24 |
| R2 for files and backups (two buckets); MinIO local dev only | 37 |
| Per-professor storage usage line | 64 |
| Pilot question types incl. word bag; essay/code in v1.1 | 57, 58 |
| Hand-picked quizzes; pools v1.1 | 57 |
| Numeric tolerance; short-text fr/ar normalization | 18, 57 |
| Shuffle questions and choices on by default, fixed in the snapshot | 39 |
| Window, time limit, attempts + policy, extension, navigation | 12 |
| Question snapshot per attempt; batched auto-submit | 27b, 30 |
| Deadline formula with extension after the window cap | 58 |
| Resume on any device; device switch logged | 17, 42 |
| Live quiz progress panel + extend on the spot | 57 |
| Score-only review for students | 37 |
| Gradebook grid: students × assessments by category; auto cells read-only with logged override; typed manual columns | 56 |
| No grade import; typed entry only | 41, 42 |
| /20, pass 10; weighted categories; rattrapage rule configurable (best-of-two default) | 7, 8 |
| Rattrapage as an extra column for every student | 56, 63 |
| Missing = 0 after the deadline; exact storage, 2-decimal display, rounding rule | 20 |
| Draft until published; manual/auto release per class; class stats (hidden < 5) | 20, 21, 56, 61 |
| One grade email per publish, no value | 40 |
| Grades advisory; Apogee-format CSV export | 30 |
| Student self-service export/deletion, 7-day cancellable grace, anonymization | 40, 63 |
| Student phone UX: Classes · Grades · Me, badges, check-in confirmation, one question per screen, reader, offline banner | 59–61 |
| `data-testid` on every element | 45 |
| Seq/replay only for class/user; ephemeral session/attempt; one NOTIFY per transaction | 29 |
| Events: IDs only, 7-day replay; audit IDs only, not pruned | 17, 27b |
| UTC storage, org time zone display, embedded tzdata | 23, 27b |
| CapRover deploy; GitHub Actions → GHCR; auto-deploy on merge | 23, 35 |
| CI/CD from day 1; small deployable tasks; ★ releases | 35 |
| No AI attribution in commits; secrets never handled by the assistant | 3, 35 |
| Uptime ping only | 37 |
| Own SMTP; personal Google Cloud project | 33 |
| Landing page for professors and students + contact form | 12, 34 |
| No PWA in the pilot | 38 |
| Pilot scope cut; TAs, chat, push, AI, announcements, calendar → v1.1 | 28, 31, 32 |
| Sharing between professors → v1.1 | 41 |
| Labs: live (session-bound) and normal; design | 46–48 |
| AI BYOK design (adapters, key encryption, suggestions only) | 5, 11, 19, 27b |
| Projects / PhD module contents; PhD co-supervisor minimal | 13, 14 |
| Accepted-risk register | 30, 31, 32, 33, 37 |

---

## 8. Issues found (for owner decision)

Each item gives the problem and a recommendation. Items marked "adopted" are already applied in this roadmap because they are sequencing or engineering choices, not product decisions. Revert any of them if you disagree.

1. **The QR deep link can expire during login.** A token lives at most ~40 s (20 s step + 1 grace), but with 7-day sessions some students will hit the login or Google screen first and lose the token. **Recommendation (assumption in M1-T11):** validate the token on arrival and issue a signed, 3-minute check-in ticket bound to the session. It is redeemed after login with the normal roster gate. Security stays the same, because relaying a QR over WhatsApp is already possible either way. **Decided (Round 66):** 3-minute signed check-in ticket, as recommended.
2. **Section 14 builds UI before the design system and i18n** (T0.7 admin screens before T0.8 tokens/RTL), which forces rework. **Adopted:** tokens, kit and i18n (M0-T06/T07) come before any screen.
3. **Classes need a course, but courses were in P2.** Round 52 made `course_id` required on classes. **Adopted:** a course shell (title, description, language) is M1-T01, and syllabus and materials stay in M2.
4. **Section 14 puts student auth (T1.5) after the join flow (T1.3)**, which cannot work. **Adopted:** student auth is M1-T04, before the join flow (M1-T05). The landing page and feedback form moved from M0 to the end of M1 so that M0 reaches the pilot sooner. The landing page is useful when real users arrive, and the feedback form only when professors use the app.
5. **Release modes are unclear.** Round 4 and section 13 include "progress prerequisite" and close dates. Rounds 54–55 describe only "when it appears", hidden by default. **Recommendation:** pilot = hidden / visible now / opens on a date, with no close date. The progress prerequisite is M2-T10, a cut candidate that moves to v1.1 unless you want it in the pilot. **Decided (Round 66):** hidden / visible now / opens on a date; the progress prerequisite moves to M10 (v1.7).
6. **The module code sits on the professor-owned course, but Apogee module codes are institution-specific.** One course can feed classes in both institutions (Round 55). **Recommendation:** add an optional `apogee_module_code` on the class, defaulting from the course, and use it in the export. **Decided (Round 66):** no Apogee module code anywhere (removed from courses and the export).
7. **Same email as professor and student.** Professors are global and students are per org, so one email can hold a professor account and one or more student accounts. Login by email is then ambiguous. **Recommendation:** when an email resolves to more than one account, show an account picker after authentication. The same applies to Google. Do not forbid it, since some professors also study (PhD).
8. **Accepting an invite with Google.** The plan does not say whether the Google email must equal the invited email. **Recommendation (assumption in M0-T15):** require the same email in the pilot. A mismatch shows "use the invited address or set a password".
9. **Extensions and the start window.** Round 58 lets an extension pass the window close, but it does not say whether a student with an accommodation may *start* after the close, or whether extensions can be set before the quiz starts. **Recommendation (assumption in M3-T05/T06):** a per-student extension record (`assessment_extensions`) can be set before or during the quiz. It extends both the latest start time (`closes_at + extension`) and the deadline formula.
10. **Platform-admin session TTL.** "7 days for everyone" (Round 38) also covers the account that can impersonate. **Recommendation:** an env `ADMIN_SESSION_TTL=12h`, plus re-authentication before starting an impersonation. **Decided (Round 66):** admin sessions 12 h + re-authentication before impersonating.
11. **Admin merge of duplicate students** (Rounds 11 and 30) was never placed in a task, and Round 44 narrowed admin data access. **Recommendation:** keep it as a narrow tool (M1-T24) or defer it to v1.1 and handle rare cases by hand. Decide before M1-T24. It is a cut candidate. **Decided (Round 67):** deferred; moved to M10-T07.
12. **Student justification upload** is in section 13 and section 14 (T1.8) but missing from summary v0.6. **Recommendation:** keep professor-side "excused with reason" (M1-T17) as core and student upload (M1-T21) as a cut candidate. **Decided (Round 67):** student upload + professor approval stays in the pilot (M1-T21); see accepted risk 10.
13. **Data-rights timing.** Self-service export and deletion were scheduled in P3, but real student data exists from the M1 release. **Adopted:** shipped in M1-T23 for attendance data and extended in M3-T19.
14. **Drop-lowest per category** (Round 20) was never reconfirmed in the gradebook rounds (56). **Assumption:** not in the pilot. Say so if you want it.
15. **The in-app notification bell** ("if cheap", Round 32) is not in summary v0.6. **Assumption:** no bell in the pilot. Badges, live updates and emails cover the need, and the bell comes in M7.
16. **Fan-out of `quiz.opened` per user topic** (Round 60). Writing one stored event per student (300 `topic_seq` updates in one transaction) is heavy. **Recommendation:** emit badge events once on `class:{id}`, which every member already subscribes to. Use `user:` only for personal events such as grade published or membership change. M3-T10 is written neutrally; confirm this.
17. **Syllabus visibility.** Round 53 says the syllabus is "shown to students in every linked class", but release is hidden by default. **Assumption:** the syllabus is always visible and not subject to release.
18. **Changing a class's course.** Round 52 proposed allowing it only while the class has no quizzes. Under Round 54 the course also drives materials and the bank. **Assumption:** the course link is fixed once the class has a released section or a quiz.
19. **The testid rule vs. rendered user content.** "Every rendered element" cannot apply to HTML generated from professors' Markdown. **Assumption:** the rendered container carries the testid and its inner nodes are exempt. The ESLint rule only checks JSX anyway.
20. **Default late window.** Round 40 proposed 10 minutes and it was never confirmed. **Assumption:** 10 min as the class default, editable.
21. **Stale text in the plan files.** Section 14 says the backup "plus MinIO bucket sync", section 15 lists a MinIO CapRover app for T0.13, STATUS.md points to "summary v0.5", and section 13 still has the old deadline formula and the `session[normal|rattrapage]` model. **Recommendation:** clean these up when reconciling (H2).
22. **VPS size.** The gate does not fix the RAM, and the reviewer showed 2 GB does not fit (Round 27b). **Recommendation:** provision 4 GB before the first quiz. This costs little and lowers accepted risk 1 without any process change. **Decided (Round 67):** stay at 2 GB; accepted risk 9.
23. **Pilot calendar.** It is late October 2026, so the pilot will land mid-semester and through Ramadan 2027. **Recommendation:** set a target date for the M1 checkpoint (first real class). M0 + M1 to the checkpoint is ~39 task-days. **Decided (Round 67):** no target date yet (open item).
