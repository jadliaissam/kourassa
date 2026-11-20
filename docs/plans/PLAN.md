# Academic Workspace SaaS (working name: "LMS") — Living Plan

> Status: APPROVED v0.6 (plan approved in Round 36; refined by Rounds 37–67). **The build plan is `docs/plans/ROADMAP.md`** (milestones M0–M13, task specs); this file is the decision history. Section 14 task IDs (T0.x–T3.x) are superseded by ROADMAP IDs (M0-T01 …). Implementation starts with M0-T01 once the gate items in STATUS.md are done.
> This file also holds the **Interaction Log** (bottom). Every exchange is recorded there.

## Final summary v0.6 (read this first; where sections conflict, the latest Interaction Log round wins, then section 13, then sections 0 and 3–12, which are older drafts)

**What:** Kourassa (كراسة), a multi-tenant academic SaaS for professors. Same stack as smsgate: Go (stdlib mux, pgx, goose, sqlc) + PostgreSQL 17 + React 19/Vite/TanStack/Tailwind v4 hand-built UI, CapRover on one VPS. **Cloudflare R2** holds app files and backups (two buckets; MinIO only as a local-dev stand-in). Priorities: speed, small footprint, snappy modern UI, WebSocket-first.

**Pilot-v1 (attendance first):**
- **P0 foundation + platform-admin console:** orgs (name, logo, time zone, years/semesters, default language, upload limits), professor invites (7 days, resendable), deactivation (classes go read-only), read-only impersonation as the only way to see student data, audit, feedback form (professors only), admin home with pilot activity, pending onboarding, system health (backups, R2 usage per org and per professor) and recent audit.
- **P1 classes + attendance:** classes linked to a course, groups cours/TD/TP from the roster + bulk moves; join by link/code → approval queue with bulk approve, or per-class auto-approve; students can add Apogee ID / institutional email later (matching only, never login). QR attendance: 20 s rotating HMAC token + typed short code, roster gate, "Start now" (2 h default) or planned sessions, manual or automatic close with `absent` rows, projector view with names ticker (class setting to hide), professor's phone as live remote, manual marking, participation **+/− marks** (professor-only), sessions list + students × sessions grid, exports.
- **P2 courses + materials:** a course belongs to the professor (can serve classes in both institutions) and holds the syllabus, sections/chapters with materials (Markdown editor with live preview, R2 uploads, video embeds) and the question bank; linked classes show the materials live and each class decides when each section/chapter becomes visible (hidden by default); sections copy between courses.
- **P3 quizzes + gradebook:** hand-picked questions (single, multiple, true/false, numeric with tolerance, short text with fr/ar normalization, fill-in-the-blank with word bag), shuffled per student by default, snapshot per attempt, resume on any device, per-student extension that can pass the window close, live progress panel, score-only review for students; quizzes/labs import between classes (questions copied across courses). Gradebook: students × assessments by category, auto cells read-only with logged override, typed manual columns, rattrapage column for any student, /20, nothing visible until published, one email per publish, Apogee-format CSV export.
- **Students:** Google-first login (email+password verified before joining), 7-day sessions, phone UI with Classes · Grades · Me tabs, badges for open quizzes/live labs, check-in from camera deep link or the class page, one-question-per-screen quizzes, chapter reader, grades with class stats, self-service export and deletion (7-day cancellable grace; results kept anonymized), offline banner with queued answers. fr/ar with RTL, dark mode, responsive, no PWA.
- **Engineering rules:** CI/CD from day 1 with auto-deploy on merge; every rendered UI element has a `data-testid` (lint-enforced, kept in production, Playwright selects by test ID only).

**Parked for v1.1:** labs (live labs tied to a session and normal labs, designed in Rounds 46–48), chat, web push, PWA install, announcements/calendar, absence threshold alerts, TAs, AI assist (BYOK), essay/code questions with rubrics/speed grading, question pools, course/bank sharing between professors, points/badges, projects and PhD modules.

**Key design decisions:** `org_id` + RLS on org data, owner-based RLS on professor-owned courses; professors global / students per-org; stored events with seq only for `class`/`user` topics, attendance/quiz/lab traffic ephemeral; question snapshot per attempt, `deadline_at = min(start + limit, window_close) + extension`; platform admin trusted but reads student data only through audited impersonation.

**Pilot:** 5–8 professors across 2 institutions; no metrics or end date yet; owner self-funded; owner alone on support; uptime ping as the only monitoring.

**Accepted-risk register (owner decisions against reviewer advice):** (1) exams on one small VPS without hardening/runbook; (2) no consent text, CNDP declaration or written institutional approval, now with student files hosted by Cloudflare outside Morocco; (3) ~~MinIO footprint~~ resolved (R2); (4) pilot wider than recommended; (5) single-person support; (6) no success metrics/go-stop date; (7) self-run SMTP deliverability; (8) uptime ping only, no error alerting; files and backups with one provider (R2). Items 1–2 carry the legal/reputational weight; mitigations are small and can be added any time.

**Open items (non-blocking for P0):** domain name, Arabic font pick (at P0), success metrics, pilot end date. Housekeeping before T0.1: move `github_token.txt` and `r2_secret.txt` out of the project folder.

**Next steps:** the owner completes the gate in STATUS.md (credentials checklist in section 15; items 1–3 and 10 unblock T0.1); T0.1 builds the CI/CD pipeline with a hello-world deploy; every later task (section 14) merges to `main` and auto-deploys; ★ tasks add a tag, release note and demo checklist. No AI attribution in commits; secrets are never handled by the assistant.

**Verification (P0 demo):** log in as platform admin, create an org, invite a professor, professor accepts (password or Google), sees an empty workspace in fr/ar, light/dark, phone and laptop; cross-tenant/RLS/read-only-admin test suites green; WS reconnect works; nightly backup to R2 + restore verified; `go test -race`, Vitest, WS protocol tests and a Playwright smoke pass; bundle within the 200 KB gzip JS / 40 KB CSS budget.

## 0. Decision summary (as of Round 14; details and rationale in the Interaction Log)

- **Name:** Kourassa (كراسة). Pilot with a few colleagues; platform admin (the user) creates all orgs and invites professors; no org self-service.
- **Stack (same as smsgate):** Go (stdlib mux, pgx, goose, sqlc, argon2id) + Postgres 17 only + React 19/Vite/TS/TanStack/Tailwind v4 hand-built UI; MinIO for files; Docker; GitHub Actions; deploy tool decided before the pilot; small 2–4 GB VPS; nightly encrypted off-site S3 backups.
- **Priorities:** speed, small footprint, snappy modern UI; WebSocket-first, event-driven (outbox + LISTEN/NOTIFY, topic subscriptions, seq-based resume). Perf targets are goals, not CI gates.
- **Languages/UI:** fr + ar (RTL, logical classes, self-hosted Arabic font subset), responsive phone/laptop, teal/blue calm academic look, dark mode, accessibility WCAG 2.2 AA aim.
- **Auth:** students Google-primary (optional link) or email+password; professors by invite then password or Google; classes joined by link/code + approval queue; no domain restriction.
- **Roles:** platform_admin (read-only on academic data; manages orgs/professors/invites; read-only impersonation; merge/delete duplicate students; all logged), professor (own classes only), TA (attendance, grading, chat moderation, content/quiz edit; toggleable), student (own data only).
- **v1 scope:** M0 foundation+admin → M1 classes/groups(cours/TD/TP)/courses/materials/roster import → M1b announcements, notifications (in-app/email/web push), calendar, per-class chat (group + professor↔student) → M2 QR attendance (rotating QR + code, late, excused, corrections, alerts) → M3 assessments (bank/pools, quizzes with window/timer/attempts/extension, open answers, files, rubrics, speed grading, gradebook /20 with CC/TP/exam weights and configurable rattrapage) → M4 AI assist BYOK (Anthropic/OpenAI/Gemini/OpenAI-compatible; per-professor key + optional org default; per-class AI language; professor validates by default) + minimal audit log + data export/delete; simple landing page; web editor (format + code highlight, no execution).
- **Post-v1:** labs, points/badges/leaderboard, projects/internships module (goals/milestones, meetings, versioned reports), PhD module (stages, yearly reports, publications, minimal co-supervisor), early-warning flags, billing/public signup. Dropped: PDF certificates, outside-platform tracking (deferred).
- **Process (smsgate):** plan per milestone in `docs/plans`, implementer then reviewer per task, tests per task, no AI attribution in commits/PRs, ask before pushing/merging to main, user approves milestone demos.
- **Later rounds (15–23) added:** app-level tenant isolation (no RLS); professors global / students per-org; hard read-only impersonation; WS-first writes for chat/check-in/quiz autosave with idempotency + server-driven topic subscriptions; JSON envelope `{v,type,topic,seq,id,ts,data}`; criteria-level rubrics; /20 gradebook (missing = 0 after deadline, draft until published, per-class auto/manual release, class stats); question types incl. essay/code (never executed); embed-only video; UTC + org time zone, academic year/semesters, weekly timetable; **CapRover** deploy; Go real-Postgres + Vitest + WS protocol + Playwright tests.
- **Rounds 24–30 (supersede earlier v1 scope in this summary):** **pilot-v1 = M0 + classes/materials + QR attendance + auto-graded quizzes + manual gradebook**; chat, web push, AI assist, essay/code questions, timetable generation, TA granularity = **v1.1** (parked). Pilot: **5–8 professors across 2 institutions**. Storage: **MinIO kept**. Isolation: **`org_id` everywhere + RLS backstop** (reverses Round 16). Realtime: seq/replay only for `class`/`user` topics, attendance/quiz traffic ephemeral. Students: join by code/link + approval + roster match by institutional ID. Exams: snapshot questions at attempt start. Grades advisory + Apogee-format CSV export. Deploy: CapRover. Uploads: documents/images/archives only; video embeds only. Photo and phone optional. **Accepted-risk register in Round 30** (exams unhardened, no consent/CNDP steps, MinIO footprint, pilot size).
- **Open:** domain, Arabic font pick, success metrics and go/stop date, support/ops owner, cost/ownership, whether speed grading/rubrics and TAs stay in pilot-v1, refresh of §3/§4/§5/§9–§12 to match these decisions (stale until done), M0 task plan adjustments (events core simplified; chat/push/AI tasks removed).

## 1. Context

A Moroccan university professor wants one place to run their whole academic life, delivered as a
multi-tenant SaaS usable by professors at other universities / higher schools. Greenfield project
in `/Users/eps/projects/aissam/lms` (currently empty, not a git repo).

## 2. Product scope (from the user's brief)

Modules, grouped. Priority/phase to be decided with the user.

| # | Module | Core capabilities |
|---|--------|-------------------|
| A | Classes & access | Class-based system; join by invite code/link/approval; roles; per-item visibility & scheduling (who sees what, when) |
| B | Courses & content | Courses, sections, materials (files/video/links), exercises; release rules; progression tracking; certificates & rewards (badges/points) |
| C | Assessments | Quizzes/exams/exercises (multiple question types), online correction, grading, ratings, feedback |
| D | Labs | Organize/share labs, student submissions, rating |
| E | Attendance | QR code + rotating session code, fast student check-in, per-session & aggregate stats |
| F | AI layer (optional, BYOK) | Generate exercises/quizzes; auto/on-demand correction & rating per professor settings; professor supplies own API key |
| G | Student analytics | Unified student data; learning-flow monitoring inside (and, where possible, outside) the platform |
| H | Projects/internships (PFE etc.) | Supervised projects: goals, meetings, messaging, shared materials, report versions |
| I | PhD supervision | Progress tracking, deliverables/milestones, deadlines, history |
| J | SaaS platform | Multi-tenancy (university/institution orgs), onboarding, billing/plans, admin |

## 2b. Guiding priorities (set by the user, apply to every decision)

1. **Extreme performance and a small resource footprint** (as in smsgate): fast backend, minimal memory, few moving parts
   (Postgres as the only infrastructure unless proven insufficient), light pages and a strict frontend bundle budget.
2. **Modern, elegant, responsive UI**: hand-built Tailwind v4 design system with tokens, dark mode, snappy animations
   honoring reduced motion, equal quality on phone and laptop.
3. When a feature competes with these priorities, prefer the lean option and record the trade-off in the plan.

## 3. Cross-cutting concerns to decide

- Languages/RTL: French + Arabic (RTL) + English likely needed for Morocco.
- Connectivity: Moroccan students are mostly on mobile and variable bandwidth → mobile-first / PWA, light pages.
- Privacy: Moroccan Law 09-08 (CNDP) on personal data; student data, hosting location, consent.
- Multi-tenancy model: shared DB with tenant_id + row-level security vs schema/DB per tenant.
- AI: BYOK key storage (encrypted), provider abstraction, cost/usage visibility, human-in-the-loop for grades.
- Integrations: email/SMS, Google/Microsoft SSO, video meetings link, Moodle/Apogee import?, plagiarism?
- Offline/low-signal attendance, anti-cheating for QR (rotating codes, geofence?).

## 4. Candidate architecture (v0.2 — following smsgate conventions, pending confirmation)

- Backend: Go, stdlib `net/http`, pgx/v5, goose, sqlc, argon2id, sessions in httpOnly cookie, REST/JSON under `/app/*` (+ `/v1/*` later for API keys).
- DB: PostgreSQL as the only infrastructure. Tenancy via `org_id` on every tenant table (optionally enforced with RLS); roles per org and per class.
- Jobs: Postgres-backed queue (`SKIP LOCKED`) for AI grading, certificate PDFs, emails, notifications; sweeper for expiry.
- Realtime: WebSocket hub + LISTEN/NOTIFY (live attendance, messaging, grading progress).
- Files: materials and report versions — local volume vs MinIO/S3-compatible (TO DECIDE; smsgate has none).
- Frontend: React 19 + Vite + TypeScript strict + TanStack Router/Query + Tailwind v4 hand-built `ui/` kit with oklch tokens;
  i18n (fr/ar) with RTL via logical classes; responsive; installable PWA.
- AI: provider-agnostic adapter (Anthropic/OpenAI/Gemini/OpenRouter-compatible), BYOK keys encrypted at rest (env master key), professor-validated by default.
- Deploy: Docker images (distroless backend, nginx web) on a self-hosted VPS (CapRover as in smsgate vs plain Compose — TO CONFIRM), GitHub Actions.

## 5. Proposed phasing (v0.3 — v1 pilot = M0–M4 per the user; sliced into milestones for early feedback)

- **M0 Foundation + admin**: orgs, platform-admin space (manage orgs, professors, invites, all entities), auth, roles, i18n fr/ar + RTL, UI kit, Docker, CI.
- **M1 Classes + courses + materials**: classes with cours/TD/TP groups, TA role, join via link/code with approval queue, CSV roster import, reusable courses, sections/items, MinIO uploads, date/progress release, rich-text editor.
- **M1b Communication**: announcements, notifications (in-app/email/web push), calendar + iCal, per-class real-time chat (group + professor↔student private).
- **M2 QR attendance**: sessions (per group), rotating QR + short code, live view, stats/export.
- **M3 Assessments + grading**: question bank with pools/tags, shuffling, auto-graded types, open answers, file submissions, autosave, light integrity (honor pledge, attempt log, focus events, time accommodations), speed grading, reusable rubrics, gradebook with CSV/PDF export.
- **M4 AI assist (BYOK)**: provider adapters (Anthropic/OpenAI/Gemini/OpenAI-compatible), generation of questions, suggested grades with professor validation, AI usage/cost visibility.
- **Post-v1**: labs, points/badges/leaderboard, projects/internships module, PhD module, early-warning flags, audit log + data export/delete (minimal audit log to be reconsidered), analytics, billing/public signup. PDF certificates dropped.

## 6. Open questions

See Interaction Log — Round 1 questions below.

## 7. Verification (to fill in once stack is chosen)

TBD: test strategy, local run instructions, e2e flows (join class → check in via QR → take quiz → AI grade).

## 8. Feature proposals from LMS best practices (for the user to accept/reject; lean-first)

| # | Proposal | Why | Cost |
|---|----------|-----|------|
| 1 | Class groups (cours / TD / TP groups) with per-group attendance and release (domain knowledge) | Typical Moroccan university teaching structure | Low |
| 2 | Single-page speed grading with reusable rubrics and inline comments | Canvas SpeedGrader is the best-liked grading UX | Medium |
| 3 | Flexible gradebook: weighted categories, drop-lowest, CSV/PDF export, release control | Moodle's strength; professors need it for official grades | Medium |
| 4 | Question bank with tags/difficulty, random pools, shuffling, per-student variants | Research: pools ≥2x exam size, refresh yearly | Medium |
| 5 | Light exam integrity: honor pledge, attempt audit log, focus-loss events, time accommodations per student; no camera proctoring | Education before enforcement; avoids privacy cost and footprint | Low |
| 6 | Autosave of quiz answers + resumable uploads + attendance retry (PWA) | Variable connectivity | Low-Med |
| 7 | CSV roster import (Apogee exports) and CSV/QTI export-import of questions | No public Apogee API found; QTI gives Moodle/Canvas portability | Low-Med |
| 8 | Transparent early-warning flags (attendance + missed deadlines + grade trend), no ML | Research: ML transfers poorly; simple rules are explainable | Low |
| 9 | Announcements + notifications (in-app, email, web push) + unified calendar with iCal feed | Core LMS expectation | Medium |
| 10 | Accessibility WCAG 2.2 AA, keyboard navigation, RTL logical classes | University requirement; also quality | Low (if built in from start) |
| 11 | Teaching-assistant role per class | Common need | Low |
| 12 | Audit log, data export/delete, retention settings (Moroccan Law 09-08 / CNDP — to verify with a legal source) | Compliance and trust | Low-Med |
| 13 | Org-level AI usage/cost visibility per professor (BYOK) | Professors control spend | Low |
| 14 | Peer review of lab/project submissions | Pedagogical value | Medium (post-v1) |
| 15 | LTI 1.3 and xAPI export | Interop with external tools | High (post-v1) |
| 16 | Plagiarism similarity check | Common ask; heavy without a third-party service | High (post-v1, likely external API) |

## 9. Data model draft (PostgreSQL 17, goose migrations, sqlc queries; DRAFT for review)

Conventions: `id uuid` (app-generated v7), `created_at/updated_at timestamptz` (UTC), `org_id` on every tenant table and in every sqlc query's WHERE;
soft state via `status`/`archived_at`; money-free; exact grades as `numeric(7,3)`; JSON only for flexible payloads (question content, settings).
Indexes are designed with each query (keyset pagination on `(parent_id, created_at, id)`).

**M0 — platform**
- `orgs(id, name, slug, timezone, locale_default, created_at, archived_at)`; `org_settings` kept as columns/jsonb with env-style defaults.
- `accounts(id, kind[platform_admin|professor|student], org_id NULL for admin/professor, email, email_verified_at, password_hash NULL, google_sub NULL, display_name, locale, phone NULL, photo_file_id NULL, status[active|disabled], last_login_at)`.
  Partial unique indexes: `(lower(email)) WHERE org_id IS NULL`; `(org_id, lower(email)) WHERE org_id IS NOT NULL`; same for `google_sub`.
- `org_memberships(org_id, professor_id, status)`; `invites(id, org_id, email, kind, token_hash, expires_at, accepted_at, invited_by)`.
- `sessions(id, account_id, token_hash, expires_at, ip, user_agent, impersonator_id NULL, impersonation_reason NULL)`.
- `audit_log(id, at, org_id NULL, actor_id, impersonator_id NULL, action, target_type, target_id, meta jsonb)` append-only.
- `events(id, topic, seq, type, payload jsonb, created_at)` + `topic_seq(topic, last_seq)` (per-topic counter incremented in the mutation transaction: serializes per topic only, avoids out-of-order commit gaps of a global serial); pruned after the replay window.
- `jobs(id, kind, payload, run_at, attempts, state, locked_until)` (SKIP LOCKED queue: email, push, AI, imports, exports, retention).
- `files(id, org_id, owner_id, purpose, object_key, name, mime, size, sha256, created_at)`; `ai_keys(id, owner_kind[professor|org], owner_id, provider, base_url NULL, ciphertext, key_version, last4, created_at)`.
- `academic_years(id, org_id, label, starts_on, ends_on)`; `semesters(id, org_id, year_id, label, starts_on, ends_on)`.

**M1 — classes and content**
- `student_profiles(account_id, org_id, institutional_id, filiere, level)` unique `(org_id, institutional_id)`.
- `courses(id, org_id, owner_id, title, description, language)`, `course_collaborators(course_id, professor_id, access[read|copy|edit])`.
- `classes(id, org_id, course_id NULL, semester_id, owner_id, title, join_code, join_enabled, ai_language, chat_enabled, grade_release[manual|auto], grading_config jsonb (scale, pass_mark, rattrapage_rule), archived_at, purge_at)`.
- `class_groups(id, class_id, kind[cours|td|tp], name)`; `class_members(id, class_id, account_id, role[student|ta], status[pending|active|removed|muted], ta_perms jsonb NULL, joined_at)`; `member_groups(member_id, group_id)`.
- `roster_imports(id, class_id, file_id, mapping jsonb, state, summary jsonb)`.
- `sections(id, owner_kind[course|class], owner_id, org_id, title, position)`; `items(id, section_id, org_id, kind[page|file|video|link|exercise|quiz|lab_later], title, body jsonb, file_id NULL, url NULL, position)`;
  `release_rules(id, target_kind[section|item], target_id, mode[always|window|progress], opens_at, closes_at, prereq_item_id, min_score)`; `item_progress(member_id, item_id, state, score, completed_at)`.
  Class creation from a course copies sections/items (copy-forward); later changes to the template do not alter running classes unless the professor pulls them.

**M1b — communication**
- `announcements(id, class_id, author_id, title, body, created_at)`; `notifications(id, account_id, kind, payload jsonb, created_at, read_at)`; `push_subscriptions(id, account_id, endpoint, keys, created_at)`; `notification_prefs(account_id, kind, in_app, email, push)`.
- `chat_channels(id, class_id, kind[class|dm], student_member_id NULL)`; `chat_messages(id, channel_id, sender_id, body, file_id NULL, created_at, deleted_at, deleted_by)`; `chat_reads(channel_id, account_id, last_read_message_id)`; mutes via `class_members.status`.
- `timetable_slots(id, class_id, group_id NULL, weekday, starts_local, ends_local, room, active_from, active_to)`; `calendar_events(id, class_id, group_id NULL, kind[session|assessment|deadline|custom], starts_at, ends_at, ref_kind, ref_id)`.

**M2 — attendance**
- `attendance_sessions(id, class_id, group_id NULL, slot_id NULL, opens_at, closes_at, late_after_minutes, secret bytea, status[scheduled|open|closed])`.
- `attendance_records(session_id, member_id, status[present|late|absent|excused], checked_in_at, source[qr|code|manual], corrected_by, correction_reason)` PK `(session_id, member_id)` (idempotent check-in by construction).
- `absence_justifications(id, member_id, session_ids, file_id, state[pending|approved|rejected], reviewed_by)`; `attendance_flags(id, session_id, kind, detail jsonb)`; threshold settings in `classes.grading_config`/settings.

**M3 — assessments and grading**
- `question_banks(id, org_id, owner_id, title)`, `bank_collaborators(...)`; `questions(id, bank_id, kind[single|multiple|true_false|numeric|short_text|matching|ordering|cloze|essay|code], prompt jsonb, answer_key jsonb, points, tags text[], difficulty)`; `question_pools(id, bank_id, name, pick_count)`.
- `grade_categories(id, class_id, name, weight, drop_lowest)`; `assessments(id, class_id, category_id, kind[quiz|exam|assignment], title, opens_at, closes_at, time_limit_s, max_attempts, scoring_policy[best|last|average], navigation[all|sequential], shuffle, rubric_id NULL, show_rubric_to_students, state)`; `assessment_items(assessment_id, question_id|pool_id, points, position)`.
- `attempts(id, assessment_id, member_id, attempt_no, started_at, deadline_at, extension_s, submitted_at, state[in_progress|submitted|graded], integrity jsonb)`; `attempt_answers(attempt_id, question_id, rev, answer jsonb, auto_score, updated_at)` PK `(attempt_id, question_id)`; `submission_files(attempt_id, file_id)`.
- `rubrics(id, org_id, owner_id, title)`, `rubric_criteria(id, rubric_id, title, points_max, position)`, `rubric_levels(id, criterion_id, points, description)`.
- `grades(id, assessment_id, member_id, score, status[draft|published], feedback, graded_by, ai_suggested bool, published_at)`; `grade_criteria(grade_id, criterion_id, level_id, points, comment)`; `grade_overrides(member_id, class_id, item, value, reason)`; `module_results(class_id, member_id, normal, rattrapage, final)`.

**M4 — AI**
- `ai_jobs(id, class_id, requester_id, kind[generate_questions|suggest_grade], provider, model, state, input_ref jsonb, result jsonb, tokens_in, tokens_out, created_at)`; `ai_usage_daily(professor_id, day, calls, tokens_in, tokens_out)` for cost visibility.

Isolation rules: a CI test enumerates every sqlc query touching tenant tables and fails if it lacks an `org_id` predicate; cross-tenant integration tests per module; `platform_admin` read-only suite asserts 403 on every mutating academic endpoint and WS write type.

## 10. REST API surface draft (`/app/*`, cookie session, JSON; errors via `httpx.Handle`; roles in brackets)

- **auth:** `POST /app/auth/login`, `/logout`, `GET /app/auth/google/start|callback`, `POST /app/auth/google/link`, `POST /app/invites/{token}/accept`, `POST /app/auth/password/reset-request|confirm`, `GET /app/me`, `PATCH /app/me` (locale, phone, photo).
- **platform admin [platform_admin]:** `/app/admin/orgs` (CRUD), `/admin/orgs/{id}/professors` (invite, deactivate, reactivate, resend, reset), `/admin/accounts/merge` (students, same org), `/admin/impersonate` (start with reason, stop), `/admin/orgs/{id}/ai-key`, `/admin/orgs/{id}/usage`, `/admin/audit`, read-only views over classes/students/content.
- **academics [professor, ta by perms]:** `/app/years`, `/semesters` (read; admin writes), `/app/courses` + `/collaborators`, `/app/classes` (create, settings, archive), `/classes/{id}/groups`, `/members` (approve, remove, mute, set groups, TA perms), `/join-link`, `/roster/import` (upload, map, preview, commit), `/sections`, `/items`, `/release-rules`, `/progress`.
- **student:** `POST /app/join` (code/link), `GET /app/classes`, `GET /app/classes/{id}/content` (release rules evaluated server-side), `POST /app/items/{id}/complete`.
- **communication:** `/app/classes/{id}/announcements`, `/notifications` (list, mark read), `/push/subscribe`, `/classes/{id}/chat/channels`, `/chat/messages` (history, keyset; sends go over WS, REST fallback), `/calendar`, `GET /app/calendar.ics?token=` (per-user tokenized iCal feed), `/timetable`.
- **attendance:** `/app/classes/{id}/attendance/sessions` (create/open/close), `GET .../sessions/{id}` (live roster), `POST .../records/{member}` (manual correction), `/justifications` (submit, review), `GET .../stats`, `GET .../export.csv|.xlsx`; check-in itself is a WS message with a REST fallback `POST /app/attendance/check-in`.
- **assessments:** `/app/banks` + `/questions` + `/pools`, `/app/classes/{id}/assessments` (+ items, publish), `POST /app/assessments/{id}/attempts` (start), `POST /app/attempts/{id}/submit`, `/app/attempts/{id}` (state, remaining time), grading: `/app/assessments/{id}/submissions`, `PUT /app/grades/{id}`, `POST /app/assessments/{id}/publish`, `/rubrics`, `/gradebook`, `GET /gradebook/export.csv|.xlsx`, `/categories`, `/module-results`.
- **AI [professor]:** `/app/ai/keys` (put, delete, list last-4), `/app/ai/generate` (job), `/app/ai/grade` (job per submission or batch), `GET /app/ai/usage`.
- **files:** `POST /app/files` (signed upload target, size/type validated from env), `GET /app/files/{id}` (authorized redirect or proxied stream).
- **system:** `GET /healthz`, `GET /revision.txt`, `GET /app/ws` (upgrade), `POST /public/contact` (landing contact form, rate-limited).

## 11. WebSocket topic and event catalog draft (`GET /app/ws?v=1`; envelope `{v,type,topic,seq,id,ts,data}`; server-driven subscriptions)

| Topic | Subscribed by | Server → client events | Client → server messages (acked by `id`) |
|---|---|---|---|
| `user:{account}` | that account | `notification.created`, `dm.message`, `grade.published`, `membership.changed` (triggers resubscribe), `justification.reviewed`, `attempt.scored` (M3-T09) | `notification.read` |
| `class:{id}` | active members (students, TAs, professor) | `quiz.opened`, `quiz.closed` (M3-T10), `announcement.created`, `chat.message`, `chat.deleted`, `content.released`, `calendar.changed`, `class.updated`, `presence.update` | `chat.send`, `chat.typing`, `presence.ping` |
| `class:{id}:staff` | professor, TAs | `member.join_requested`, `attendance.flag`, `grading.progress`, `ai.job.updated`, `chat.reported` | (none) |
| `session:{id}` | session owner/TAs (live view) and checked-in students | `attendance.token` (rotating QR/code payload, projector only), `attendance.checked_in`, `attendance.status_changed`, `session.closed` | `attendance.check_in` (token, from students) |
| `attempt:{id}` | the attempt's student | `attempt.tick` (server deadline sync), `answer.saved` (ack with `rev`), `attempt.auto_submitted`, `attempt.graded` | `answer.save` (`question_id`, `rev`, `answer`) |
| `admin` | platform_admin | `org.created`, `invite.accepted`, `usage.updated` (read-only dashboards) | (none) |

Rules: every event row is written in the same transaction as the change and announced by `NOTIFY events` with the event id; the hub loads and fans out per topic;
`seq` is per topic; client resume sends `{type:"resume", topics:{topic:last_seq}}`; if a gap exceeds the replay window the server answers `resync` and the client refetches via REST;
a write is rejected with `{type:"ack", ok:false, error}` if the session is impersonating, the member is muted, the token/attempt is invalid, or the rate limit is hit;
presence and typing are ephemeral (not stored in `events`); the bounded per-connection queue closes slow consumers with a `resync`-required close code.

## 12. M0 task plan draft (foundation + admin; implementer then reviewer per task; each task ends with tests green)

Repo layout (mirrors smsgate): `backend/` (Go, `cmd/kourassa`, `internal/<domain>`), `web/` (React/Vite), root `Makefile`, `scripts/smoke.sh`, `docs/plans/`, `docs/specs/`, `docker-compose.dev.yml` (Postgres + MinIO), CapRover `captain-definition` per service, `.github/workflows/{backend,web}.yml`.

1. **Repo scaffold + tooling:** monorepo, Go module, Vite app, Makefile targets, lint/format/test CI skeleton, `.env.example` + config loader with the "every env var documented" test.
2. **DB foundation:** goose migrations runner (advisory lock at startup), sqlc setup, `internal/testdb`, base tables `orgs`, `accounts`, `org_memberships`, `sessions`, `audit_log`.
3. **Auth core:** argon2id password hashing (bounded concurrency), server-side sessions + cookie, login/logout/`/app/me`, `RequireSession`, rate limiter, login tests.
4. **Roles + authorization layer:** role/permission policy functions, `platform_admin` read-only middleware (REST) and a reusable guard for WS writes, cross-tenant test harness and the "every query has org_id" lint test.
5. **Invites + professor onboarding:** invite create/resend/revoke (admin), accept flow (set password), SMTP/log mailer, email templates fr/ar.
6. **Google OIDC:** start/callback, state/nonce/PKCE, account linking, student-vs-professor resolution rules (the org routing deferred to M1 for students, professors global now).
7. **Platform admin API:** orgs CRUD, professor management (deactivate/reactivate/reset), read-only impersonation (reason, banner flag, hard write-block), audit log API.
8. **Events + realtime core:** `events`/`topic_seq` tables, outbox helper, NOTIFY listener, WS hub (`/app/ws`), server-driven subscriptions, resume/resync, idempotent ack, slow-consumer handling, WS protocol tests, `jobs` queue + sweeper (pruning, retention hooks).
9. **Files service:** MinIO client behind an interface, signed upload/download, size/type limits from env, per-org usage counter, `files` table.
10. **Frontend foundation:** tokens (teal/blue oklch), `ui/` kit (Button, Modal, Drawer, Toast, Badge, Skeleton, Input, Select, Table), `AppShell`/`Sidebar`/`AuthLayout`/`PageHeader`, theme toggle, logical-CSS-only lint, tokens test, bundle budget in CI.
11. **i18n + RTL:** fr/ar dictionaries (small runtime, no heavy library), `dir` switching, Arabic font subset loading on demand, locale preference, formatting by org time zone.
12. **Frontend auth + admin screens:** login (Google primary), invite acceptance, platform-admin console (orgs, professors, invites, audit, impersonation banner), TanStack Router/Query wiring, WS client with cache patching and reconnect.
13. **Landing page + contact form:** static fr/ar page, honeypot + rate-limited endpoint, SMTP delivery.
14. **Deploy + backups + smoke:** Dockerfiles (distroless backend, nginx web with strict CSP/HSTS and WS proxying), CapRover definitions, GitHub Actions (test → image → deploy, ask-before-main rule), nightly encrypted `pg_dump` + MinIO sync job with a documented restore drill, Playwright smoke (login, invite accept, admin creates org).

M0 demo for approval: you log in as platform admin, create an org, invite a professor, the professor accepts (password or Google), sees an empty workspace in fr/ar, light/dark, phone and laptop; live admin dashboard updates via WS; backup and restore verified.

## 13. Pilot-v1 delta (as of Round 31; SUPERSEDES conflicting items in sections 0, 3, 4, 5 and 9–12)

**Pilot-v1 scope (build order):**
- **P0 Foundation + admin:** repo, DB, auth (password + Google), invites, platform-admin console (orgs, professors, invites, audit, read-only impersonation), RLS isolation harness, i18n fr/ar + RTL, UI kit, deploy (CapRover), backups, minimal WS hub (see below).
- **P1 Attendance (day-one hook):** classes + groups (cours/TD/TP), join by code/link + approval + roster claim by institutional ID, roster CSV/XLSX import, QR attendance (rotating token HMAC, roster gate, late window, manual correction, excused with justification, stats, CSV/XLSX export, printable sheet), live roster over WS.
- **P2 Courses + materials:** courses hold syllabus, sections/chapters and materials, linked live to classes; classes set release dates per section (Rounds 52–54), sections/items (pages, document uploads to MinIO, external video embeds, links), release by date window or progress, progress tracking, web editor (formatting + code highlight).
- **P3 Quizzes + gradebook:** question bank (single, multiple, true/false, numeric, short text), assessments (window, time limit, attempts, scoring policy, per-student extension, navigation mode), attempts with question snapshot, autosave over WS, server-enforced deadline with batched auto-submit, manual grade entry, weighted categories, /20, rattrapage rule, per-class release (manual/auto), class stats, Apogee-format CSV export, minimal audit log, data export/delete, minimal in-app announcement + email (to confirm).
- **v1.1 (parked):** labs, live and normal (Rounds 46–47), absence threshold alerts, PWA install (Round 38), course/bank sharing (Round 41), chat (group + DM), web push, notifications beyond in-app bell + email, calendar/iCal/timetable generation, TAs, AI assist (BYOK), essay/code/matching/ordering/cloze questions, question pools, rubrics + speed grading, file submissions, points/badges/leaderboard, projects/PhD modules, early-warning flags.

**Architecture deltas:**
- **Isolation:** `org_id` on every tenant table; composite FKs `(class_id, org_id)`; RLS with `SET LOCAL app.org_id` (+ role) per transaction; `platform_admin` uses a read-only policy path; tests: cross-tenant, RLS parity, IDOR per endpoint, read-only-admin 403 suite; impersonation uses a write allow-list that blocks writing "reads" (`chat_reads`, lazy attempt start).
- **Realtime:** minimal hub for pilot: `user:{id}` (notifications, grade published) and `class:{id}` (announcements, content release) use stored events with per-topic seq; `session:{id}` (rotating QR token to the owner/projector connection only, never stored, never sent to students; live roster deltas) and `attempt:{id}` (timer sync, autosave acks) are ephemeral with REST state fetch on reconnect; NOTIFY coalesced per transaction; load test the 300-simultaneous check-in scenario once before the first real class.
- **Idempotency storage:** `ws_dedupe(account_id, msg_id, result, created_at)` with TTL cleanup for hot-path writes (check-in, autosave), or natural unique keys (`attendance_records` PK, `attempt_answers` PK + `rev`).
- **Identity:** `roster_entries` claimed by institutional ID; no email auto-link before verification; merge algorithm specified at P1; the platform admin is a trusted role (stated in docs).
- **Exam mechanics:** `attempt_questions` snapshot at start; `deadline_at = min(start + time_limit + extension, window_close)`; batched auto-submit job with ≤ 1 s sweeper precision; `session[normal|rattrapage]` on `assessments`, `grades` and `grade_categories`; `module_results` computed on read (or materialized with explicit invalidation), `grade_overrides` keyed `(class_id, member_id, item_id)`.
- **Retention/audit:** audit `meta` stores IDs only (no PII); events (class/user topics only) pruned after 7 days and contain no grade values or message text (IDs + kind only; clients refetch via REST); embed `time/tzdata` and refresh it before the 2027 Ramadan shift; sessions pre-materialized as editable UTC rows.
- **Storage:** ~~MinIO kept~~ Cloudflare R2 (S3-compatible) behind the Go `Store` interface, presigned upload/download (Round 37); MinIO only as a local-dev stand-in; documents/images/archives only; env limits for size/type.
- **QR:** the QR encodes a deep-link URL so the phone's native camera opens the app (login redirect) with the in-app scanner as a lazy-loaded fallback; device/IP anomaly flags are advisory.
- **Deploy/ops:** CapRover; owner-only support; accepted-risk register in Round 30–31; recommended (not committed) mitigations: deploy freeze during exams, pre-exam backup, consent text, CNDP declaration, institution approval.

**M0 task plan changes (section 12):** keep tasks 1–7, 9–14; replace task 8 with "minimal events + WS hub (class/user topics, ephemeral session/attempt channel, resume/resync, idempotent acks)"; add "RLS harness and policies" to task 4; remove chat/push/AI items from later milestones' scope; backup task gains MinIO in the restore drill.

## 14. Execution plan: small, self-sufficient, deployable tasks (authoritative for build order)

**Rules (from Round 35, owner instruction):**
1. **CI/CD exists from day 1** (task T0.1 ships the pipeline before any feature) and every task after it keeps `main` deployable.
2. **Every task is self-sufficient and deployable:** it merges to `main` with green CI, adds or changes something observable on the deployed environment, and leaves nothing half-wired (feature flags or inert endpoints are fine, broken screens are not).
3. **Deployment is automatic:** a merge to `main` runs test → build images → push to GHCR → deploy to CapRover → smoke check. "Major" tasks (marked ★) additionally get a git tag (`pilot-vX.Y`), a short release note in `docs/releases/`, and a demo checklist for the owner.
4. **Process per task (smsgate style):** branch → implementer → reviewer (separate agent, fresh context, checks the diff against the task's acceptance list) → fix → PR → CI green → merge → auto-deploy → verify on the deployed URL. Task status is tracked in `docs/plans/STATUS.md`.
5. **Credentials are never typed into chat or committed.** The owner creates them as GitHub Actions secrets / CapRover env (steps in section 15); I only reference names. This follows smsgate's rule on secrets; the Round 35 owner instruction **authorizes automatic merge-to-main deploys for the tasks in this plan** and overrides smsgate's "ask before merging to main" for them. I still ask before: changing GitHub secrets, creating/deleting CapRover apps, force-pushing, rewriting history, or anything outside this task list.
6. Each task lists acceptance checks; the reviewer must run them. Database migrations are additive and backward-compatible (expand/contract) so a deploy never needs downtime coordination; rollback = redeploy the previous image sha.

**Pipelines (built in T0.1, extended as tasks land):**
- `backend.yml` (path-filtered `backend/**`): gofmt, vet, sqlc drift check, `go test -race` against a Postgres service container, `.env.example` completeness test, build image (distroless, `REVISION` build arg).
- `web.yml` (`web/**`): npm ci, ESLint `--max-warnings 0`, typecheck, Vitest, build, bundle budget (200 KB gzip JS / 40 KB CSS), build nginx image.
- `e2e.yml` (after deploy, and nightly): Playwright smoke against the deployed URL (login, plus journeys added by later tasks).
- `deploy` job (on `main` only, needs both test jobs for changed services): push image `ghcr.io/<owner>/kourassa-{api,web}:<sha>`, `caprover deploy --imageName`, poll `/revision.txt` until the new sha is live, run `scripts/smoke.sh`, fail loudly (with the previous sha printed for manual rollback).
- `backup` runs on the server (cron container, not Actions): nightly encrypted `pg_dump` to the S3 bucket plus MinIO bucket sync; a monthly `restore-drill.sh` documented and run by hand.
- PR checks: all of the above except deploy; required status checks on `main`.
- Secrets/vars used (names only): `CAPROVER_URL`, `CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`, `GHCR` via `GITHUB_TOKEN`, `PUBLIC_BASE_URL`; runtime env set in CapRover, not in GitHub: `DATABASE_URL`, `SESSION_*`, `SMTP_*`, `S3_*`/`MINIO_*`, `BACKUP_S3_*`, `GOOGLE_CLIENT_ID/SECRET`.

### P0 — Foundation + admin (all tasks small; each deploys)
| ID | Task | Deployable result and acceptance |
|---|---|---|
| T0.1 ★ | **Day-1 pipeline + hello world:** monorepo scaffold, Go `/healthz` + `/revision.txt`, React shell page, Dockerfiles, Makefile, `.env.example` + config test, workflows above, CapRover apps wired | Merge to `main` auto-deploys; the deployed URL shows the shell page and the live git sha; CI red blocks deploy; rollback by redeploying the previous sha is documented and tried once |
| T0.2 | **DB foundation:** goose runner under advisory lock, sqlc, `testdb`, tables `orgs`, `accounts`, `sessions`, `audit_log` with RLS enabled and the `app.org_id` setting pattern | Migrations run on deploy; `/healthz` reports DB ok; RLS parity + cross-tenant test skeleton green |
| T0.3 | **Auth core:** argon2id, session cookie, `POST /app/auth/login|logout`, `GET /app/me`, `RequireSession`, in-process rate limiter | Seeded platform admin can log in on the deployed site (seed via one-off command, password from env) |
| T0.4 | **Authorization layer:** roles, `authorize(actor, resource)` choke point, `platform_admin` read-only guard (REST), IDOR/403 test harness | Guard tests prove every mutating route denies `platform_admin` |
| T0.5 | **Mailer:** SMTP + `log` mailer, fr/ar templates, queue via `jobs` table + worker | Test email reaches the owner's mailbox from the deployed app (needs SMTP creds); SPF/DKIM checklist documented |
| T0.6 | **Orgs + invites (admin API):** create/archive org, invite professor, resend/revoke, accept flow with password set | Admin can create an org and invite a professor by email end to end |
| T0.7 | **Admin console UI (part 1):** login screen, AppShell/Sidebar, orgs list/detail, professors list, invite dialog (UI kit basics: Button, Input, Modal, Toast, Table, Skeleton) | Owner can use the console on the deployed site; Vitest + one Playwright journey |
| T0.8 | **Design system + i18n/RTL:** oklch teal tokens, tokens test, dark mode, fr/ar dictionaries, `dir` switching, logical-CSS lint, Arabic font subset (font decided here) | Language toggle works on the deployed site; screenshot check in fr/ar, light/dark, phone/laptop |
| T0.9 | **Professor onboarding UI:** accept-invite page, set password, empty workspace | A professor completes the invite flow on the deployed site |
| T0.10 | **Google OIDC:** start/callback, state/nonce/PKCE, link by verified email, professor + (later) student resolution | "Sign in with Google" works with the owner's OAuth client; requires the domain and OAuth credentials (section 15) |
| T0.11 | **Admin: impersonation + account actions + audit UI:** read-only impersonation with reason/banner/write allow-list, deactivate/reactivate/reset, audit log view | Impersonating shows the banner and every write is rejected; audit entries visible |
| T0.12 | **Events + WS hub (minimal):** `events`/`topic_seq` for `class`/`user` topics, NOTIFY listener, `/app/ws`, server-driven subscriptions, resume/resync, ephemeral channel, idempotent acks | WS protocol tests green; admin dashboard counter updates live on the deployed site |
| T0.13 | **Files service:** `Store` interface, S3 client against R2 (MinIO in local dev), presigned upload/download, size/type limits, per-org usage | Upload and download a test document through the deployed API |
| T0.14 | **Backups:** nightly encrypted `pg_dump` to the R2 backup bucket, `restore-drill.sh`, backup freshness shown on the admin console | Backup object appears in the bucket; a documented restore to a scratch DB is performed and recorded |
| T0.15 | **Landing page + contact form:** fr/ar pitch for professors and students, honeypot + rate-limited contact endpoint, email to the owner | Public page live at the domain; form delivers an email |
| T0.16 ★ | **P0 release:** hardening pass (CSP/HSTS, cookie flags, rate limits), docs, Playwright smoke complete, tag `pilot-v0.1` | Owner demo checklist from section 13 passes on the deployed site |

### P1 — Classes + QR attendance (each task deploys; detailed plan `docs/plans/P1.md` written before starting)
T1.1 org academic years/semesters + student accounts per org + student profile (ID, filière, level, optional phone/photo) · T1.2 courses/classes/groups (cours/TD/TP) CRUD with RLS · T1.3 join by code/link, pending queue, approve/reject (+ emails, in-app bell) · T1.4 roster import (CSV/XLSX streaming, column mapping, preview) and `roster_entries` claim by institutional ID · T1.5 student auth (Google primary, password alternative, org resolution via invite/join) · T1.6 attendance sessions + HMAC rotating token + deep-link QR + code check-in (REST) with roster gate, late window · T1.7 live roster + check-in over WS (ephemeral channel, idempotent) + projector view · T1.8 manual correction, excused absences with justification upload, suspicious-pattern flags · T1.8b participation marks (+/− with tag/note from the live roster and the student class page, professor-only; Rounds 42b–43) · T1.9 stats, CSV/XLSX export, printable sheet, absence trend (hand-rolled SVG) · T1.10 ★ **P1 release** `pilot-v0.2` with the 300-simultaneous-check-in load test run once and recorded.

### P2 — Courses + materials
T2.1 courses (syllabus, sections/chapters, materials, question bank) linked live to classes; per-class section release dates; copy sections between courses; import quizzes/labs between classes (Rounds 52–54) · T2.2 page items with Markdown editor + live preview (toolbar, GFM tables, code highlight, `dir=auto` blocks, lazy-loaded; Round 39) · T2.3 document uploads via MinIO (limits, usage) · T2.4 external video embeds (CSP allow-list) · T2.5 release rules (date window, progress prerequisite) evaluated server-side · T2.6 student content view + progress tracking · T2.7 ★ **P2 release** `pilot-v0.3`.

### P3 — Quizzes + gradebook
T3.1 question bank per course (single, multiple, true/false, numeric with tolerance, short text with fr/ar normalization, fill-in-the-blank with word bag; Markdown prompts; tags) · T3.2 assessments (window, limit, attempts, scoring policy, extension, navigation) · T3.3 attempts: start with question snapshot, deadline formula, student UI · T3.4 autosave over WS (rev, idempotent) + reconnect resume · T3.5 auto-submit/scoring batch jobs + results · T3.6 gradebook: categories/weights, manual grade entry, /20, missing=0 after deadline · T3.7 rattrapage rules per class + module results · T3.8 publish/release (manual/auto), class stats, student grade view · T3.9 Apogee-format CSV export + data export/delete + audit coverage · T3.10 ★ **P3 release** `pilot-v1.0` (pilot-ready), exam-day incident notes added to docs even though the owner accepted the risk.

Task sizing target: ≤ ~1 day of work each, one concern, one PR; if a task grows, split it before starting.

## 15. Pre-implementation checklist: accounts and credentials to set up BEFORE T0.1 (owner actions; I never see or store secrets)

| # | Item | What to create | Where the secret goes | Needed by |
|---|---|---|---|---|
| 1 | **GitHub** | Repository (private) e.g. `<you>/kourassa`; branch protection on `main` (require CI checks); Actions enabled; GHCR package visibility (private) | — | T0.1 |
| 2 | **GitHub Actions secrets** | `CAPROVER_URL`, `CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`; (GHCR uses `GITHUB_TOKEN`); repo variable `PUBLIC_BASE_URL` | Set with `gh secret set` or the GitHub UI by you | T0.1 |
| 3 | **CapRover** | Server reachable with TLS; apps `kourassa-api`, `kourassa-web`, `kourassa-db` (Postgres 17, persistent volume) (no MinIO app since Round 37); WebSocket support enabled on api/web; app tokens generated for deploys | Tokens → GitHub secrets (#2); runtime env set in CapRover app configs | T0.1 (api/web, db), T0.13 (minio) |
| 4 | **Domain + DNS** | Domain bought (.ma or .app); A/CNAME records to CapRover; HTTPS enabled | — | T0.1 for a real URL (a `*.<caprover-root-domain>` subdomain works until then), T0.10 for Google, T0.5 for email |
| 5 | **R2 bucket for backups** (Round 37) | Bucket + dedicated R2 API token restricted to that bucket; lifecycle rule (e.g. keep 30 days) | CapRover env `BACKUP_S3_*` for the backup container | T0.14 |
| 6 | **R2 for app files** (Round 37) | R2 bucket `kourassa-files` + API token scoped to it; CORS rule allowing PUT/GET from the app origin | CapRover env `S3_*` (endpoint, bucket, key id, secret) | T0.13 |
| 7 | **Email (own SMTP)** | SMTP host/port/user/password, sender address on the domain; SPF, DKIM, DMARC records | CapRover env `SMTP_*`, `MAILER=smtp` | T0.5 |
| 8 | **Google OAuth** | Personal Google Cloud project, OAuth consent screen (production, scopes openid/email/profile), Web client with redirect URI `https://<domain>/app/auth/google/callback` | CapRover env `GOOGLE_CLIENT_ID/SECRET` | T0.10 |
| 9 | **Seed admin** | Choose the platform-admin email; set `SEED_ADMIN_EMAIL` and a strong `SEED_ADMIN_PASSWORD` in CapRover env, then remove the password after first login | CapRover env | T0.3 |
| 10 | **Local dev** | Go 1.26, Node 22, Docker, `gh` CLI, `.env` from `.env.example` (git-ignored) | local only | T0.1 |

I will give a one-page copy-paste checklist (commands and exact variable names, no values) when implementation starts, and will not proceed past a task whose prerequisite is missing; T0.1 needs items 1–3 (and 10) only, so the build can start while 4–9 are still being arranged.

---

# Interaction Log

## Round 0 — Kickoff
- **User:** Professor at a Moroccan university; wants an all-in-one academic workspace as a multi-tenant SaaS.
  Scope: classes/courses/materials/exercises/quizzes with access control & scheduling; progression, certificates, rewards;
  labs; online assessments with correction & ratings; QR + session-code attendance; optional deep AI (BYOK) for generating
  and grading; student data/flow monitoring inside and outside the platform; project/internship supervision (meetings, goals,
  messaging, report versions); PhD supervision tracking; SaaS for other professors/institutions.
- **User process rules:** create a plan, discuss and iterate; when asked to "interview me", keep asking questions
  (architecture, design, tools, features, requirements) until told to start implementation; record every interaction.
- **Assistant:** Confirmed project dir is empty. Drafted plan v0.1 (above). Starting Round 1 questions.

## Round 1 — Launch goal, languages, devices, hosting
| Question | Answer |
|---|---|
| First user / launch goal | **Pilot with a few colleagues** (invite-only, a handful of professors across institutions, no billing yet) |
| Interface languages at launch | **French + Arabic (RTL)** (English not required at launch) |
| Student devices | **Mix of phone and laptop** (responsive, equal priority) |
| Hosting | **Self-hosted VPS** (Docker-based, cheapest, more ops) |

**Decisions derived:** multi-tenancy designed in from day 1, but billing/public signup deferred; invite-only org onboarding;
i18n with RTL in the foundation (fr/ar, en-ready); responsive UI (no mobile-only or desktop-only bias);
everything must run via Docker Compose on a single VPS (so no Vercel-only/serverless-only dependencies; self-hostable
Postgres, S3-compatible storage such as MinIO, own job queue, own backups/monitoring).

## Round 2 — First slice, stack, join flow, AI grading autonomy
| Question | Answer |
|---|---|
| First working slice after foundation (auth, classes, join) | **Courses + materials** (note: attendance moves to a later slice) |
| Tech stack | User did not pick an option: **"for stack and design choices check this project `/Users/eps/projects/aissam/smsgate`"** → reuse smsgate's stack/design conventions |
| Student join flow | **Invite link / class code** + **Professor approval queue** (SSO and institutional-ID matching not selected) |
| AI grading autonomy | **Suggest, professor validates** (default); optional auto-publish switch per assessment |

**Action taken:** Launched Explore agent on `/Users/eps/projects/aissam/smsgate` to extract stack, UI/design system,
deployment and code conventions. Findings recorded in Round 2b below.

## Round 2b — smsgate findings (Explore agent report)
Source: `/Users/eps/projects/aissam/smsgate` (no CLAUDE.md; conventions in `PROJECT_STATUS.md`, `README.md`, `docs/specs/2026-10-23-smsgate-design.md`).

- **Backend:** Go 1.26, stdlib `net/http` mux (no framework), pgx/v5, goose migrations, sqlc (queries in `internal/db/queries`,
  generated `internal/db/dbq`), argon2id passwords, coder/websocket. Packages under `backend/internal/<domain>`; entry `cmd/smsgate`.
  Migrations run at startup under an advisory lock. Tests `go test -race` against a real Postgres (`internal/testdb`).
- **Frontend:** React 19 SPA, Vite, TypeScript strict, TanStack Router + Query, npm, Node 22. Tests: Vitest + Testing Library.
  ESLint strict with `--max-warnings 0`; bundle budget 200 KB gzip JS / 40 KB CSS.
- **Infra philosophy:** Postgres is the ONLY infrastructure (no Redis/queue): `FOR UPDATE SKIP LOCKED` workers, LISTEN/NOTIFY, a sweeper goroutine.
  Env-only config with a complete `.env.example` enforced by a test. Small footprint (~200 MB backend).
- **Auth:** server-side sessions in httpOnly cookie, hashed tokens, middleware `RequireSession`. No roles and no org tenancy
  (every table has `user_id`) → LMS needs its own tenant/role model. No object storage, no i18n/RTL in smsgate → both are new work.
- **Deploy:** CapRover on one server; backend image distroless; web image nginx (serves SPA, proxies API same-origin, strict CSP/HSTS);
  GitHub Actions per service (path-filtered test → image to GHCR → deploy on `main`). No backups/monitoring beyond healthchecks.
- **UI:** Tailwind v4 only, no shadcn/UI kit; hand-built components in `web/src/ui/`; oklch tokens under `@theme` with
  `--color-*: initial`; semantic aliases (canvas/surface/border/fg); class-based dark mode set before first paint; Inter Variable;
  layered shadow tokens; snappy animations honoring reduced motion; a test fails the build on raw palette colors.
  Layouts: `AppShell`, `Sidebar`, `AuthLayout`, `PageHeader`. Existing code uses physical classes (`ml-*`) → RTL needs logical classes (`ms-*`/`me-*`).
- **API style:** plain REST/JSON; `/app/*` cookie routes, `/v1/*` API-key routes; `httpx.Handle` error wrapper.
- **User rules found in smsgate `PROJECT_STATUS.md`:** every decision configurable via env; plan-first with implementer + reviewer per task;
  ask before pushing / merging to main / touching CapRover or GitHub secrets / starting large work without an agreed plan;
  Tailwind-only, token colors only; never print or commit secrets; no `Co-Authored-By`/AI attribution in commits/PRs
  (**to confirm whether this also applies to the LMS repo** — it conflicts with this session's default attribution reminder).

**Implication:** adopt the smsgate stack and conventions for the LMS (Go + Postgres-only + React/Vite/Tailwind v4 hand-built UI),
adding: org tenancy + roles, S3-compatible/local-disk file storage, i18n fr/ar with RTL logical classes, PDF certificates, AI BYOK.

## Round 2c — Mid-turn user message (priorities)
- **User:** "the smsgate project is geared toward extreme performance and small performance footprint while maintaining modern and
  elegant ui/responsiveness, this should be your priorities too for this project"
- **Assistant:** Added section 2b (Guiding priorities). These now act as tie-breakers for stack, storage, AI, and feature-scope choices.

## Round 2d — Mid-turn user message (stack confirmed)
- **User:** "you can use same exact technologies"
- **Assistant:** Stack is now DECIDED: same technologies as smsgate — Go (stdlib `net/http`, pgx/v5, goose, sqlc, argon2id),
  PostgreSQL 17 as the only infrastructure, React 19 + Vite + TypeScript strict + TanStack Router/Query, Tailwind v4 hand-built `ui/` kit,
  Docker images (distroless backend, nginx web), GitHub Actions. Section 4 is no longer "candidate" for these items; only
  the new pieces (file storage, i18n/RTL, PDF certificates, AI adapter, tenancy model, deploy tooling) remain open.

## Round 3 — Open decisions the smsgate stack does not answer
| Question | Answer |
|---|---|
| File storage | **MinIO (S3-compatible)** — extra container; signed/direct uploads; portable to S3/R2. Note: costs RAM vs local disk, keep it as the one extra service and justify in design. |
| Deploy tool | **Decide later** — build Docker images only; choose CapRover vs Compose before the pilot |
| Commit/process rules | **Same as smsgate**: no Co-Authored-By/AI attribution in commits or PRs, ask before pushing / merging to main, plan-first with implementer + reviewer per task. (Overrides this session's default attribution reminder, per the user's own instruction.) |
| Tenancy | **Institution org, professors invited**: platform admin (the user) creates orgs and invites professors; each professor owns classes inside the org |

**Decisions derived:** `org_id` on all tenant tables; roles: platform admin, org admin, professor, student (plus assistant/co-supervisor later);
object storage behind a Go interface with an S3 client (MinIO in dev and prod); no deploy automation in the first plan phase.

## Round 4 — Content model, submissions, attendance, outside tracking
| Question | Answer |
|---|---|
| Content structure & release | **Class > Sections > Items**; release by **date/time window** AND by **prerequisite/progress**; **reusable course across classes** (author once, run in several classes/years). **Professor chooses per section/class** whether it opens by date window or by progress. |
| Submission types | **Auto-graded questions**, **written/open answers**, **file uploads (PDF, code, images)**; plus a **web editor with basic formatting and code visualization (syntax highlighting), no execution/tests** |
| Attendance anti-cheat | **Rotating QR + short code** (QR refreshes ~15–30 s, short-lived typed code, student must be logged in) |
| Outside-platform monitoring | **Ignore for now** (deferred; out of scope for v1) |

**Decisions derived:**
- Data model: `course` (reusable template) → `class` (a run, with students) → `section` → `item` (file/video/link/page/exercise/quiz/lab);
  release rule stored per section/item as `date_window | progress_rule | always`, with the progress rule referencing prerequisite items or a score threshold.
- Web editor: lightweight rich-text with code blocks and syntax highlighting (pick a small library; mind the bundle budget); content stored as sanitized structured JSON/HTML.
- Code execution/testing: explicitly out of scope.
- Attendance: server-issued rotating tokens (HMAC with time step) pushed to the projector page over WebSocket; student check-in validates token + session membership.
- Section 2 module G "outside the platform" is deferred; keep in-platform activity events (views, completions, submissions) since progression needs them.

## Round 5 — Rewards, AI providers, supervision, v1 scope
| Question | Answer |
|---|---|
| Certificates & rewards | **Points and leaderboard**, **badges for milestones**, **professor-defined rules** (PDF completion certificate was NOT selected — revisit; the original brief mentioned certificates) |
| AI providers (BYOK) | **Anthropic, OpenAI, Google Gemini, and an OpenAI-compatible endpoint** (configurable base URL) |
| Supervision modeling | **Two separate modules**: Projects/Internships and PhD each get their own screens and data model |
| v1 pilot scope | **Foundation + courses + materials**, **QR attendance**, **Quizzes and grading (manual + auto)**, **AI assist (BYOK)**, plus an **admin space to manage all system entities, especially orgs and the professor invite system** |

**Decisions derived:** v1 is large — supervision (projects, PhD), labs, certificates PDF are NOT in v1 unless re-added; flag the v1
size against the performance/footprint priority and propose slicing into milestones (see Round 6). Points/leaderboard should be optional per class.
AI provider layer: 3 native adapters + 1 OpenAI-compatible adapter behind one Go interface.

## Round 5b — Mid-turn user message (research request)
- **User:** "during architecture design choice, check the best practices in LMS world for universities and propose some of the best features to be included here"
- **Assistant:** Researching LMS best practices (Moodle, Canvas, Blackboard, Google Classroom, Open edX, etc.), standards (LTI, xAPI, SCORM, QTI,
  accessibility WCAG), and university needs; results and feature proposals recorded in Round 6 and in plan section 8.

## Round 6 — Research: LMS best practices and feature proposals
**Research caveat:** web results were mostly vendor blogs and conference papers; treat as indicative. Items marked (domain knowledge) are mine, not sourced, and need your confirmation.

**What the research says**
- Moodle vs Canvas: Canvas wins on ease of setup/UX (SpeedGrader with rubrics + inline comments), Moodle on gradebook depth (formula-based) and analytics; a 2023 Lehigh evaluation ranked Moodle first and Canvas last. Lesson: pair a Canvas-like UX with a Moodle-like flexible gradebook. ([comparison](https://www.wooclap.com/en/blog/canvas-vs-moodle/), [Lehigh](https://lehigh.atlassian.net/wiki/x/FgDBFQ))
- Standards: LTI 1.3 (tool launch + grade passback), QTI 3.0 (assessment portability; Canvas/Moodle/Brightspace import QTI), xAPI (activity tracking). ([overview](https://trainingindustry.com/wiki/learning-technologies/learning-tools-interoperability/), [QTI](https://ed.link/community/ims-question-test-interoperability-qti-specification))
- At-risk analytics: engagement data can flag at-risk students weeks early, but prior grades and consistency of activity predict better than raw clicks, and models transfer poorly across cohorts (so prefer simple, transparent rules over ML). ([study](https://papers.academic-conferences.org/index.php/ecel/article/view/3959), [best practices](https://repository.up.ac.za/handle/2263/50576))
- Exam integrity: educate first (honor pledge), question pools at least 2x the exam size and refreshed regularly, communicate privacy expectations; heavy proctoring raises student privacy concerns. ([ECU guide](https://ecu.teamdynamix.com/TDClient/1409/Portal/KB/Article/67536/Academic-Integrity-and-Online-Test-Administration), [OSU question banks](https://teaching.resources.osu.edu/examples/building-question-bank))
- Morocco: Moodle and Google Classroom dominate; obstacles are infrastructure, resistance to change, training. Apogee is the university enrollment system; I found no public API, so integration should be CSV import/export. No sources found on bandwidth or Arabic UI. ([review](https://lingua.econ.ubbcluj.ro/fisiere/arhiva/2025/2/3_Mohamed%20Karbout,%20Zahra%20El%20Aouri.pdf), [Apogee](https://datainforms.faraafrica.org/node/203364))

**Feature proposals** (filtered by the performance/footprint priority; full list in plan section 8). Presented to the user in Round 6 questions below.

## Round 6 — User selection
| Question | Answer |
|---|---|
| Best-practice features in v1 | **Class groups (cours/TD/TP)**, **speed grading + rubrics + gradebook**, **question bank pools + light exam integrity**, **autosave + CSV roster import** |
| Extras in v1 | **Teaching-assistant role + AI cost visibility**, **announcements + notifications + calendar**, plus a user addition: **real-time chat inside the app per class — class-level group chat and private messages between professor and student** (typed "bot class-level group chat"; interpreted as "both" — to confirm) |
| Not selected (→ post-v1) | Early-warning flags; audit log + data export/delete (note: a minimal audit log and privacy basics are still advisable for a student-data SaaS — to raise with the user) |
| Certificates | **No PDF certificates: badges and points only** (certificates dropped from the plan) |

**Decisions derived:**
- v1 scope now = M0–M4 + class groups, rubrics/speed grading/gradebook, question pools + light integrity, autosave + CSV roster import,
  TA role, AI cost visibility, announcements/notifications/calendar, per-class real-time chat (group + private professor↔student).
- Chat design implication: reuse the existing WebSocket hub + LISTEN/NOTIFY; messages in Postgres; no extra broker. Need rules: who can DM whom
  (professor↔student only), moderation/mute, retention, attachments via MinIO, unread counts, notification fallback by email/push.
- Points/badges/leaderboard are post-v1 (the user listed them as rewards but not in the v1 selection); certificates removed.
- v1 is now very large vs. the performance/footprint priority → recommend delivering in milestones (M0 → M4, chat after M1) with a demo each.

## Round 7 — Chat, grading rules, privacy basics, name, student auth
| Question | Answer |
|---|---|
| Chat scope | **Both: class group chat + private professor↔student** (students cannot DM each other; no AI bot in chat) |
| Grading rules | **/20 scale, pass at 10** (configurable per class); **normal + rattrapage sessions**; **weighted categories (CC, TP, exam)**. "Module = several elements (cours/TD/TP)" was NOT selected. |
| Audit log + data export/delete | **Yes, minimal in v1** (log grade changes, invites, role changes, exports; admin can export/delete a student's data) |
| Product name | **"Suggest a good name"** → suggestions below, pending user pick |

**Mid-turn user message (student auth):** "for students authentication it's optional but recommanded to link their google account and use it for auth
or optionally use a login, google auth should be primary option for students"
→ **Decision:** Students: **Google sign-in is the primary/recommended method** (OIDC); linking a Google account is optional but encouraged;
email+password login stays available as an alternative. Earlier Round 2 selection (invite link/class code + approval queue) still governs *joining* a class.
Implementation notes: Go OIDC code flow (`golang.org/x/oauth2` + ID-token verification, state/nonce/PKCE), account-linking by verified email,
Google-only accounts have no password until the user sets one, same server-side session cookie as smsgate. Open: professor auth (password/Google/both),
whether the org can restrict Google sign-in to institutional domains, requirement of verified email.

**Name suggestions** (domain/trademark availability NOT checked): **Hadir** (حاضر, "present", ties to attendance), **Kourassa** (كراسة, Moroccan
Arabic for notebook), **Dars** (درس, lesson, very short), **Fassl** (فصل, class/semester), **Qalam** (قلم, pen). Recommendation: **Kourassa** (warm, local, memorable) or **Dars** (short, works in fr/ar/en).
Branding stays in config/tokens so the name can change late.

## Round 8 — Name, professor auth, domain rule, rattrapage
| Question | Answer |
|---|---|
| Product name | **Kourassa** (كراسة). Domain/trademark availability still unchecked. |
| Professor auth | **Invite email, then password or Google** (both can coexist) |
| Student email-domain restriction | **Never restrict**: any Google/email account may register; the class approval queue is the only gate (no per-org domain setting) |
| Rattrapage final-grade rule | **Fully configurable per class**: best-of-two (default), rattrapage-replaces-exam, capped at pass mark |

**Decisions derived:** working name in code/config becomes `kourassa` (repo dir stays `lms`); org settings have no domain allow-list;
class grading config holds `scale`, `pass_mark`, `categories+weights`, `rattrapage_rule`.

## Round 9 — Notifications, AI language, roster import, VPS
| Question | Answer |
|---|---|
| Notification channels (v1) | **In-app (bell + unread counts)**, **email via SMTP**, **web push (PWA)**. SMS via smsgate not selected. |
| AI language | **Fixed per class** (each class sets one AI language: fr/ar/en) |
| Roster import | **CSV/XLSX with flexible column mapping** (upload → map columns such as CNE/Apogee ID, name, email, group → preview → invite/pre-register) |
| VPS size | **Small VPS, 2–4 GB RAM**: Go backend + Postgres + MinIO + nginx on one box; nightly `pg_dump` + MinIO sync to off-site storage |

**Decisions derived:** XLSX parsing happens server-side in Go (a small library; mind memory on large files; stream rows);
web push needs VAPID keys in env and a service worker; per-class `ai_language`; resource budget to document: backend ≲ 200 MB,
Postgres tuned for ~1 GB, MinIO single-node ≲ 300 MB; off-site backup target to choose (e.g. object storage bucket) with restore drill.

## Round 10 — Permissions, retention, org onboarding, process
| Question | Answer |
|---|---|
| Permission rules | **Professor sees only own classes**; **students see only their own data**; **platform admin sees everything (classes, students, contents, professors) but is strictly READ-ONLY** on anything affecting students/professors: cannot change grades, quizzes, exercises, etc. (user's words). TA scoped to chosen groups was NOT selected. |
| Retention | **Class deleted + 1 year** (archived data purged a year later; export before deletion; admin override) |
| Org onboarding | **Platform admin (user) creates all orgs and invites professors; professors cannot create or manage orgs.** (Supersedes the earlier idea that the first professor becomes org admin: no org-admin role for professors.) |
| Build process | **smsgate process**: written plan per milestone in `docs/plans`, one task at a time with implementer then reviewer, tests with each task, user approves milestone demos |

**Decisions derived:**
- Roles: `platform_admin` (global, read-only on academic data, full control of orgs/professor accounts/invites), `professor`, `ta` (per class; group scoping not required but harmless to keep optional), `student`.
  Unresolved: TA permissions scope and whether the platform admin can reset passwords / deactivate users (account administration is not "affecting grades", propose yes, logged).
- Read-only admin must be enforced server-side (separate middleware + tests asserting 403 on all mutating academic endpoints for `platform_admin`); admin reads are audit-logged.
- Org has no self-service admin; org settings (name, logo, academic calendar defaults) are edited by the platform admin only.
- Retention job: sweeper purges archived classes at `archived_at + 1 year`, with an export step.

## Round 10b — Mid-turn user message (real-time architecture)
- **User:** "use heavely websocket to guarantee a very responsive experience for notification/chat/event deriven approach"
- **Decision:** The app is **event-driven, WebSocket-first**. Design principles (to be detailed in the architecture spec):
  1. **One multiplexed WebSocket per client** (coder/websocket, same as smsgate's hub), authenticated by the session cookie at upgrade, strict origin check, heartbeats, per-connection rate limit and bounded send queue (slow consumers dropped, not buffered).
  2. **Topics**: `user:{id}` (notifications, DMs, grade released), `class:{id}` (announcements, chat, content release, calendar), `session:{id}` (live attendance), `attempt:{id}` (quiz timer/autosave ack), `grading:{id}` (AI grading progress), `admin:*` (read-only dashboards).
  3. **Domain events as the source of truth**: every mutation writes its change plus an event row in the **same transaction** (outbox); `NOTIFY` carries only the event id (payload limit 8 KB), the hub fans out to subscribed connections. Works across several backend instances without Redis.
  4. **Resume without loss**: events carry per-topic sequence numbers; on reconnect the client sends `last_seq` and the server replays from the events table; if the gap is too old, the client refetches via REST.
  5. **Frontend**: a single socket client updates the TanStack Query cache from events (optimistic UI, no polling); automatic reconnect with backoff and jitter; offline banner; REST remains authoritative for reads and writes except chat/presence/typing, which may send over WS.
  6. **Fallbacks**: web push and email for offline users; polling fallback if WebSockets are blocked by a network; mutations over REST keep authorization in one place.
  7. **Footprint check**: goroutine per connection ≈ a few KB, so thousands of concurrent connections fit the 2–4 GB VPS; the hub needs load tests (target to define, e.g. 2,000 concurrent connections, p95 event latency < 100 ms) and a connection-count metric.
- **Live features enabled:** attendance live view and instant check-in confirmation, chat with typing/presence/unread counts, notifications, content-release unlocks, quiz timer synchronization and autosave acknowledgements, AI grading progress, live gradebook updates.

## Round 11 — TA powers, AI keys, admin actions, chat rules
| Question | Answer |
|---|---|
| TA powers | **All four**: take attendance, grade submissions, post and moderate chat, **edit content and quizzes** |
| AI key storage | **Per professor (encrypted) with optional org default key** set by the platform admin |
| Platform-admin account actions | **All four, all logged**: deactivate/reactivate professors, reset password/re-send invite, **read-only impersonation**, merge/delete duplicate student accounts |
| Chat rules | **Text + images/files via MinIO; professor (and TA) can delete messages and mute students; report button; chat switchable off per class** |

**Decisions derived / things to flag:**
- TA is powerful (can edit content and quizzes): the professor owns the class and can grant TA powers individually per TA; grading by a TA can still require professor validation (per-class setting). Default recommendation: all four enabled, each toggleable per TA.
- Tension to resolve: platform admin is read-only on academic data, yet may **merge/delete duplicate student accounts**, which does touch student data. Rule: merge/delete moves or removes accounts only, never edits grades/submissions; merge must preserve all records (re-point to surviving account) and require a confirmation + audit entry. Read-only impersonation must hard-block all writes server-side.
- AI key resolution order: professor key → org default key → AI disabled. Keys encrypted with an env master key (AES-GCM), shown only as last-4; org-default usage attributed to each professor for cost visibility; per-professor monthly cap optional.
- Chat: attachments reuse the MinIO upload path with size/type limits and virus-scan deferred; message deletion keeps an audit tombstone; mute stored per class member.

## Round 12 — Look & feel, attendance rules, quiz rules, landing page
| Question | Answer |
|---|---|
| Visual direction | **Calm and academic, deep teal/blue brand**: clean surfaces, soft shadows, warm neutral ink, dark mode (smsgate token system, new brand scale) |
| Attendance edge cases | **All four**: late window (per session), excused absences with justification upload and professor approval, manual correction by professor/TA with reason (logged), threshold alerts (student + professor) |
| Quiz rules (v1) | **All four**: open/close window + server-enforced time limit; multiple attempts with best/last/average policy; per-student time extension; question-by-question or all-at-once navigation (optional no-backtracking) |
| Landing page | **Simple landing page**: one static page (fr/ar) describing Kourassa, with a contact form for institutions (in v1) |

**Decisions derived:**
- Brand tokens: oklch `brand` scale in teal/blue, semantic aliases unchanged from smsgate's structure; `tokens.test.ts` guard reused.
- Attendance statuses: `present | late | absent | excused`; session has `late_after_minutes`; justification entity with file (MinIO) and review state; threshold config per class.
- Quiz engine: attempt row holds `started_at`, `deadline_at` (server clock; WS pushes timer sync), `extension_seconds` per student, attempts-allowed, scoring policy; autosave acks over WS.
- Landing page: static, light (no heavy assets), served by the nginx web image; contact form posts to a rate-limited endpoint that sends email via SMTP (needs spam protection without heavy third parties, e.g. honeypot + rate limit).

## Round 13 — Post-v1 modules, backups, domain
| Question | Answer |
|---|---|
| Projects/Internships (post-v1) | **Goals and milestones with deadlines**, **meetings with agenda and minutes**, **versioned report submissions with feedback**. Defense planning/jury grading NOT selected. |
| PhD (post-v1) | **Thesis stages and yearly progress reports**, **deliverables: publications and conferences**. Co-supervisors/committee and training hours NOT selected. |
| Backups / domain | **Nightly encrypted backups to an off-site S3-compatible bucket**; **domain decided later** (before the pilot) |

Kept as two separate modules (Round 5). Note: a PhD student almost always has more than one supervisor in practice; consider a minimal `co_supervisor` link even though not selected — to raise later, not assumed.

## Round 13b — Mid-turn user message (snappiness is the product)
- **User:** "in smsgate the experience feels snapy and smooth because frontend is so fast and backend is also fast and the use of websocket , i want to replicate this"
- **Decision:** Snappiness is a first-class, testable requirement, not a nice-to-have. Playbook (proposed targets in brackets, to confirm):
  - **Frontend:** route-level code splitting with prefetch on hover/focus/intent; heavy libs lazy-loaded (rich-text editor, XLSX parsing UI, QR scanner/renderer, charts) so the core bundle keeps smsgate's budget (200 KB gzip JS / 40 KB CSS for the app shell, separate budgets for lazy chunks);
    optimistic updates; TanStack Query cache patched by WebSocket events (no refetch storms); skeletons that match final layout (no layout shift); virtualized long lists (rosters, chat, gradebook); service worker caches the app shell for instant repeat loads; hashed immutable assets with long cache; brotli in nginx; no web-font blocking (Inter Variable subset incl. Latin; Arabic font strategy needs choosing, system Arabic font or a lightweight subset).
  - **Backend:** sqlc prepared queries, indexed access paths designed with each table, keyset pagination, no N+1 (review checklist item), tuned pgx pool, small JSON payloads, `GOMEMLIMIT`, graceful shutdown; hot paths (check-in, autosave, chat send) kept to a single round trip and a single transaction.
  - **Real time:** as in Round 10b; the UI reacts to server events within one frame of arrival; check-in and chat feel instant via optimistic UI reconciled by the server ack.
  - **Targets [proposed]:** simple API reads p95 < 50 ms server-side; WS event delivery p95 < 100 ms; attendance check-in confirm < 300 ms end to end; LCP < 1.5 s and INP < 100 ms on a mid-range phone over 4G; core JS within the budget above.
  - **Enforcement in CI:** bundle-budget check, Lighthouse CI on key pages (login, class home, quiz), a k6 (or Go) load test for the WS hub and check-in endpoint with documented results, and a PR checklist (no N+1, no unbounded lists, no blocking work on the request path).

## Round 14 — Perf targets, Arabic font, co-supervisor
| Question | Answer |
|---|---|
| Performance targets | **Looser: goals, not CI gates.** Track and report them (bundle budget stays as in smsgate), but builds do not fail on the latency/LCP/INP numbers. |
| Arabic font | **Self-hosted subset of one Arabic font** (~30–60 KB woff2), loaded only when the UI language is Arabic |
| PhD co-supervisor | **Yes, minimal**: optional second supervisor who can view and comment |

**Decisions derived:** the Round 13b "enforcement in CI" list is softened: keep the bundle-budget check (smsgate precedent); Lighthouse CI and load tests
become reporting tools run per milestone, with results documented, not blocking. Pick the Arabic font at M0 (candidates: Noto Sans Arabic, IBM Plex Sans Arabic, Cairo).

## Round 15 — Choosing next design areas
| Question | Answer |
|---|---|
| Next design areas to dig into | **Data model + multi-tenancy rules**, **security review points**, **WebSocket protocol + event model** (deploy/CI/testing strategy not selected for now) |
| Draft M0 task plan now? | **Not yet, keep interviewing** |

## Round 16 — Data model, security, WS interview
| Question | Answer |
|---|---|
| Tenant isolation | **App-level `org_id` + cross-tenant tests** (no RLS): every sqlc query takes explicit org scope; a test suite proves no cross-org reads |
| Identity vs orgs | **Global for professors, per-org for students**: one professor login spanning orgs; student accounts bound to a single org |
| QR token security | **HMAC time-step token with 1-step grace**; **session roster gate** (only enrolled students of the class/group); **flag suspicious patterns** (review, not block). "One check-in per student + rate limits" was NOT selected. |
| WS write path | **Also check-in and quiz autosave over WebSocket** (in addition to chat/typing/presence); everything else REST with events pushed back |

**Decisions derived and points to flag:**
- Student accounts per org: unique key `(org_id, email)` and `(org_id, google_sub)`; the same Google identity may exist as separate student accounts in different orgs (login must pick/route the org, e.g. via class invite link or org subdomain/slug). Interaction with the platform-admin "merge duplicate student accounts" action: merging only within the same org.
- Professor accounts are global with `org_memberships`; each professor class lives in one org; a professor in two orgs has two workspaces and a switcher. The platform admin is a separate global role.
- Hot-path writes over WS require: per-message idempotency keys (client-generated UUID), server ack with the stored result, authorization re-checked per message from the session/membership (not trusted from connection state alone), per-connection rate limits, and the same service-layer functions as REST so rules live in one place.
  Although "one check-in per student + rate limits" was not selected, idempotent check-in and basic wrong-code throttling are implied by the WS write path and I am treating them as required, not optional (flagging this explicitly).
- Quiz autosave over WS: answers carry `attempt_id`, `question_id`, `rev` (monotonic per answer) so out-of-order/late packets are ignored; server rejects writes after `deadline_at`; final submit is a REST call with the last revision map for verification.
- Suspicious-pattern flags (many check-ins from one IP/device, timing outliers) are advisory entries on the session for professor review.

## Round 17 — Org routing, sharing, quiz edge cases, event retention
| Question | Answer |
|---|---|
| Student → org routing | **Via invite link/class code**: joining fixes the org; later logins resolve by Google/email identity, with a picker only if the same identity exists in several orgs |
| Sharing courses / question banks | **Private by default; share with named professors** (read/copy or co-edit); no org-wide library in v1 |
| Quiz disconnect/deadline | **Timer keeps running; auto-submit at the server deadline**; student can resume after reconnect while time remains |
| Event retention | **Short replay window (~7 days) + separate long-term audit log** (grades, invites, roles, exports, impersonation) |

**Decisions derived:** login resolution by identity across orgs (`students` lookup by email/google_sub returns 0..n org accounts); co-edit sharing needs a `course_collaborators`/`bank_collaborators` table with `read|copy|edit`;
auto-submit is performed by the sweeper at `deadline_at + small grace (config, default 0–5 s)` using the last autosaved revision per question, then WS pushes the result;
`events` table pruned by the sweeper after the replay window; `audit_log` append-only, indexed by org/actor/target, not pruned by the sweeper.

## Round 18 — Question types, rubrics (partial answers; user asked for clarification)
| Question | Answer |
|---|---|
| v1 question types | **All four groups**: single/multiple choice + true/false; numeric + short text; matching + ordering; fill-in-the-blanks/cloze. **User added: code and long essay** (answers typed in the web editor; code is highlighted but NEVER executed; essay/code are graded manually or by AI suggestion with a rubric). |
| Rubric scoring | **User asked for an explanation** (given in chat: criteria with level descriptors vs checklist vs free-form; rubric with levels is also the best guide for AI grading). Answer pending. |
| Impersonation safeguards | Not answered (interrupted); re-asked. |
| BYOK key protection | Not answered (interrupted); re-asked. |

**Decisions derived:** question type enum: `single, multiple, true_false, numeric, short_text, matching, ordering, cloze, essay, code`.
Auto-gradable: all except `essay` and `code` (manual/AI-suggested with rubric). Short-text normalization must handle case, accents and Arabic diacritics/letter variants.
Partial credit configurable per question for multiple, matching, ordering, cloze.

## Round 19 — Rubrics, impersonation, key protection (re-asked after clarification)
| Question | Answer |
|---|---|
| Rubric style | **Criteria with level descriptors** (grid of criteria, levels with points and text; click a level, override points, comment; reusable; used as the AI grading guide) |
| Impersonation safeguards | **Hard read-only mode** (all REST writes and WS writes blocked server-side) + **reason required, audit entry, visible banner**. Notifying the user and auto-expiry were NOT selected. |
| BYOK key protection | **Encrypted with env master key, no rotation in v1** (AES-GCM, decrypt only server-side when a job runs, API returns last-4 only; store a `key_version` column anyway so rotation can be added later without a schema change: flagged as a cheap safeguard, not a scope change) |

**Decisions derived:** `rubric(id, owner, title)` → `rubric_criterion(points_max, order)` → `rubric_level(points, description)`; a graded submission stores per-criterion chosen level + points override + comment;
impersonation session = a server-side session flag `impersonating_by`, enforced by one middleware for REST and in the WS write dispatcher, covered by tests; no user notification and no auto-expiry (both can be added later cheaply; the notification omission is worth revisiting for CNDP transparency).

## Round 20 — Gradebook rules, publication, rounding, WS topics
| Question | Answer |
|---|---|
| Missing grades | **Count as 0 once the deadline passes** (excluded before; excused items excluded; professor can override per student) |
| Grade visibility | **Draft until published**; **class statistics shown** (average, median, distribution next to own grade); **per class, the professor chooses automatic or manual release** (user's words: "professor can choose per class to release automatically or manually"). "Show rubric levels and comments" was NOT selected. |
| Precision/rounding | **Store exact, display 2 decimals on /20**; final module grade rounded by a configurable rule |
| WS topic access | **Server-driven subscriptions only**: the server subscribes each connection to topics the user is entitled to (own user, own classes), re-evaluated on membership change; clients cannot request arbitrary topics |

**Decisions derived / to flag:**
- Class setting `grade_release: manual | auto` (auto = release when an assessment is fully graded/auto-graded or at close; manual = professor publishes per assessment or in bulk).
- Open point: since rubric display was not selected, I assume students see their total and the professor's written feedback, and per-criterion rubric levels only if the professor enables it per assessment (small toggle). Flagged for confirmation.
- Class statistics must never expose individual peers; for tiny classes (< ~5 graded) hide distribution to avoid identification (suggested rule).
- Subscription set recomputed on join/approve/remove/role change; membership change events trigger the hub to add/remove topics live for open connections.
- Gradebook computation: weighted average over categories, normalized by weights of counted items, drop-lowest optional per category, exact storage (numeric/decimal), formatting only at display.

## Round 21 — Student grade view, attendance stats, rate limits, WS envelope
| Question | Answer |
|---|---|
| Student view of a published grade | **Total + feedback; per-criterion rubric detail optional per assessment** (professor toggle) |
| Attendance stats | **All four**: per-session roster with live status; per-student totals and rate per group; export CSV/XLSX + printable sheet; absence trend chart (chart library lazy-loaded) |
| Rate limits | **Sensible env-configurable defaults, tuned during the pilot** (e.g. login 10/min/IP, wrong check-in code 5/min/student, chat 20 msgs/10 s/user, AI calls per professor per hour) |
| WS envelope | **JSON with `type`, `topic`, `seq`, `id`, `v`**; protocol version negotiated at connect; binary possible later if profiling demands |

**Decisions derived:** chart library must be small and lazy-loaded (or hand-rolled SVG sparkline/bar charts to honor the bundle budget — prefer hand-rolled given smsgate's budget stance);
XLSX export server-side streaming; printable sheet via print stylesheet (no PDF engine, consistent with certificates being dropped);
WS handshake: `GET /app/ws?v=1`, session cookie auth, origin check; messages `{v, type, topic, seq, id, ts, data}`; client→server messages carry `id` for idempotent ack `{type:"ack", id, ok, error?}`.

## Round 22 — What next?
| Question | Answer |
|---|---|
| Next step | **Keep interviewing** (not yet: data-model/API/WS spec draft, M0 task plan, or implementation) |

## Round 23 — Media, time, deploy, testing
| Question | Answer |
|---|---|
| Video and large files | **Embed external videos (YouTube/Vimeo/Drive links)** only. Direct video upload, MinIO file upload with size limits, and per-org storage quota were NOT selected. |
| Time and calendar | **Store UTC, display in org time zone (Africa/Casablanca)**; **academic year and semesters per org**; **weekly timetable** for sessions (recurring slots pre-create attendance sessions and calendar events). Hijri display NOT selected. |
| Deploy tool | **CapRover, like smsgate** (supersedes "decide later"; MinIO and Postgres as CapRover apps, GitHub Actions → GHCR → `caprover deploy` on `main`, asking before pushes/merges per the smsgate rule) |
| Testing | **All four**: Go tests against real Postgres (smsgate style, incl. cross-tenant and read-only-admin suites); Vitest + Testing Library for the UI; WS protocol tests (resume, idempotency, topic authorization, slow consumer); Playwright end-to-end smoke tests |

**Decisions derived / to flag:**
- Video: items of type `video` store a URL and render a sandboxed embed (privacy-friendly embed domains, e.g. youtube-nocookie; CSP `frame-src` allow-list from env). No video storage or transcoding at all.
- **Flag (uploads):** "MinIO file upload with size limits" was not ticked, but earlier decisions need file uploads (course documents/slides, file submissions, report/lab files, chat attachments, absence justifications). I am treating document/image/archive uploads as still IN scope, with env-configurable per-file size and type limits (defaults to propose, e.g. 25 MB) and a per-org usage counter visible to the platform admin; hard per-org quotas and video upload remain out. Please correct if you intended no uploads at all.
- Time: all `timestamptz` in UTC; org has `timezone` (IANA, default `Africa/Casablanca`); deadlines and QR session windows are computed server-side; the UI formats in the org zone (not the browser's); tests must cover the Ramadan clock shift.
- Structure: `academic_year` → `semester` (per org); `class` belongs to a semester (archive/purge by semester); `timetable_slot(class/group, weekday, start, end, room)` generates sessions and calendar events (generation window rolling, created by the sweeper).
- CapRover: needs a `captain-definition` per service (as in smsgate), env-only config, MinIO/Postgres persistence volumes, and the off-site backup job; WebSocket support must be enabled on the CapRover app and nginx proxy (upgrade headers, long read timeout).
- Playwright adds a heavy dev/CI dependency: keep it to a handful of critical journeys (login, join + approve, QR check-in, take quiz, publish grade) and run only in CI or on demand, not on every commit locally.

## Round 24 — Uploads, message language, student profile, specs to write
| Question | Answer |
|---|---|
| Uploads | **Yes: documents, images, archives only** (env-configurable per-file size/type limits, no video upload, per-org usage visible to the platform admin; no hard quota) |
| Email/push language | **Recipient's UI language** (fr/ar templates, French fallback) |
| Student profile data | **All four**: institutional ID (CNE/Apogee), group assignments + filière/level, profile photo, phone number (optional, no SMS in v1) |
| Specs to write next | **All four**: data model, REST API surface, WS topic/event catalog, M0 task plan → written as sections 9–12 above this log |

**Decisions derived:** photo is resized client-side (e.g. 256 px, WebP) before upload to avoid server image processing; phone is optional and collected only if the org/professor needs it, with a privacy note (CNDP consent text to be reviewed with a legal source); `student_profiles` holds the institutional ID unique per org.

## Round 25 — Specs drafted (sections 9–12); awaiting the user's review
Next: the user reviews sections 9–12; corrections go into the specs; then keep interviewing or start implementation on their word.
The user declined the "how do you want to proceed" question (wanted to clarify; no answer given) and instead sent the message below.

## Round 26 — Expert reviews requested (PM + tech lead)
- **User:** "create 2 agents which one will act a expert lms project manager with 10 years experience and the other as a tech lead with technical experience of 10 years in development and system architect, let them read this plan and come up with most critical things that need to be decided on by me before creating anything"
- **Assistant:** Launched two read-only reviewer agents in parallel: (1) LMS project manager, 10 years (scope vs capacity, pilot criteria, adoption, compliance, operations, sustainability);
  (2) tech lead / system architect, 10 years (outbox/WS design, single-VPS risk, tenancy, identity, AI/BYOK risks, data model defects). Their findings will be recorded in Round 27 and turned into decisions for the user.

## Round 27 — Reviewer findings

### 27a. LMS project manager (10 years) — top decisions for the owner
1. **Pilot definition and kill criteria:** no pilot size, semester or success metric. Options: 3 professors/1 institution/1 semester; 5–8 across 2 institutions; own classes only. Recommend 3 professors first, then widen after a clean month; fix 3–4 numbers up front (classes live, % sessions via QR, weekly active students, incidents) and a go/stop date.
2. **v1 scope vs capacity:** v1 (M0–M4 + chat, push, calendar, timetable, TAs, rubrics, 10 question types, 4 AI providers) is very large; 14 M0 tasks before user value; chat competes with WhatsApp and adds moderation liability. Recommend a "pilot-v1": M0, M1, QR attendance, auto-graded quizzes, manual gradebook; defer chat, push, AI, essay/code, timetable, TA permissions to v1.1. Attendance first as the day-one hook (Round 2 had moved it later).
3. **Data-protection posture (Law 09-08/CNDP):** who is the data controller, CNDP declaration, cross-border transfer to foreign AI providers, student consent, host location; impersonation without user notice (Round 19). Recommend minimal data in the pilot + CNDP declaration; DPA with institutions before a second one; Morocco/EU host; AI off by default and disclosed.
4. **Institutional sanction and the owner's position:** public-university employee, no IT/dean approval, IP ownership or conflict-of-interest statement; platform admin can read colleagues' grades. Recommend written approval for the home institution and a short ownership statement.
5. **Official vs advisory grades, Apogee/Massar:** no Apogee API → double entry. Recommend Apogee-format CSV grade export and a rule that Apogee is the system of record.
6. **Exam-day policy:** single 2–4 GB VPS, 24 h backup RPO, no monitoring, yet timed auto-submitted quizzes. Recommend no summative exams in the pilot (low-stakes CC with paper fallback), block deploys during exam periods, and make a load test with real class sizes (200–400) a hard gate (conflicts with Round 14 "goals, not gates").
7. **Support and operations:** nobody named for incidents, no SLA/status page. Recommend a named backup person, published support hours, a written restore drill.
8. **Adoption, migration, training:** colleagues use Moodle/Classroom/WhatsApp/Excel; no import path except roster CSV; recommend roster CSV + Excel gradebook import, a 30-minute training and one-page student guide, and one clear "better than Moodle" story (QR attendance + cours/TD/TP, /20, rattrapage).
9. **AI academic rules:** Round 2 allowed an auto-publish switch, contradicting "professor validates"; fr/ar essay grading unvalidated. Recommend defer AI for the pilot or suggestions-only with a student AI-use notice; remove auto-publish.
10. **Ownership, cost, sustainability:** no cost model, legal entity or exit plan. Recommend free self-funded pilot with a fixed end date and a data-export promise; decide the entity question before a second institution.

**Plan gaps/contradictions the PM found (to fix):** (a) audit log/data export are in v1 in section 0 (Round 7) but still post-v1 in section 5/Round 6; (b) section 4 says deploy tool "TO CONFIRM" while Round 23 chose CapRover; (c) Rounds 2d/3/5 still list org admin role and PDF certificates, removed later; (d) platform admin "strictly read-only" (Round 10) vs merge/delete/impersonation (Rounds 11, 19), and phone/photo collected (Round 24) with no consent text/CNDP step; (e) domain and Google OAuth consent-screen setup still open though student login and invite emails depend on them.

### 27b. Tech lead / system architect (10 years) — top risks and decisions
1. **Single VPS, SPOF, backup RPO:** the memory budget does not add up (backend ~200 MB + Postgres ~1 GB + MinIO ~300 MB + CapRover/Docker/nginx ~400 MB + OS ≥ 2 GB); nightly dumps = up to 24 h of grades/attempts lost; a CapRover deploy restarts the only instance and drops all sockets (a deploy mid-exam is a disaster). Recommend 4 GB minimum + WAL archiving (pgBackRest/wal-g to S3), a deploy freeze keyed to assessment windows, monthly restore drills; treat 2 GB as unsupported.
2. **Realtime core (`topic_seq` + NOTIFY):** `UPDATE topic_seq … RETURNING` holds a row lock until commit, so every check-in on `session:{id}` and every message on `class:{id}` serializes, and transactions touching two topics in different orders can deadlock; NOTIFY at commit takes a database-wide lock on the notify queue. The reviewer also reports that **smsgate's hub (`realtime/hub.go`) is wake-and-pull per device (NOTIFY carries ids, resync after a LISTEN outage) with no topic seq, replay log or server-driven subscriptions**, so those parts are NEW work, not reuse (reported by the reviewer; to verify at M0). Recommend seq only for `class` and `user` topics; attendance/attempt/token traffic ephemeral or per-row; coalesce NOTIFY per transaction; load-test 300 simultaneous check-ins before building more.
3. **v1 size vs a small team:** 10-type quiz engine, gradebook with rattrapage, chat with DMs/files, web push, 4 AI providers, XLSX import, RTL, PWA, landing page, impersonation, Playwright. Recommend cut to M0, M1, M2 and a lite M3, attendance first; defer chat, push, AI to v1.1; one OpenAI-compatible AI adapter (Gemini/Anthropic expose compatible endpoints); 4 question types, no pools at first; do not build the events core before attendance needs it.
4. **Tenant isolation by `org_id` only:** the plan's own tables mostly lack `org_id` (defect), the real exposure is IDOR inside an org (student reading another student's attempt). Recommend `org_id` everywhere with composite FKs `(class_id, org_id)` plus RLS (`SET LOCAL app.org_id`) as a backstop, one `authorize(actor, class)` choke point and an IDOR test per endpoint. (Reverses the Round 16 choice of no RLS.)
5. **Exam integrity:** `assessment_items` points at a live `question_id`, so a TA editing a bank question silently changes started/graded exams; `deadline_at` must be `min(started + limit + extension, closes_at)`; 300 auto-submits hit at once at the deadline; autosave needs debounce and idempotency on `(attempt, question, rev)`; sweeper needs ≤ 1 s precision. Recommend snapshotting question JSON into the attempt at start and batched auto-submit jobs.
6. **Identity, merge, "read-only" admin:** per-org students + roster pre-registration + Google linking by email will create duplicates; auto-linking an unverified email is account takeover; merging two accounts in the same class (with attempts/grades) has no algorithm; admin can reset a professor's password and then act as them (read-only is policy, not a boundary); read-only impersonation must also block "read" endpoints that write (`chat_reads`, `notification.read`, lazy attempt start). Recommend `roster_entries` claimed by institutional ID with professor approval, no auto-link before email verification, a WS/REST write allow-list for impersonation, and stating plainly that the admin is trusted.
7. **BYOK and AI grading:** user-supplied `base_url` is an SSRF into Postgres/MinIO/CapRover (block private IPs, pin resolved address); essays can inject "give 20/20" (auto-publish unsafe); org-default key lets one professor drain the budget; student text to a US provider raises CNDP cross-border questions; master key sits in the same CapRover env as the DB. Recommend suggestions only with output clamped to rubric levels, mandatory caps, pseudonymised prompts, ciphertext bound to its owner via AES-GCM AAD, never auto-publish essay/code.
8. **MinIO vs local disk:** MinIO costs RAM and adds a backup-consistency problem for a documents-only pilot (reviewer also says MinIO community edition may be in maintenance mode: verify). Recommend a Go `Store` interface with a local-disk implementation first (served via nginx X-Accel), S3 later. (Contradicts the Round 3 choice and aligns with the footprint priority.)
9. **Client reality:** in-app QR scanning needs a lazy library (iOS lacks BarcodeDetector); iOS web push only for installed PWAs; hand-built Modal/Select/Drawer to WCAG 2.2 AA is costly; the real cheating route is relaying the QR over WhatsApp. Recommend the QR encoding a deep-link URL (native camera opens the app, login redirect), device-binding flags, iOS push best-effort with email fallback, headless primitives or native `<dialog>`.
10. **Retention, audit, time zones:** audit `meta` with PII never pruned conflicts with erasure; events copy chat/grade payloads for 7 days; backups outlive purges; Ramadan moves Morocco to UTC+0 and a tzdata baked at build time lags. Recommend IDs only in audit, embed `time/tzdata` and refresh before Feb 2027, pre-materialize sessions as editable UTC rows.

**Defects the tech lead found in sections 9–11:** (1) §9 claims `org_id` on every tenant table but `class_groups`, `class_members`, `attendance_*`, `attempts`, `grades`, `chat_*` lack it; (2) §11 `session:{id}` sends `attendance.token` "projector only" yet also to checked-in students, and it gets a seq and 7-day storage; (3) no `session[normal|rattrapage]` on assessments/grades/categories, `grade_overrides` has no key, stored `module_results` is derived and can go stale; (4) idempotent WS writes are required but there is no dedupe storage (`chat_messages` lacks a `client_id` unique key); (5) §0 "Open", §3 and §4 are stale (§4 says RLS optional, Round 16 says none; Round 2 auto-publish AI conflicts with Round 19).

### 27c. Consolidated: decisions the owner must make before anything is built (ranked; both reviewers agree on 1–3)
1. **v1 scope cut and order** (PM #2, TL #3): pilot-v1 = M0 + M1 + QR attendance + auto-graded quizzes + manual gradebook; chat/push/AI/essay-code/timetable/TA-permissions deferred to v1.1; attendance first.
2. **Exam policy + hosting resilience** (PM #6, TL #1): summative exams allowed in the pilot or not; VPS 4 GB + WAL archiving; deploy freeze; load test as a hard gate for hot paths.
3. **Pilot definition and kill criteria** (PM #1): size, duration, 3–4 success numbers, go/stop date.
4. **Data protection and institutional sanction** (PM #3, #4): data controller, CNDP declaration, consent text, hosting country, written approval, IP ownership; AI off by default and disclosed.
5. **Realtime design simplification** (TL #2): seq only for class/user topics; ephemeral attendance/attempt traffic; coalesced NOTIFY; verify smsgate reuse claim.
6. **Storage: MinIO vs local disk** (TL #8) — reverses a prior user choice.
7. **Tenant isolation: add RLS backstop and `org_id` everywhere** (TL #4) — reverses a prior user choice.
8. **Identity model: roster claim + no auto-link before verification; merge rules; admin trust** (TL #6, PM #4).
9. **AI scope and safety: suggestions only, no auto-publish, SSRF/injection controls, caps, pseudonymization** (TL #7, PM #9).
10. **Exam integrity mechanics: question snapshot at start, deadline formula, batched auto-submit** (TL #5) — mostly a design fix, owner only needs to confirm.
11. **Official grades vs Apogee, ownership/cost/support/adoption** (PM #5, #7, #8, #10).
12. **Client details: QR as deep-link URL, iOS push best-effort** (TL #9) and **retention/audit/time-zone details** (TL #10) — design fixes to confirm.

Plan-file cleanups owed after the owner decides: fix stale sections 0/3/4/5/6, the §9 `org_id` and `rattrapage session` gaps, the §11 token delivery rule, add idempotency dedupe storage, and reconcile Round 2/3/5 leftovers.

## Round 28 — Owner decisions on the reviewers' findings
| Question | Answer |
|---|---|
| Pilot scope cut | **Pilot-v1 slim, attendance first**: M0 foundation, classes + materials, QR attendance, auto-graded quizzes, manual gradebook. Chat, push, AI, essay/code, timetable and TA permissions move to **v1.1** (after the pilot). Supersedes the large v1 in section 0 and section 5. |
| Summative exams in the pilot | **Yes, no extra hardening.** Both reviewers advised against (single small VPS, 24 h backup RPO, deploy restarts drop all sockets). Risk accepted by the owner; cheap safeguards re-offered in Round 29. |
| File storage | **Keep MinIO as decided** (reviewer's local-disk-first recommendation declined). Mitigation to keep: the Go `Store` interface, MinIO included in the backup drill. |
| Tenant isolation | **`org_id` on every table with composite keys + Postgres RLS backstop** (`SET LOCAL app.org_id` per transaction). **Reverses Round 16** (which chose app-level only). |

**Decisions derived:**
- Scope: the v1.1 list (chat, web push, AI assist, essay/code question types, timetable generation, TA permission granularity) is parked, not dropped; their tables/endpoints/WS topics in sections 9–12 are marked v1.1 and not built in the pilot. Quizzes in the pilot: auto-graded types only (`single, multiple, true_false, numeric, short_text`, others later); manual gradebook (categories, /20, rattrapage config) stays; speed grading/rubrics: to confirm whether they stay in the pilot (without essay/file grading they have little use).
- Roles in the pilot: `platform_admin`, `professor`, `student`; `ta` simplified or deferred (to confirm).
- Isolation: every sqlc query runs in a transaction that sets `app.org_id` (and `app.account_id`/role where needed); RLS policies on all tenant tables; composite FKs `(class_id, org_id)`; platform_admin reads use a distinct read-only DB role/policy path; tests: RLS on/off parity, cross-tenant, IDOR per endpoint. This makes the "no cross-org" guarantee two-layer, at a small query overhead (to measure).
- Exams risk (owner-accepted): documented in the plan as an accepted risk with an incident procedure (what happens if the server fails mid-exam: paper fallback, extended window, restore from last backup); see Round 29 for the cheap safeguards.

## Round 29 — Safeguards, pilot definition, data protection, realtime
| Question | Answer |
|---|---|
| Cheap exam safeguards (deploy freeze, pre-exam backup, load test, incident runbook) | **No selection made** (question skipped). Recorded as: none committed yet; re-confirm in Round 30. |
| Pilot definition | **5–8 professors across 2 institutions** (wider than the reviewers' recommended 3 professors/1 institution). Success metrics and go/stop date NOT yet set. |
| Data-protection steps | **Only: "make photo and phone optional."** CNDP declaration, dean/IT written approval and a consent/privacy text were NOT selected (reviewer-flagged risks left open). |
| Realtime simplification | **Accepted**: seq + replay only for `class` and `user` topics; attendance/attempt traffic ephemeral or per-row (resume via REST state fetch); one NOTIFY per transaction |

**Decisions derived / flags:**
- Pilot across 2 institutions means org onboarding, per-org isolation (RLS) and cross-institution data-protection exposure are exercised from day one; support load on the owner is higher; a second institution makes the "data controller / DPA" question real (PM #3). Flagged, not blocking.
- Profile photo and phone are optional fields (nullable, off by default in forms, not required for any flow); roster matching uses institutional ID/email only.
- Realtime: `events`/`topic_seq` only for `class:{id}` and `user:{id}`; `session:{id}` carries ephemeral broadcasts (rotating token, live roster deltas) without storing events; attempt autosave acks are direct replies; the attendance roster is read via REST on reconnect. Update §9/§11 accordingly (token delivered only to the projector/owner connection, never stored, never to students).

## Round 30 — Skipped safeguards, identity, exam mechanics, Apogee
| Question | Answer |
|---|---|
| Exam safeguards and consent/CNDP steps | **"None of these, record as accepted risk."** No deploy freeze, no pre-exam backup, no incident runbook, no consent text, no CNDP declaration committed. |
| Student matching | **Join by code/link + approval queue + match to roster by institutional ID** (email auto-link only after verification) |
| Exam mechanics | **Yes, both**: snapshot questions into the attempt at start; `deadline_at = min(start + time_limit + extension, window_close)`; batched auto-submit jobs |
| Official grades vs Apogee | **Advisory + Apogee-format CSV export** (Apogee always wins) |

**Accepted-risk register (owner decisions against reviewer advice; to revisit before the second institution goes live):**
1. Summative exams on a single small VPS without hardening, safeguards or runbook (TL #1, PM #6).
2. No consent/privacy text, no CNDP declaration, no written institutional approval (PM #3, #4), with a pilot spanning 2 institutions.
3. MinIO kept despite the footprint cost (TL #8).
4. Pilot size 5–8 professors/2 institutions instead of 3/1 (PM #1); success metrics and go/stop date not set.
Note for the owner: items 1–2 are the ones with legal or reputational consequences if something goes wrong; the mitigations are small (hours) and can be added at any time.

**Decisions derived:** `roster_entries(id, org_id, class_id, institutional_id, name, email, group, claimed_by NULL, state)`; on join the student enters CNE/Apogee ID (if the class has a roster) → match → professor approves → `claimed_by` set;
Google/email linking to an existing account only when the email is verified; merge of two accounts only within an org with a defined algorithm (re-point attempts/grades, refuse if both have attempts in the same assessment, require professor review) — specify at M1;
`attempt_questions` snapshot table (question JSON copied at start) used for display and grading; export format: Apogee-style CSV (columns configurable: CNE, module code, grade, session) with a preview screen.

## Round 31 — Pilot-v1 refinements: grading, TAs, support, cost
| Question | Answer |
|---|---|
| Pilot gradebook | **Auto-graded quizzes + manual grade entry** (weights, /20, rattrapage config). Rubrics and speed grading move to v1.1 with essays/files. |
| TAs in the pilot | **Deferred to v1.1** (pilot roles: platform admin, professor, student) |
| Support | **Owner alone, best effort** (no hours, no backup person) — adds to the accepted-risk register |
| Cost/ownership | **Owner self-funded, free for colleagues**; fixed pilot end date and data-export promise recommended (not yet set) |

**Decisions derived:** pilot-v1 data model drops: rubric tables, `submission_files`, essay/code kinds, TA permission JSON (keep `class_members.role` ready for `ta`), chat, push, announcements?, calendar/timetable generation, AI tables. Open: whether announcements and a basic calendar stay in pilot-v1 (they were part of M1b, which is v1.1 communication; recommend a minimal in-app announcement + email only, to confirm).
Accepted-risk register adds: (5) single-person support with no backup for a 5–8 professor, 2-institution pilot.
A consolidated delta is written in section 13 (supersedes conflicting items in sections 3–5 and 9–12).

## Round 32 — Success metrics, pilot dates, announcements, next step
| Question | Answer |
|---|---|
| Pilot success metrics | **"ignore this"** — no metrics defined (recorded as an open item/accepted risk) |
| Pilot end / go-stop date | **Decide later** |
| Announcements and calendar in pilot-v1 | **Defer both to v1.1** — the pilot has no messaging beyond invite, approval and password-reset emails (supersedes the "minimal announcements + email" assumption in section 13) |
| Next step | **Keep interviewing on remaining open items** |

**Decisions derived:** pilot-v1 notifications = transactional emails only (invite, join approved/rejected, password reset, grade published optional) plus the in-app bell for `user:{id}` events if cheap; no `announcements`, no calendar views. Section 13 P3 line "minimal in-app announcement + email" is overridden.
Accepted-risk register adds: (6) no pilot success metrics and no go/stop date.

## Round 33 — Remaining opens: domain, OAuth, email, fonts
| Question | Answer |
|---|---|
| Domain | **Owner will buy a .ma or .app domain soon** (name not yet chosen; dev uses localhost/placeholder) |
| Email sending | **Owner's own SMTP server** (reviewer-style caveat: deliverability to university inboxes is a risk; SPF/DKIM/DMARC must be set up on the chosen domain, and the mailer stays pluggable so a transactional provider can replace it) |
| Google OAuth | **Owner's personal Google Cloud project**, production mode, basic scopes only (openid, email, profile); depends on the domain for authorized redirect URIs |
| Arabic font | **"Pick the best for me"** → choose at P0 after a visual comparison of IBM Plex Sans Arabic, Noto Sans Arabic and Cairo (default if no time: IBM Plex Sans Arabic, pairs with Inter) |

**Decisions derived:** config via env: `SMTP_*`, `MAILER=smtp|log`, `GOOGLE_CLIENT_ID/SECRET`, `PUBLIC_BASE_URL`; deployment checklist before the first invite: domain + TLS, SPF/DKIM/DMARC, Google redirect URI, test mail to a university address; development works with the `log` mailer and password login.
Accepted-risk register adds: (7) self-run SMTP deliverability for invites to university inboxes.

## Round 34 — UI copy, branding, landing page, open floor
| Question | Answer |
|---|---|
| UI copy | **Assistant drafts French and a first Arabic draft; owner reviews/corrects Arabic** in a single translations file (Moroccan academic terminology) |
| Branding | **No assets: create a simple wordmark** (teal, Arabic/Latin lockup, easy to replace) |
| Landing page | **Pitch for professors and students** (two sections with separate calls to action; fr/ar toggle; contact form) — supersedes the professors-only suggestion |
| Open floor | **"Nothing, I'm ready for a final summary."** (the owner did not ask to start implementation) |

**Action:** final summary written at the top of this file (section "Final summary v0.5") and given in chat; plan submitted for the owner's approval via ExitPlanMode. No implementation has started.

## Round 35 — Plan rejected at approval; task split, CI/CD from day 1, credentials first
- **User (on rejecting ExitPlanMode):** "write the plan to disk and write the specific task split plan to small self-sufficient deployable task, pipelines should be set up and and the whole ci/cd github actions should be ready from daay 1 and you need to trigger deployment automatically every major task is done, we need to setup github, caprover, s3 and email credentials before we start full implementation"
- **Assistant:** Wrote section 14 (task split: P0 16 tasks, P1 10, P2 7, P3 10; each small, self-sufficient and deployable; pipeline is task T0.1; auto-deploy on merge to `main`; ★ major tasks add a tag, release note and demo checklist) and section 15 (credentials/accounts checklist; owner sets secrets, assistant never handles values).
- **Rule conflict recorded:** smsgate's "ask before merging to main (which deploys)" is overridden for the tasks in section 14 by this explicit owner instruction; still ask before touching secrets, CapRover apps, force-pushes or anything outside the task list.
- **"Write the plan to disk":** the plan lives in this plan file; plan mode only allows editing it. On approval, the first action will be to copy it into the project as `docs/plans/PLAN.md` (+ `docs/plans/STATUS.md`, and `docs/plans/P0.md` derived from section 14), then wait for credentials items 1–3 and 10 before T0.1. If the owner wants those files created earlier, plan mode must end first.

## Round 36 — Plan approved
- **User:** "plan approved"
- **Assistant:** Copied this plan to `docs/plans/PLAN.md` (this file is now the living copy; the plan-mode copy in `~/.claude-work/plans/` is frozen), wrote `docs/plans/STATUS.md` (gate checklist + task table) and `docs/plans/P0.md` (P0 task specs with acceptance checks).
- **Next:** T0.1 is blocked until gate items 1–3 and 10 (PLAN.md section 15) are done by the owner. No code written yet, no git repo initialized yet (T0.1 does `git init`).

## Round 37 — Storage provider, quiz review, no-scan check-in, monitoring
| Question | Answer |
|---|---|
| Role of Cloudflare R2 | **R2 for app files and backups; MinIO dropped.** App files in one R2 bucket, backups in a second R2 bucket with its own restricted key. Supersedes Rounds 3/28 (MinIO kept). |
| What a student sees after an auto-graded quiz (once released) | **Score only** (/20; no answers, no correct answers). Protects the question bank for reuse. |
| Student who can't scan the QR | **Professor marks manually** from the live roster (one tap, `source=manual`, logged) **and a typed short code** shown on the projector, entered on the student's own logged-in account |
| Production monitoring | **External uptime ping on `/healthz` only** (free monitor, alerts the owner); no error digest |

**Decisions derived / flags:**
- Storage: the Go `Store` interface stays; the only implementation is S3-compatible (R2 endpoint from env); local dev uses a MinIO container in `docker-compose.dev.yml` purely as an S3 stand-in. No MinIO app on CapRover, so ~300 MB RAM is freed on the VPS and the backup drill no longer syncs a MinIO volume. Downloads use short-lived presigned R2 URLs after the backend's authorization check; uploads use presigned PUT with size/type enforced via signed `Content-Length`/`Content-Type`. Student files (justifications, photos) are now hosted by Cloudflare (outside Morocco): adds to the data-protection exposure already in accepted-risk item 2.
- Backups: DB dumps go to a second R2 bucket, so app files and backups share one provider/account; an account-level problem would hit both (flag, accepted with this choice). Bucket lifecycle (e.g. 30 days) and a key scoped to that bucket only.
- Accepted-risk item 3 (MinIO footprint) is resolved.
- Quiz review: no per-assessment toggle in the pilot; `assessments` gets no review-mode column yet (cheap to add in v1.1).
- Typed short code: same HMAC time-step as the QR (shorter rendering, e.g. 6 characters from an unambiguous alphabet), same roster gate, wrong-code throttle per student (Round 21 default 5/min).
- Monitoring: errors are found through CapRover logs when reported; adds (8) "no error alerting beyond uptime ping" to the accepted-risk register.
- **Secrets in the project folder:** `github_token.txt` and `r2_secret.txt` exist in the project root (not opened by the assistant). They must be moved out, or git-ignored, before T0.1 runs `git init`.

## Round 38 — Absence alerts, session length, PWA, email verification
| Question | Answer |
|---|---|
| Absence threshold alerts in the pilot | **Deferred to v1.1** (no thresholds; professors read the stats). Supersedes the Round 12 "threshold alerts" item for the pilot. |
| Session length | **7 days for everyone** (sliding renewal assumed; platform admin uses the same rule unless revisited) |
| Installable PWA | **No, plain website** in the pilot; revisit with web push in v1.1 |
| Email verification for email+password students | **Verify before joining a class** (code/link by email at signup; join requests blocked until verified) |

**Decisions derived / flags:**
- Attendance pilot scope drops `attendance_flags` thresholds and alert settings; stats/export/printable sheet unchanged. Suspicious-pattern flags (IP/device) stay as advisory session notes.
- Sessions: `SESSION_TTL=168h` env default, sliding on use; a "sign out other devices" action is cheap and kept. Students on a 7-day session will sometimes hit the login screen right before a check-in; the QR deep link returns them to the check-in after login, and Google sign-in keeps that to one tap.
- No service worker means no install prompt and no cached shell; repeat loads rely on hashed immutable assets with long HTTP caching (already planned), which keeps most of the speed benefit.
- Verification depends on own-SMTP deliverability to student inboxes (accepted-risk item 7); Google sign-in students are verified by Google. Verification email is a short 6-digit code (works across devices) plus a link; expires in 30 minutes; resend throttled.

## Round 39 — Shuffling, joining without a roster, archived classes, page editor
| Question | Answer |
|---|---|
| Shuffling in pilot quizzes | **Questions and answer choices shuffled per student, on by default, per-quiz toggle** |
| Joining a class with no imported roster | **Join by code/link + professor approval; the student can add their Apogee code and/or institutional email later, alongside their personal email** (owner's own answer; nothing is asked at join time) |
| Student access after a class is archived | **Read-only** (materials, own attendance, published grades) until the 1-year purge; no new check-ins or attempts |
| Page editor (P2) | **Markdown with live preview** (owner chose this over the recommended WYSIWYG) |

**Decisions derived / flags:**
- Shuffle: the permutation is fixed in the `attempt_questions` snapshot at start (resume shows the same order); `assessments.shuffle_questions`, `assessments.shuffle_choices` booleans default true. Grading compares choice IDs, never positions.
- Identity: a student account holds a login email (personal or Google) plus optional `institutional_email` and `institutional_id` on `student_profiles`, editable later by the student. The institutional email must be verified (same code flow as Round 38) before it is trusted for roster matching; the institutional ID is unverified data until a roster match or professor approval confirms it. Changing it after a match needs professor review (prevents swapping identities). **To confirm:** whether a student can also *log in* with the institutional email, or it is only a matching/contact field (proposed: matching/contact only, one login email per account).
- Apogee export lists students without an institutional ID separately in the preview so the professor can chase them before exporting.
- Archive: `classes.archived_at` makes every student write path refuse (check-in, attempt start, autosave); reads stay. The professor can unarchive until purge.
- Editor: lazy-loaded Markdown editor (plain `<textarea>` + a small Markdown parser + sanitizer + code highlighting on the preview/render only; no WYSIWYG library). Content stored as Markdown source; rendered and sanitized server-side or with a vetted client sanitizer (decide at T2.2). Supports headings, lists, links, tables (GFM), images from R2 uploads, fenced code blocks. Flag: mixed Arabic/French text in Markdown needs `dir="auto"` per block in the renderer; a small formatting toolbar (bold, list, link, code) on top of the textarea helps professors new to Markdown and costs almost nothing. Supersedes "web editor (formatting + code highlight)" in section 13 P2.

## Round 40 — Institutional email, starting attendance, grade emails, data rights
| Question | Answer |
|---|---|
| Can a student log in with the institutional email? | **No: matching/contact only.** One login email per account (personal or Google); the institutional email is verified, then used for roster matching and shown to the professor. Resolves the Round 39 "to confirm". |
| Starting an attendance session | **One tap "Start now" + optional planning**: pick the group, tap Start, the QR shows immediately with the class's default late window; sessions can also be pre-created for a date/time |
| Email on grade release | **Yes, one email per release action**: "a new grade is available in <class>", no grade value in the email, link to the app, sent through the jobs queue |
| Student data access/erasure | **Full self-service**: the student exports and deletes their own account; deletion anonymizes their attendance and grades in professors' records |

**Decisions derived / flags:**
- `student_profiles.institutional_email` (+ `institutional_email_verified_at`) is unique per org among verified values; never accepted as a login identifier.
- Attendance: `attendance_sessions.planned_for` nullable; "Start now" creates and opens in one request; class settings hold `default_late_after_minutes` (proposed default 10) and the QR rotation step (proposed 20 s, 1-step grace, env-overridable). A planned session still has to be opened by the professor (no auto-open without the timetable).
- Grade email: one email per student per publish action (bulk publish of several assessments = one email); recipient's UI language; respects only an on/off org setting in the pilot (no per-user preferences until v1.1 notifications).
- Self-service deletion design (detail at T3.9): confirmation by re-entering the password or re-authenticating with Google, plus a typed confirmation; 7-day grace period during which the student can cancel (protects against mistakes and stolen sessions; proposed, flag if unwanted); then the account, profile, photo, phone, emails, R2 files and sessions are deleted, while `class_members`, `attendance_records`, `attempts` and `grades` are re-pointed to a per-class placeholder ("Former student #n") so class statistics and the professor's history stay consistent. Audit entry keeps IDs only. Effect on the professor: the anonymized row can no longer be exported to Apogee with an ID, so the professor should export before the semester ends; flag this in the deletion screen ("your professors keep anonymized results"). Backups still contain the data until the R2 backup lifecycle expires (30 days): state that in the privacy wording when it is written.
- Self-service export: JSON + CSV zip (profile, classes, attendance, published grades, quiz scores), generated by a job, link valid 24 h.

## Round 41 — Sharing, two-org professors, closing sessions, grade import
| Question | Answer |
|---|---|
| Course / question-bank sharing between professors | **Deferred to v1.1**: each professor's content is private in the pilot (supersedes Round 17 for the pilot) |
| Workspace for a professor in two orgs | **Org switcher** in the header; only the selected org's classes are shown until the professor switches |
| Ending an attendance session | **Professor closes it manually, or it closes automatically at its planned end time** (owner's own answer) |
| Grade import from Excel | **No, grades are typed in the gradebook grid**; export only |

**Decisions derived / flags:**
- Sharing: no `course_collaborators` / `bank_collaborators` tables in the pilot.
- Org switcher: the selected org is stored on the session (`sessions.active_org_id`) and drives `SET LOCAL app.org_id`; the switch is a REST call that also re-subscribes the WS connection to the new org's topics. A professor with one org never sees the switcher. Direct links to a class in the other org switch automatically after an authorization check (avoids "not found" on a link from an email).
- Session end: every session has an `ends_at`. Planned sessions take it from planning; "Start now" sessions get `start + class default duration` (default 2 h per Round 62, editable before or during the session). The sweeper closes due sessions (≤ 1 min precision). **Assumed, to confirm:** at close, every roster student without a check-in gets an explicit `absent` row (needed for justifications and corrections anyway).
- Gradebook grid: keyboard-first entry (arrow/enter navigation, paste of a column from Excel into the grid is cheap and covers most of the import need without a mapping screen: proposed, flag if unwanted).

## Round 42 — Absent rows, grade entry, device switching, next area
| Question | Answer |
|---|---|
| Explicit `absent` rows at session close | **Yes**: every roster student without a check-in gets an `absent` row at close (confirms the Round 41 assumption) |
| Paste a grade column from Excel into the grid | **No, type each grade** (keyboard entry only; the Round 41 paste proposal is dropped) |
| Continue a quiz attempt on another device | **Yes, resume anywhere from the last autosave**; the timer keeps running; each device switch is recorded in the attempt log |
| Next area | **Platform-admin console** |

## Round 42b — Mid-turn user message (participation "plus" marks)
- **User:** "during sessions, professor can add some ratings to some students for good behavior or good participation in class activities, add possibility to track those tiny plus and show them for the professor in student class details page"
- **Decision (new pilot feature, P1):** during an attendance session the professor can give a student a quick "+" for good behavior or participation, from the live roster (one tap on the student). The marks are tracked per student per class and listed (count, dates, session, optional reason) on the professor's **student class details page**. Details asked in Round 43.
- **Proposed model:** `participation_marks(id, org_id, class_id, session_id NULL, member_id, kind, note NULL, created_by, created_at)`, RLS like the other tenant tables; removable by the professor (undo for mis-taps); written over REST with an optimistic UI update. Platform admin read-only as everywhere.

## Round 43 — Participation marks, admin home, org settings
| Question | Answer |
|---|---|
| Who sees participation marks | **Professor only** (student class details page); students never see them |
| Kinds of marks | **Plus and minus** (+1 / −1, with optional quick tag or short note); shown as history and net count; **not linked to grades** (the professor may use them when typing a bonus by hand) |
| Admin home page | **All four**: pilot activity per org (active professors this week, classes, students, sessions, quizzes), pending onboarding (unaccepted/expired invites, professors with no class), system health (last backup time/size, R2 usage per org, DB size, app sha, WS connections), recent audit events |
| Per-org settings | **All four**: name/logo/time zone, academic years and semesters, default language, upload limits (override global env defaults) |

**Decisions derived / flags:**
- `participation_marks.value smallint CHECK (value IN (-1, 1))`, `tag` in `participation|behavior|activity|other`, `note` ≤ 200 chars. Given from the live roster during a session (tap the student → + / −) and also from the student class details page outside sessions (`session_id NULL`). Undo within the toast, delete later from history. Included in the student's self-service export and deletion (Round 40): personal data about the student even though they don't see it in the UI, so the export must contain it (Law 09-08 right of access). Flag: minus marks about behavior are sensitive; notes should stay factual.
- Task placement: add **T1.8b "Participation marks"** after T1.8 (manual correction) in P1.
- Admin home: metrics are computed by cheap aggregate queries on read (cached ~60 s), no analytics tables; backup freshness comes from the backup job writing a status row; "active this week" = at least one login or write. The admin sees counts only, no student names, on the home page.
- Org settings: `orgs.logo_file_id` (R2), `locale_default`, `timezone`, `upload_max_bytes NULL`, `upload_types NULL` (NULL = env default); academic years/semesters CRUD is admin-only (professors pick from them).

## Round 44 — Admin console: deactivation, invites, admin reads, support channel
| Question | Answer |
|---|---|
| Deactivating a professor | **Their classes go read-only** for students (same behavior as archive); data kept until the normal purge; reactivation restores everything |
| Professor invite validity | **7 days, resendable**; expired invites appear under "pending onboarding" with one-click resend (new token, old one revoked) |
| Admin access to student data inside classes | **Only through read-only impersonation** (reason required, audited). Admin screens show orgs, professors and counts only. Supersedes Round 10's "admin sees everything" direct read-only views. |
| Contacting the owner from the app | **In-app feedback form** (stored in the DB, emailed to the owner, optional screenshot upload) |

**Decisions derived / flags:**
- Deactivation sets `accounts.status=disabled`, revokes sessions, and a class is treated as read-only when `archived_at IS NOT NULL OR owner disabled` (one predicate shared by every student write path). Planned attendance sessions and open quiz windows of a deactivated professor are closed at deactivation (attempts in progress auto-submit).
- Admin data access: the read-only DB policy path for `platform_admin` now covers only org/professor/invite/audit/usage tables; academic tables are reachable only inside an impersonation session (the existing read-only impersonation guard). This simplifies the RLS admin policy and shrinks the admin read surface. The T0.4 read-only-admin test suite also asserts 403/404 on academic reads outside impersonation.
- Feedback: `feedback(id, org_id NULL, account_id, page, app_sha, body, file_id NULL, created_at, handled_at)`; visible to professors and students (proposed: professors only in the pilot, to keep the volume manageable — flag), rate-limited, listed on the admin console with a "handled" toggle; screenshots use the R2 upload path with image-only types.

## Round 45 — Test IDs on every UI element (owner rule)
- **User:** "make sure to add data-testid tag to every single ui element to facilitate e2e tests"
- **Decision (frontend convention, applies from T0.1):** every rendered UI element carries a `data-testid`, including layout wrappers, text, icons, list rows and every `ui/` kit part.
  - **Naming:** kebab-case, `<screen-or-component>-<element>[-<variant>]` (e.g. `login-email-input`, `admin-orgs-table`, `roster-row-<memberId>`, `attendance-qr-image`). In list items, the row's ID goes into the testid so tests can address one row. IDs are stable English names: they never depend on locale, translated text or CSS classes.
  - **Kit components:** every `ui/` component requires a `testId` prop (TypeScript-required, not optional) and derives its internal parts from it (`<testId>-trigger`, `<testId>-panel`, `<testId>-close`, ...). Screens pass the ID down; a component never invents a global ID.
  - **Enforcement:** an ESLint rule (custom, in `web/eslint-rules/`) fails on any intrinsic JSX element without `data-testid` and on duplicate literal IDs in a file; it runs under the existing `--max-warnings 0`. A Vitest helper asserts no duplicate testids in a rendered screen.
  - **Production:** the attributes stay in production builds, because the Playwright smoke suite runs against the deployed URL. Cost: a few KB gzip, within the 200 KB budget; recorded as a known trade-off against the footprint priority.
  - **Playwright:** selectors use `getByTestId` only (no text or CSS selectors), so tests pass in both fr and ar.

## Round 46 — Mid-turn user message (live labs tied to a session)
- **User:** "during labs and exercices, i want to able to share lab materials and exercices and then it should open a space for them to submit their answers/screeshots for every exercice in real time and close the lab at the end of the session. a lab belong necessarly to a session"
- **Recorded requirement:** a **lab** always belongs to one class session. The professor shares lab materials and a list of exercises; while the lab is open, each student gets a space per exercise to submit an answer (text) and/or screenshots, live; the lab closes when the session ends.
- **Conflicts with earlier decisions (to resolve in Round 47):** labs were post-v1 (Rounds 5–6) and file submissions were parked for v1.1 (Round 31); placement in the pilot build order is open.

## Round 47 — Labs: timing, two lab types, live view, grading
| Question | Answer |
|---|---|
| When labs are built | **v1.1** (design recorded now, built after the pilot) |
| Lab and session | **Two lab types, chosen by the professor when creating the lab** (owner's own answer): **live lab** = tied to a session, real-time treatment, closes at the end of the session; **normal lab** = not tied to a session, text content + materials, students answer any time |
| Professor's real-time view (live labs) | **Progress grid** (students × exercises, filling live), **quick feedback** (OK / to redo + short comment the student sees live), **release exercises one by one**. Owner addition: **exercise content is written in the Markdown editor with live preview, or provided as an uploaded file attached to the lab** |
| Evaluation | **Optional grade per lab** (one /20 entered after the lab, or left ungraded), feeding a gradebook category such as TP |

**Decisions derived / flags:**
- Model (v1.1): `labs(id, org_id, class_id, kind[live|normal], title, body_md NULL, session_id NULL, opens_at NULL, closes_at NULL, state[draft|open|closed], category_id NULL)` with `CHECK (kind='live') = (session_id IS NOT NULL)`; `lab_files(lab_id, file_id)`; `lab_exercises(id, lab_id, position, title, body_md NULL, file_id NULL, released_at NULL)`; `lab_submissions(id, org_id, exercise_id, member_id, text_md NULL, rev, updated_at)` unique `(exercise_id, member_id)`; `lab_submission_files(submission_id, file_id)`; `lab_feedback(submission_id, status[ok|redo], comment, by, at)`; lab grade stored in `grades` like any assessment.
- Live lab realtime: an ephemeral `lab:{id}` channel (same pattern as `session:{id}`): `exercise.released`, `submission.updated` (IDs only, the professor's grid refetches the cell), `feedback.given` to the student; REST for state on reconnect. Closing the session closes the live lab (no writes after).
- "Open any submission" was not ticked, but quick feedback needs the professor to read the submission; assumed: clicking a grid cell opens it.
- File submissions arrive with labs: screenshots/images via the R2 presigned upload path, image types only by default; client-side resize/compress before upload (as for profile photos) to keep phone uploads fast.
- **Open, to ask:** who can submit in a live lab (checked-in only vs whole group), whether normal labs have a deadline, and whether students can edit after submitting.

## Round 48 — Labs: submitters, deadlines, edits, missed labs
| Question | Answer |
|---|---|
| Who can submit in a live lab | **Checked-in students only** (checked in or marked present in that session) |
| Deadline on normal labs | **Optional**: open date and due date; the lab closes at the due date; without dates it stays open until the professor closes it |
| Editing answers | **Yes, until the lab closes, with history**: each save is a new revision; the professor sees the latest and can open earlier ones |
| Student who missed a live lab | **Professor can reopen it for that student** with a per-student deadline (excused absence, slow connection); closed for everyone else |

**Decisions derived:** `lab_submission_revisions(submission_id, rev, text_md, file_ids, created_at)` (latest also on `lab_submissions`); `lab_extensions(lab_id, member_id, until, granted_by)`; the submit check = lab open (or member extension active) AND (kind=normal OR member present in `session_id`). A student marked present by manual correction after the session can be given an extension the same way. The rules resolve the open points of Round 47.

## Round 49 — Professor class UX: layout, projector, remote control, approvals
| Question | Answer |
|---|---|
| Class page layout | **Overview + tabs**: Overview (join requests, next/today's session with Start now, attendance average, open quizzes, recent activity incl. +/− marks and late check-ins), then Students, Attendance, Materials, Quizzes, Grades; tabs become a scrollable strip on phone; "Start session" always in the header |
| Projector screen during check-in | **QR + short code + live count + names ticker**: first name + initial of each student scrolling in as they check in (owner chose this over the no-names option) |
| Live roster while walking around | **Phone as remote**: the laptop shows the projector view; the professor's phone, logged in, shows the live roster for the same session (mark present, +/−, close session); both update live over WebSocket |
| Approving join requests | **Queue with bulk approve; the professor can enable auto-approve per class** in class settings (owner's own answer) |

**Decisions derived / flags:**
- Names ticker: shows only students who checked in (never a list of absentees), first name + last-name initial, no photos; the late window countdown stays. Flag: classmates can still infer who is missing in a small TP group; a class setting "hide names on projector" (default off, per the owner's choice) is cheap to add.
- `session:{id}` ephemeral channel carries a separate projector stream (token + ticker names + count) and a staff stream (full roster deltas, marks); the phone remote is just a second professor connection on the same session, with the same write paths and acks as the laptop. The phone remote is reachable from a "Remote" button on the projector view (shows a QR the professor scans with their own phone, login required).
- Auto-approve: class setting `join_auto_approve bool` default false. **Assumed:** when on, every join request through the class code/link is approved at once (not only roster matches); the professor can still remove students afterwards. Flag: with auto-approve on, a leaked join code lets anyone with an account enter the class, so the code can be regenerated from class settings.

## Round 50 — Auto-approve scope, student details page, groups, reuse across years
| Question | Answer |
|---|---|
| Auto-approve scope | **Everyone with the class code/link joins instantly** (confirms the Round 49 assumption); the professor can remove students and regenerate the code |
| Student class details page (professor) | **All four**: attendance history (every session, status, justifications, rate per group), participation marks (+/− history, tags/notes, net), grades and quiz attempts (scores, attempt times, device-switch log), profile and identity (name, emails, institutional ID, groups, roster match status, join date, private professor note) |
| Group assignment | **From the roster import + bulk edit** in the Students tab ("Move to TD2"); students never choose their group |
| Reusing content next year | **Course template only** (the existing copy-forward model: create the new class from the course); no "duplicate class" shortcut |

**Decisions derived / flags:**
- `class_members.professor_note text NULL` (private, ≤ 2,000 chars), included in the student's self-service export (Law 09-08 right of access; flag: notes must stay factual) and deleted with the student's data.
- Roster import column mapping gains group columns (cours/TD/TP); unknown group names are created on preview confirmation. Students who join without a roster land in no TD/TP group (cours only) until the professor moves them; the Students tab shows an "unassigned" filter.
- Reuse: since there is no duplicate shortcut, the class creation form makes "from course" the default path, and a professor can "save class content back to its course" (pull changes made during the year into the template) so next year starts from the improved version. **To confirm** whether quizzes live in the course template too (proposed: yes, question bank is per professor and quizzes are copied with dates cleared).

## Round 51 — Course/class relationship, attendance tab, question bank
| Question | Answer |
|---|---|
| Quizzes in the course | Owner: **"quizzes copied and materials, course is separately managed and they are linked during class creation"** |
| Save class changes back to the course | Owner: **"no need for template, keep course separated from class and only linked to class"**. Drops the "Save to course" idea and the course-as-template wording of Round 50. |
| Attendance tab | **Sessions list + students × sessions grid** (toggle; filter by group; click a cell to correct; export and printable sheet from this tab) |
| Question bank location | **Per course** (each course has its own bank; questions don't cross courses) |

**Status:** the owner's two answers leave one point open: whether the class gets a **copy** of the course's materials/quizzes at creation, or a **live link** (the class shows the course's content, so editing the course updates every linked class). Asked in Round 52 before updating the data model.

## Round 52 — Course/class relationship clarified (owner's words)
- **User:** "courses are managed separately at same level as classes for a professor and then linked to class during creation, same course can be attached to several classes. quizzes and labs and materials are linked to class and can be copied from a class to another"
- **Decision (supersedes the course-as-template / copy-forward model of §9, §13 P2 and T2.1, and Rounds 4, 50, 51):**
  - **Course** = a professor-level entity managed on its own screen next to Classes (title, description, language, its **question bank** per Round 51). A class is linked to one course when it is created; one course can be linked to many classes (e.g. the same module across years or institutions' groups).
  - **Materials, quizzes and labs belong to the class**, not the course. They are reused by **copying from one class to another** (the professor picks a source class and the items to copy).
  - No template sync in either direction; no "save to course".
- **Derived:** `classes.course_id NOT NULL` (set at creation; changeable only while the class has no quizzes, proposed); `sections/items/assessments/labs` are owned by `class_id` only (drop `owner_kind[course|class]` on `sections`); quizzes reference questions from the linked course's bank and snapshot them at attempt start (unchanged). Copy between classes: deep copy of selected sections/items/quizzes/labs, dates and release windows cleared, files re-referenced (same R2 object, copy-on-delete not needed while the file row is reference-counted), never students or results. Copying a quiz into a class linked to a **different** course: **to confirm** (questions belong to the source course's bank).
- **Plan updates owed:** T2.1 becomes "sections/items owned by class + copy items between classes"; P2 "reusable courses" line rewritten.

## Round 53 — Course contents, cross-course copy, copy flow
| Question | Answer |
|---|---|
| What a course holds besides its question bank | **Identity** (title, module code used in the Apogee export, description, language) and **syllabus / objectives** (Markdown page shown to students in every linked class). Default grade categories and cross-class stats NOT selected. |
| Copying a quiz into a class linked to another course | **Yes, its questions are copied into the target course's bank** (tagged "copied from …") |
| Copy flow | Owner: **"import can import only quizzes, labs; sections and chapters can be copied between courses"** |

**Status:** the copy-flow answer places sections/chapters (materials) at **course** level, while Round 52 said materials belong to the class. Asked in Round 54 before changing the model.

## Round 54 — Content location settled (supersedes the materials part of Round 52)
| Question | Answer |
|---|---|
| Where materials, quizzes and labs live | **Course** = syllabus + sections/chapters with materials + question bank; every linked class shows the course's materials **live**. **Class** = students, sessions/attendance, quizzes, labs, grades, and **its own release dates per course section** (e.g. chapter 3 opens 15/11 in one class, 22/11 in another). Sections/chapters are copied **between courses**; quizzes and labs are imported **between classes**. |

**Model (authoritative, replaces §9 M1 content tables and Round 52 "derived"):**
- `courses(id, org_id NULL?, owner_id, title, module_code, description, language, syllabus_md)` — a professor's courses; **to decide at T2.1:** whether a course is org-scoped or global to the professor (professors are global and may link one course to classes in both pilot institutions; proposed: course owned by the professor, `org_id NULL`, RLS by owner; classes stay org-scoped).
- `sections(id, course_id, parent_id NULL, title, position)` (chapters = nested sections, one level); `items(id, section_id, kind[page|file|video|link], title, body_md, file_id, url, position)`.
- `class_section_release(class_id, section_id, mode[always|window|progress], opens_at, closes_at, prereq_item_id)`; default when absent: hidden until the professor releases (proposed — flag) ; `item_progress(member_id, item_id, …)` stays per class member.
- `assessments`, `labs` keep `class_id`; questions from `question_banks` owned by the course.
- Editing a course updates every linked class immediately (live link); deleting a section that a class released asks for confirmation listing affected classes.
- Copy section/chapter between courses: deep copy of the section, its sub-sections and items (files re-referenced). Import quiz/lab into a class: deep copy with dates cleared; questions copied into the target course's bank when the courses differ (Round 53).

## Round 55 — Course scope, default visibility, release per section and chapter
| Question | Answer |
|---|---|
| Can one course feed classes in both institutions? | **Yes, the course belongs to the professor** (not to an org); students of each institution see only their own class |
| Visibility before release dates are set | **Nothing until released**: every section/chapter starts hidden in a newly linked class |
| Mid-turn owner message | **"the materials of the course themselves live in the course but the class decides when each section, chapter start appearing to a class and visible"**: confirms Round 54; release is set per **section and per chapter** in each class |

**Decisions derived:**
- `courses.org_id` is dropped: courses, sections, items and question banks are owned by the professor (`owner_id`), protected by an owner-based RLS policy; a student reads course content only through a class they belong to, with the class's release rules evaluated server-side (the class is org-scoped as before). R2 files of course materials are owned by the professor; per-org storage usage counts them against the professor's primary org (proposed — flag).
- `class_section_release` applies to both levels (`section_id` may be a section or a chapter); a chapter is visible only if its parent section is also released; default row absent = hidden.
- Removes the "to decide at T2.1" note of Round 54 on course scope.

## Round 56 — Gradebook grid
| Question | Answer |
|---|---|
| Grid layout | **Students × assessments grouped by category** (CC, TP, Exam…) with a category average column each, then the final /20; group filter; sticky name column; keyboard entry; "Export Apogee" button on the grid; markers for missing (0 after deadline) and "needs rattrapage" |
| Automatic vs typed grades | **Quiz scores fill in automatically and are read-only; the professor can override a cell with a reason** (logged, marked in the cell). Manual columns (paper exam, oral, lab grade) are typed. |
| Rattrapage | **An extra column** next to the exam for every student (no separate session view); the class's rattrapage rule (Round 8, best-of-two default) computes the final |
| Visibility before publishing | **Nothing**: drafts are invisible; publish per assessment or "publish all"; one email per publish (Round 40) |

**Decisions derived / flags:**
- Supersedes the `session[normal|rattrapage]` split on `assessments`, `grades` and `grade_categories` from §13: rattrapage is modelled as a manual assessment column flagged `is_rattrapage` and linked to the exam column it replaces (`replaces_assessment_id`); the rule then combines the two per student. Simpler model, same result.
- Rattrapage cells are only enabled for students below the pass mark after the normal session (others greyed); proposed, flag if everyone should be able to sit it.
- Overrides: `grade_overrides(class_id, member_id, assessment_id, value, reason, by, at)` (keyed as in §13); the audit log records old/new as IDs + numbers only.
- Final column: computed on read (exact numeric), displayed with 2 decimals, rounded by the class's final rounding rule (Round 20).

## Round 57 — Question authoring, quiz building, auto-grading, live quiz panel
| Question | Answer |
|---|---|
| Writing questions | **One form per question**: pick a type — **single, multiple, true/false, numeric, short text, code, long essay, fill-in-the-blank with a word bag** (owner's list) — write the prompt in Markdown with live preview (code blocks, images), fill choices/answer, add tags |
| Building a quiz | **Hand-picked list** of questions (filter by tag, points per question); random pools stay in v1.1 |
| Numeric / short-text matching | **Tolerance + normalization**: numeric exact or ± tolerance per question; short text with several accepted answers, ignoring case, accents, extra spaces, Arabic diacritics/letter variants |
| Professor view during a quiz | **Live progress panel**: who started, questions answered, time left per student, submitted count; extend time for one student on the spot |

**Decisions derived / flags:**
- Fill-in-the-blank with a word bag: prompt contains `[[blank]]` markers; the professor provides the correct word per blank plus distractor words; students drag or tap words into blanks (tap mode on phone); auto-graded per blank with partial credit.
- **Scope conflict:** code and long essay were parked for v1.1 in Rounds 28/31 (no manual grading of answers in the pilot). Their inclusion in the pilot is asked in Round 58.
- Live panel uses the ephemeral `attempt`/assessment channel: `attempt.started`, `answer.saved` (count only), `attempt.submitted`; per-student extension writes `attempts.extension_s` and recomputes `deadline_at` (still capped by the window close unless the professor extends that student's window too).

## Round 58 — Essay/code timing, extensions past the window
| Question | Answer |
|---|---|
| Code and long essay in the pilot | **v1.1 as planned** (with rubrics and speed grading). Pilot question types: single, multiple, true/false, numeric, short text, **fill-in-the-blank with word bag** (new, auto-graded). |
| Per-student extension past the window close | **The extension can pass the close**: it extends that student's own window |

**Decisions derived:** deadline formula changes from §13 to `deadline_at = min(start + time_limit, window_close) + extension` (extension applied after the window cap), so an accommodated student keeps their extra time even if they start late; T3.1 adds the word-bag type; essay/code stay in the v1.1 list.

## Round 59 — Student phone UX: home, navigation, check-in confirmation, quiz taking
| Question | Answer |
|---|---|
| Student home screen | **Class list only** (classes with group, "+ Join a class"); no "today" feed |
| Navigation on phone | **Bottom tab bar** (mirrored in Arabic); sidebar on laptop |
| Check-in confirmation | **Full-screen green check** with class, group and exact time; "Late" in orange after the late window; stays until dismissed |
| Taking a quiz on a phone | **One question per screen**: large tap targets, sticky timer, Next/Previous, question map (hidden when the quiz forbids going back), "Saved ✓" after each answer |

**Decisions derived / flags:** with the class list as home, the bottom bar is proposed as **Classes · Grades · Me** (a separate Home tab would duplicate Classes); where the in-app QR scanner lives (most check-ins come from the phone camera opening the deep link) and how students notice open quizzes without a feed are asked in Round 60.

## Round 60 — Student phone UX: scanner, open items, language/theme, materials
| Question | Answer |
|---|---|
| In-app QR scanner | **Inside each class** ("Check in" in the class, with the scanner and the type-the-code field); the phone camera + deep link remains the main path |
| Noticing open quizzes / live labs | **Badges on the class list** ("Quiz open · ends 18:00", "Live lab"); classes with something open sort to the top; live updates over WebSocket |
| Language and theme switch | **In the "Me" tab and on the login screen**; saved on the account (follows the student across devices, drives email language) |
| Materials on a phone | **Chapter list → reader**: released sections/chapters as an expandable list, clean reader for pages, files open in the phone's viewer, videos embedded inline, "Mark as done" at the end of each item |

**Decisions derived:** bottom bar = **Classes · Grades · Me** (no Scan tab); the class page shows a prominent "Check in" button only while one of the student's sessions in that class is open (otherwise hidden), which also pre-selects the class for the typed code. Badges come from the `user:{id}` topic (stored events: `quiz.opened`, `lab.opened` as IDs only) plus a REST refresh on reconnect.

## Round 61 — Student phone UX: grades, joining, "Me" tab, offline
| Question | Answer |
|---|---|
| Grades tab | **Per class**: published grades by category, average /20 once the final is published, class statistics next to each grade (average, median, distribution; hidden under 5 graded) |
| Joining from a phone | **Link or code → one confirmation screen** (class name, professor); login/signup first if needed, then back to it; then "Waiting for approval", or straight in with auto-approve |
| "Me" tab | **All four**: profile and IDs (name, optional photo/phone, Apogee ID, institutional email); account and security (linked Google, password, signed-in devices, sign out others); preferences (language, theme); my data (export, delete account) |
| Connection loss | **Thin "Offline — reconnecting…" banner**; quiz answers queue and resend automatically ("Not saved yet" until acked); check-in shows "No connection, try again" because tokens expire |

**Decisions derived:** the join screen never asks for a group (groups come from the roster or the professor, Round 50); "my data" also holds the feedback form only if students get it (Round 44 proposed professors only — still open); queued quiz answers are kept in memory plus `sessionStorage` for the attempt so a page reload during an outage does not lose them; answers still reach the server only before `deadline_at`.

## Round 62 — Default session length
- **User:** "'Start now' session lasts 2h by default"
- **Decision:** a "Start now" attendance session gets `ends_at = start + 2 h` by default (class setting, editable before or during the session). Supersedes the 1 h 30 proposal of Round 41.

## Round 63 — Confirming the assistant's proposals
| Question | Answer |
|---|---|
| Grace period on self-deletion (Round 40 proposal) | **7 days, cancellable** (account frozen; logging back in cancels) — confirmed |
| QR rotation interval | **20 s**, one previous code accepted as grace — confirmed |
| Who can use the in-app feedback form (Round 44 proposal) | **Professors only** — confirmed |
| Who can get a rattrapage grade (Round 56 proposal) | **Anyone**: the rattrapage column is editable for every student (proposal rejected) |

**Still open from the assistant's proposals:** a class setting to hide names on the projector ticker (Round 49) and counting course files against the professor's main institution storage (Round 55).

## Round 64 — Last proposals settled
| Question | Answer |
|---|---|
| Hide names on the projector | **Class setting `projector_show_names`, default on** (names shown unless the professor turns it off) |
| Storage usage of course files | **Separate per-professor usage line** on the admin console (course materials), apart from per-org usage (class-side files: justifications, lab screenshots, logos, photos) |

**Derived:** `files.owner_kind[org|professor]`; usage aggregates by org and by professor. No open assistant proposals remain as of this round.

## Round 65 — Summary refreshed
- **User:** "yes" (rewrite the top summary)
- **Assistant:** replaced "Final summary v0.5" with "Final summary v0.6" covering Rounds 37–64; status line now APPROVED v0.6; conflict rule: latest Interaction Log round wins, then section 13, then older sections.

## Round 66 — Architect roadmap and four decisions
- **User:** asked for the whole plan to be rewritten into milestones split into prioritized tasks by a system architect with 10 years of experience in development project management. A reviewer agent wrote `docs/plans/ROADMAP.md` (M0–M3 pilot with 24/27/10/21 tasks, M4–M13 post-pilot), with 23 issues found.

| Question | Answer |
|---|---|
| Student who must log in after scanning loses the 20 s QR token | **3-minute signed check-in ticket** created on arrival, redeemed after login (roster gate still applies) |
| Apogee module code (course is professor-owned, codes differ by institution) | **"do not handle apogee module"**: no module code anywhere; removed from courses and from the export columns |
| Platform-admin login rule | **12 h sessions + re-authentication before starting an impersonation** |
| Release modes for a course section/chapter in a class | **Hidden / visible now / opens on a date**; the progress prerequisite (Round 4) moves to M10 (v1.7) |

**Applied to ROADMAP.md:** module code removed (data model, M1-T01, export, traceability); M2-T10 progress-prerequisite task removed (M2 now 10 tasks) and added to M10; `ADMIN_SESSION_TTL=12h` and re-auth in M0-T20; issues 1, 5, 6 and 10 marked decided. ROADMAP.md is now the authoritative build plan; PLAN.md keeps the decision history.

## Round 67 — Merge, justifications, VPS size, target date
| Question | Answer |
|---|---|
| Admin merge of duplicate student accounts | **Deferred to v1.1** (ROADMAP M10-T07); in the pilot the professor removes the extra account and the student deletes it |
| Student justification upload | **Student upload + professor approval** stays in the pilot (ROADMAP M1-T21) |
| VPS size | **Stay at 2 GB** (against reviewer advice) |
| Target date for the first real class | **No date yet** |

**Applied to ROADMAP.md:** M1 is 26 tasks (merge removed, later tasks renumbered); M10 gains the merge task; gate G3 and the architecture baseline say 2 GB; accepted-risk register adds (9) 2 GB VPS and (10) health documents uploaded with no consent text and stored on R2; issues 11, 12, 22, 23 marked decided.

## Round 68 — Plan files reconciled
- STATUS.md rebuilt from ROADMAP.md (housekeeping, gate G1–G11, 81 pilot tasks M0–M3); P0.md replaced by a pointer to ROADMAP M0; PLAN.md status line points to ROADMAP.md as the build plan.

## Round 69 — Deployment infrastructure set up with owner-provided credentials
- **User:** "use credentials i provided to you in github, caprover, r2 to setup everything related to ci/cd/deployment, project/apps, services in caprover, secrets in github and in caprover"; CapRover server: **captain-3.duckdns.org** (not the two servers saved in the local CLI). Names confirmed; seed admin email `jadliaissam@gmail.com`; R2: placeholders for now, real values later.
- **Rule exception (owner instruction):** the "assistant never handles secrets" rule is lifted for this setup. Credentials were read from the owner's files and passed to APIs without being printed; generated secrets live in `~/.kourassa/` (mode 600: `db_password`, `session_secret`, `admin_password`) and in CapRover env.
- **Done:**
  - GitHub `jadliaissam/kourassa` (private, already existed, empty): secrets `CAPROVER_URL`, `CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`; variable `PUBLIC_BASE_URL`.
  - CapRover captain-3 (root `captain-3.duckdns.org`, root SSL on): `kourassa-db` (postgres:17-alpine, volume `kourassa-db-data`, internal only, running); `kourassa-api` (internal only, WebSocket on, container port 8080, deploy token on, 27 env vars: DB URL, session secret/TTLs, seed admin, `MAILER=log`, `QR_STEP_SECONDS=20`, `GOMEMLIMIT=200MiB`, and `CHANGE_ME` placeholders for SMTP, Google, R2 files and backups, backup encryption key); `kourassa-web` (public, WebSocket on, port 80, HTTPS forced, deploy token on); `ghcr.io` registered as a pull registry.
  - Public URL: **https://kourassa-web.captain-3.duckdns.org** (CapRover refuses `kourassa.captain-3.duckdns.org` as a custom domain under its own root; the real domain replaces this later).
- **Not done yet:** branch protection on `main` (needs the first push, done in M0-T01); R2 buckets/tokens (placeholders); SMTP; Google OAuth; domain; uptime monitor.
- **Flags:** the GHCR pull credential in CapRover is the owner's broad GitHub token (admin scopes); replace it with a token limited to `read:packages`. The three credential files are still in the project folder (housekeeping H1). Local tools: Go 1.27.3 and Node 25 (plan said Go 1.26 / Node 22): go.mod will target the installed Go 1.27 and CI pins Node 22 as planned (to confirm at M0-T01).

## Round 70 — Progress tracking rule
- **User:** "everytime a task/step finished update the roadmap to mark it as done"
- **Decision:** ROADMAP.md is updated as soon as any task or step finishes (✅ heading + date + PR, ticked acceptance and demo items, gate rows marked); in-progress tasks carry 🔄. STATUS.md is updated at the same time. Added to the task process in ROADMAP §2.9.

## Round 71 — Auto-merge, auto-deploy, rules written down
- **User:** "once a pr is created go ahead and merge it automatically and run deployment action auto"
- **User:** "write those rules and choices i make in the plan so that you remember them later"
- **Decisions:** (1) the assistant merges each task PR as soon as `ci-ok` is green (after any PR-only acceptance checks), and the merge deploys automatically; (2) owner rules and choices are written into ROADMAP §2.9 (engineering rules) as they are made, and logged here; the secrets rule is restated with the Round 69 exception. Standing owner rules now in ROADMAP §2.9: task process with roadmap progress marking (R70), auto-merge + auto-deploy (R35, R71), no AI attribution (R3), secrets exception (R69), data-testid on every element (R45).

## Round 72 — Pause after M0-T03
- **User:** "stop at this milestone and dont start any new tasks after the current tasks are done, merged and deployed"
- **Status:** M0-T01, M0-T02 (tag `pilot-v0.0`) and M0-T03 are done, merged and deployed (live sha c780384, production DB migrated to version 2). Work is paused; M0-T04 (auth core) is next when the owner resumes, starting with the two M0-T03 review follow-ups recorded under it in ROADMAP.md.

## Round 73 — Look and feel like smsgate; Tailwind-only animations; Arabic font
- **User:** "use cairo wolf as arabic font" → **Cairo** (variable woff2 subset) replaces IBM Plex Sans Arabic (PR #17).
- **User:** "add as requirement for frontend to have a look modern, elegant with a look and feel similar to smsgate with same color palette and have a lot of small animations that make ui feel snappy and responsive"
- **User:** "animations should be handled entirely by tailwind"
- **User:** "remove this on login screen Cours, présence et notes pour votre établissement."
- **Decisions:** the teal/blue look (Round 12) is replaced by smsgate's palette (violet-indigo brand, cool ink neutrals, emerald/amber/rose) and shadows; many small animations (120–300 ms); animations only through Tailwind (`@theme` keyframes + utilities, no JS animation library, no inline style animation), reduced motion honored. **Applied to ROADMAP.md:** §2.7 look-and-feel and animation rules; new task M0-T08a (visual refresh) before M0-T10; traceability row; M0-T07 font item ticked.

## Round 74 — Looser size and memory limits
- **User:** "ease the bundles limit for backend and frontend"; answers: frontend **350 KB JS / 60 KB CSS** gzip for the app shell (was 200/40), backend **`GOMEMLIMIT` 400MiB** (was 200MiB). The backend had no bundle or binary-size gate; its only limit was the Go memory limit.
- **Done:** `web/scripts/check-bundle.mjs` and ROADMAP §2.7/§2.2 updated; `GOMEMLIMIT=400MiB` set on CapRover `kourassa-api` on 2026-10-30 (full definition read and sent back; the other 28 env vars and the deploy token checked unchanged; API healthy within seconds).

## Round 75 — Where management screens go after a change
- **User:** "after editing an item you must redirect to the details page of that item, use ths as a global rule for all management CRUs untless it stated otherwise, also afterr creating a new itemm user should be redirect to the list with no filters, if you create an element you should redirect to list without filters and if you delete an item redirect to list without filters"
- **Decision:** edit → the item's detail page; create → its list without filters; delete → its list without filters; for every management CRUD screen unless a task says otherwise. **Applied:** ROADMAP §2.7; org creation now returns to the unfiltered orgs list (it opened the new org); academic years and semesters follow it (M0-T11).

## Round 76 — Tasks in parallel
- **User:** "start in parallel" (after asking whether M0-T19 depends on M0-T18 — it does — and about M0-T20/T21).
- **Decision:** M0-T19, M0-T20 and M0-T21 are built at the same time, each by its own agent in its own git worktree; review, PR, merge and deploy stay one task at a time, in order. Migrations are numbered up front per task (00012 for M0-T20, 00013 for M0-T21). M0-T21 is built and tested against MinIO; its production checks wait for G6.

## Round 77 — Interim MinIO for files; one task at a time
- **User:** "continue started tasks and any tasks that doesnt depend on other tasks, mergoe and deploy any finished tasks in a batch of 3"
- **Found:** every remaining M0 task depends on M0-T19/T20/T21 or waits on a gate (G4, G5, G8, G11); M1 depends on M0. The M0-T21 agent had created a CapRover app `kourassa-minio` (persistent volume, console off, CORS for the site, scoped user `kourassa-api` limited to `kourassa-files`) against Round 37.
- **User (asked):** use the CapRover MinIO for now → **Decision:** production files live on MinIO on CapRover (`https://kourassa-minio.captain-3.duckdns.org`) until R2 exists (G6); R2 stays the target. The presigned size/type tests passed against the production MinIO on 2026-10-30. `kourassa-api` got the four `S3_*` values and `kourassa-web` got `FILES_ORIGIN` (definitions read in full and sent back, only those keys changed; smoke green after the restart). Before switching to R2, its signed-length check is a hard gate (docs/specs/files.md).
- **User:** "go back to work task by task, every task should be merged and deployed before starting new one" → **Decision:** Round 76's parallel builds end; a task is merged, deployed, verified and marked done before the next one is merged or started (ROADMAP §2.9 rule 10). M0-T19 had already merged (PR #39); M0-T20 and M0-T21 follow in that order.

## Round 78 — Backups deferred
- **User:** "delay backups for now" (asked for the R2 backup bucket, G5, or where backups should go).
- **Decision:** M0-T22 is deferred. M0-T23 (admin home) is built before it; its backup line says "not set up" (`backup: null`) until T22 lands. Backups on the same server's MinIO were not proposed: that is not an off-site copy. M0-T24 (release) still needs T22.

## Round 79 — M1 starts before M0 closes
- **User:** "go ahead with remaining tasks" (after being told every remaining M0 task waits on a gate: T15 on G4/G8, T22 deferred, T24 on all of M0).
- **Decision:** the login deadlock fix (PR #47) is merged and deployed, and M1 starts at M1-T01 (courses) while M0-T15, T22 and T24 stay open. The M1 entry rule (`pilot-v0.1` tagged, G4/G7/G8 live) is waived for building; the M1 release still needs them.

## Round 80 — App header and collapsible sidebar
- **User:** "add a small header in the top which contains org switcher, theme switcher and language switch current user as icon with initials. the side bar can colapse leaving only icons with a toggle button (same ui experience as claude.ai website)"
- **Decision:** new task M1-T01a (ROADMAP), built right after M1-T01 under the one-task-at-a-time rule.

## Round 81 — Header order and full-width pages
- **User:** "the org switch need to be on the opposite side than theme swtich and user icon" and "also always use the full with of the page, dont leave big empty spaces on the sides"
- **Decision:** owner rules written into ROADMAP §2.7 (page layout): the org switcher at the header's start, the user controls at its end; pages use the full width (the 72 rem centred column is gone). Built as M1-T01b.

## Round 82 — A QR code to join a class
- **User:** "add a qr code for joning class which leads to joining using url with code builtin"
- **Decision:** the class's join card shows a QR code of the join link `/join?code=<CODE>` (the code built in), with "copy link" and an enlarged view for the projector; the QR renderer is a lazy chunk. Built with M1-T03 (spec `docs/specs/classes.md`). `/join` is public and shows the code until the join flow (M1-T05) turns it into the confirmation screen; M1-T05's "link" is this URL.

## Round 83 — Ship M1-T03 and M1-T08, then stop
- **User:** "stop when current task finish merge and deploy" (while M1-T08 was in review and M1-T10 had not started).
- **Decision:** M1-T03 (with the join QR, Round 82) and M1-T08 ship as one PR (two tasks, not the usual three of Round 77), merged on green CI and deployed; work then stops until the owner says to continue. M1-T04 is blocked on M0-T15; M1-T10 is next.

## Round 84 — M1-T10 attendance sessions
- **User:** "continue" (after Round 83's stop).
- **Decision:** M1-T10 built, reviewed by a separate agent (nothing blocking; should-fix items fixed), merged (PR #58), deployed and verified. Found: Go 1.27's tzdata puts Casablanca on permanent +00 since 2026-09-20, so the February 2027 Ramadan risk no longer holds (ROADMAP schedule risk updated); the Ramadan tests use the 2026-03-22 shift. For the owner to confirm: the auto-close is not audited (no actor; `closed_by` NULL records it). M1-T11 (check-in core) is next.

## Round 85 — M1-T11 check-in core
- **User:** "continue".
- **Decision:** M1-T11 built, reviewed by a separate agent (nothing blocking; should-fix items fixed: non-UTF-8 user agents, parallel wrong codes slipping past the throttle, the repeat answered in one statement, future-dated tickets, concurrency tests), merged (PR #60), deployed and verified (routes live; a production student check-in waits for M1-T04). For the owner to confirm: a pre-login ticket is bound to the session, not the student (Round 66's accepted relay risk, now 3 minutes instead of 40 s); expired codes count toward the 5/min throttle. M1-T12 (projector view) is next.

## Round 86 — M1-T12 projector; next tasks may start after a merge
- **User:** "continue"; then "one task at a time, but during deployment you can always start next task after merge".
- **Decision:** ROADMAP §2.9 rule 10 refined: a task may start once the previous one is merged, while it deploys; it is still verified and marked done before the next merge. M1-T12 built, reviewed by a separate agent (blocking: pushed check-ins restarted the refresh interval, so a busy room could stop the code rotating; fixed with an absolute deadline; should-fix items fixed), merged (PR #62), deployed and verified. M1-T13 needs the student shell (M1-T06 ← T05 ← T04, blocked on Google), so M1-T24 (feedback form) is next.

## Round 87 — Student accounts without Google; Poppins
- **User:** "make students can create account/login with only email and password, linking gmail account is optional and links to the same account, or vice versa (signup with google and add password later)"; then "use font poppins in all system".
- **Decision:** M1-T04 is split: email + password signup and login for students ship now (unblocked); linking Google to the same account (and adding a password to a Google account) comes with M0-T15 when G8 exists. Poppins replaces Inter for Latin text everywhere; Arabic keeps Cairo (Poppins has no Arabic glyphs). Order: finish M1-T24, then Poppins (small), then M1-T04.

## Round 88 — Student signup starts from a class code
- **Question:** each student account belongs to one institution; where does signup learn which one?
- **User:** "From a class link or code (Recommended)".
- **Decision:** signup starts from a class's join link or code (the class fixes the org); there is no public institution list. M1-T04 split into M1-T04a (email + password, now) and M1-T04b (Google and linking, with M0-T15). Poppins shipped (PR #65, deployed at `59708f1`).

## Round 89 — M1-T04a shipped; M1-T05 join flow
- **User:** "continue".
- **Decision:** M1-T04a merged (PR #67), deployed and verified (CI and the production e2e run green); marked done. M1-T05 (join flow + approval queue) built: `POST /app/join` (verified students only; pending, or active with auto-approve), the professor's queue on Aperçu with bulk approve/reject and emails, `join.requested` live to the professor, `membership.changed` to the student. A rejected student may ask again; a removed one may not (new status `rejected`). Spec in `docs/specs/class-members.md`. Reviewed by a separate agent (nothing blocking; should-fix items fixed: two joins at once, the other-org lookup on the request transaction, one audit row per decision, missing edge tests), merged (PR #68), deployed and verified (production e2e green at `637923c`).
- **User:** "stop when current task finishes" (during M1-T05's PR). Work stops after M1-T05 until the owner says to continue; next is M1-T06 (student app shell).

## Round 90 — M1-T06 student app shell
- **User:** "continue" (after Round 89's stop).
- **Decision:** M1-T06 built. On phones a bottom tab bar Classes · Grades · Me replaces the drawer; on laptops the same items sit in the sidebar (AppShell `phoneTabbar`). The Me tab is the existing account page (devices, sign out) in the student shell until M1-T07 adds the profile, so no throwaway page. Class cards show the student's groups (`GET /app/me/classes` now returns them) and open a class page skeleton (`GET /app/me/classes/{id}`) whose sections (attendance, materials, grades) say "Bientôt disponible" until M1-T13, M2 and M3. Phone and laptop screenshots in fr and ar taken with the e2e journey (`E2E_SHOTS`). Reviewed by a separate agent (nothing blocking; fixed: a real page heading on "Classe introuvable", no nested headings in the sections, the group kind read to screen readers), merged (PR #70), deployed and verified (production e2e green at `7b44f67`). Next: M1-T07 ("Me" tab + institutional identity).

## Round 91 — M1-T07 split; M1-T07a profile and institutional identity
- **User:** "continue".
- **Decision:** M1-T07 was more than a day's work (profile, photo, identity with codes and reviews, password change, saved preferences), so it was split before starting (ROADMAP 2.9 rule 2): **M1-T07a** profile + institutional identity (what roster matching needs) and **M1-T07b** account and security + language and theme saved on the account. The professor's side of ID-change reviews moves into M1-T09's scope, next to the roster matches it confirms. M1-T07a built: name, phone, photo (resized to 512 px in the browser; readable by the student and the org's professors only), Apogee/CNE ID, institutional email verified by a code (never a login; unique per org among verified values), and a review request when a confirmed ID changes. Spec `docs/specs/profiles.md`. Reviewed by a separate agent (nothing blocking; fixed: one lock order for verify and resend, at most 10 codes a day per student, a spent code no longer shown as pending, one error at a time in the email form, the photo at 256 px WebP as ROADMAP 2.4 says (JPEG where the browser cannot encode WebP), a replaced or removed photo no longer readable by professors).
- Merged (PR #72), deployed and verified (production e2e green at `87aaf79`). Flake seen: `internal/realtime` `TestMembershipChangeWithoutTopicsResyncs` failed once on main's CI ("resync required" close frame read instead of the expected event) and passed on the rerun; not touched by this task, to look at separately. Next: M1-T07b or M1-T09.

## Round 92 — M1-T09 roster matching
- **User:** "continue" (the recommendation was M1-T09 before M1-T07b: it lets professors confirm students' IDs).
- **Decision:** M1-T09 built. Suggestions are computed on each read: an active member's profile ID (compared as letters and digits in upper case, so `R13-0045` matches `R130045`) or verified institutional email against the class's unclaimed roster entries; nothing is claimed until the professor confirms. Confirming claims the entry, gives the student the entry's groups and makes the roster's ID the student's confirmed ID (an email-only entry leaves the ID unconfirmed). The class's professor approves or rejects the ID-change requests of the class's active students. The Students tab gets a third view, "Correspondances". Spec `docs/specs/roster.md` (Matching). Reviewed by a separate agent (nothing blocking). Decisions from the review: a match never overwrites an ID another roster confirmed (claimed and grouped, the ID kept; a change goes through a review); only the professor whose roster the student is matched to reviews the student's ID changes (a class without that match has no basis to judge); a decision is refused if the student changed the request since the professor loaded it; removing a member releases its roster claim; a matches list over 1000 rows says it is truncated.
- Merged (PR #74), deployed and verified (production e2e green at `c7cba9f`).

## Round 93 — Stop after M1-T09
- **User:** "stop when you finish current task" (while M1-T09 was deploying).
- **Decision:** M1-T09 marked done; work stops until the owner says to continue. Next: M1-T07b (account and security, saved preferences) or M1-T13 (student check-in UX, now unblocked by the student shell).

## Round 94 — M1-T13 student check-in
- **User:** "continue", then "stop when current task finish". **Decision:** M1-T13 built (deep link with pre-login ticket, class-page check-in with lazy scanner and typed code, socket check-in with REST fallback, full-screen confirmation), reviewed (nothing blocking; should-fix fixed), merged (PR #76), deployed and verified at `02274ed`.

## Round 95 — Faster delivery
- **User:** asked how to deliver faster with the same reliability, then "use all your suggestions". **Decision:** ROADMAP 2.9 rules 1 and 10: the done mark rides on the next task's PR; the reviewer agent only for risky tasks; lean records; `make e2e-local`; tiny neighbouring tasks may share a PR; `gh pr merge` allowed without a prompt (rule 4 already authorizes it).

## Round 96 — M1-T14 live roster
- **User:** "continue". **Decision:** M1-T14 built, reviewed (blocking: a roster shown from the cache had no channel; fixed with should-fix items), merged (PR #78), verified at `7dff343`. A manual mark is counted on the projector without the name (not in the spec; the cautious choice, owner to confirm).

## Round 97 — M1-T15 load test; pilot-v0.2-rc1
- **User:** "continue". **Decision:** `make loadtest-checkin`: 300 students within 20 s and 2 s on a staging-sized local stack, no errors or lost check-ins, p95 8–18 ms, ~100 MB RSS (PR #79); tag `pilot-v0.2-rc1` on `692bab8` (M1-T04b blocked, M1-T07b open). Open for the owner: a run on the real 2 GB server (300 throwaway accounts there) and the per-IP login limit for a lecture hall.

## Round 98 — M1-T07b account and security
- **User:** "continue". **Decision:** M1-T07b next (the checkpoint's open task): password change and language/theme saved on the account.
- M1-T07b built, reviewed (blocking: unlimited current-password guessing; fixed with the re-authentication lockout; should-fix items fixed), merged (PR #80), verified at `8d3b68a`.

## Round 99 — M1-T16 participation marks
- **User:** "continue". **Decision:** M1-T16 next.
- M1-T16 built, reviewed (nothing blocking; should-fix fixed), merged (PR #81), verified at `cdd4f96`.

## Round 100 — M1-T17 corrections and flags
- **User:** "continue". **Decision:** M1-T17 next.
- M1-T17 built, reviewed (blocking: the free-text reason in the audit meta; fixed with should-fix items), merged (PR #82), verified at `710f01a`.

## Round 101 — M1-T18 attendance tab
- **User:** "continue". **Decision:** M1-T18 next.
- **User:** "after each task continue start the new one without waiting for approval". **Decision:** ROADMAP 2.9 rule 1: the next task starts as soon as the previous one is verified.
- M1-T18 built, reviewed (nothing blocking; should-fix fixed), merged (PR #83), deployed at `8af066c`. The post-deploy e2e failed on `header.spec`: a race in M1-T07b's preferences sync (an older save's answer brought back older values on a slow network); fixed in a hotfix PR before M1-T19.
- M1-T19 built, reviewed (blocking: CSV formula injection through a student's name; fixed with should-fix items), merged (PR #85), verified at `7af624f`. M1-T20 next.
- M1-T20 built, reviewed (nothing blocking; should-fix fixed), merged (PR #86), verified at `0c75534` (the deploy job timed out on a slow web rollout again; rerun green). M1-T21 next.

## Round 102 — M1-T21, M1-T22, M1-T23 split
- **User:** "continue". M1-T21 finished (review fixes), merged (PR #87), verified at `2b6ecae`. M1-T22 built, reviewed (nothing blocking; five findings fixed), merged (PR #88), verified at `9190e24`.
- M1-T23 is two concerns over a day: split into **M1-T23a** export and **M1-T23b** deletion (rule 12). T23a streams the zip synchronously (one student's org data is bounded): no job, stored file or 24 h link (lean, priority 4).
- **User (asked):** the export excludes the professor's private notes. **Decision:** the M1-T20 promise ("jamais par l'étudiant") stands; a participation mark's note is left out too.
- **User:** "do not include participations and marks". **Decision:** the export holds no participation marks at all (follow-up PR to #89).
- M1-T23a merged (PR #89; #90 removed the marks), verified at `45094f4`. M1-T23b built, reviewed (nothing blocking; fixes applied), merged (PR #91), verified at `08b65b5`.
- **User:** "password reset success should cancel deletion". **Decision:** within the 7 days, "mot de passe oublié" reaches a frozen student and a successful reset cancels the deletion (follow-up PR to #91).
- **User:** "after deciding on justifications, they should not appear directly in the presence tab, instead, they should appear in session details page". **Decision:** the Présence tab lists the pending ones only; the session's page (the live roster page) lists that session's, decided ones included (`?session_id=`).
- M1-T25 merged (PR #94, #95: the e2e opened `/` as the login page; a meta description and robots.txt).
- **User:** "make it send max a number of emails per day (100 configured by env variable)". **Decision:** `CONTACT_MAX_PER_DAY` (default 100) contact emails a day, counted in the database (`contact_daily`); past it, `429 contact_daily_limit`.
- M1-T26 merged (PR #97): admin counters, the release note with the exit checklist; the `pilot-v0.2` tag waits for the owner's checks (Arabic copy, real contact and feedback emails, the server load test).
- **User:** "next task". **Decision:** M2-T01 starts while the `pilot-v0.2` tag waits for the owner, as M1 started while M0's release waited (Round 79).
- M2-T01 (PR #98) and M2-T02 (PR #99) merged and deployed.
- **User:** "we dont need to push after every change, let's spin a local server and populate the local db and keep implementing and working solely on local until i tell you to deploy". **Decision:** ROADMAP 2.9 rule 11 (local-first): `make seed` (`backend/cmd/seed`) fills the local database with a realistic pilot; `make dev` serves it; tasks are committed locally; nothing is pushed or deployed until the owner says so.
- M2-T03 (page and link items), M2-T04 (course files) and M2-T05 (videos) were done locally (rule 11) and reviewed; the fixes were applied.
- **User:** "deleting a file should delete the real file in the bucket". **Decision:** a course lets go of a file it no longer uses (item, section or page deleted; image taken out of saved text). With no course left, the row goes and a `files.delete_object` job (same transaction, retried) removes the object (migration 00039; `docs/specs/files.md`).
- **User:** "when also deleting a class, all linked files should be deleted, also for orgs when deleting an org all its files should be deleted, this dont apply on archiving, only on definite deletion". **Decision:** recorded in M3-T19 (the class purge) and for any future org deletion; archiving deletes nothing.

- **User:** "deploy pending changes and continue new tasks". **Decision:** M2-T03..T07 went up as PR #100 (CI green, fast-forwarded, deployed and verified at `0d23363`); work goes on locally with M2-T08.
- **User:** "stop after current tasks are done". **Decision:** M2-T10a (course edits pushed live, class page layout shift) is finished and merged locally, then (owner: "deploy before stopping") deployed with M2-T08..T10, then work stops; the `pilot-v0.3` tag waits for the owner's production checks.

## Round 103 — M3 starts: M3-T01 question bank
- **User:** "continue" (after the M2 deploy; the `pilot-v0.3` tag still waits for the owner's production checks). **Decision:** M3 starts locally while the tag waits, as M1 and M2 did (Rounds 79, 102). M3-T01 built (bank per course, single / multiple / true-false, stable choice IDs, bank tab and question form), reviewed (nothing blocking; should-fix items applied), merged into the local `main`; not pushed (rule 11).
- M3-T02 built (numeric ± tolerance; short text with the fr/ar normalization), reviewed (blocking: `≠` equal to `=`, and large exact numbers accepting near-misses; fixed with the should-fix items), merged into the local `main`. Open for the owner: whether `مسؤول` and `مسئول` should be one answer.
- M3-T03 built (blanks written `[[word]]`, distractors, grading per blank, the tap/drag answer component as the form's student preview), reviewed (blocking: word IDs revealing the key, misnumbered blanks in code; fixed), merged into the local `main`.
- **User:** "continue next task while waiting for review". **Decision:** the next task may be built (in its own worktree, uncommitted to `main`) while the previous one is under review; merges stay in order.
- M3-T04 built (grade categories with relative weights; pass mark, final rounding, rattrapage rule, release mode on the Grades tab), reviewed (nothing blocking; fixes applied), merged into the local `main`. Open for the owner: pass judged on the rounded final grade.
- **User** (on a note that used questions could never be removed): "suggest a way to optimize", then "ok" to retiring questions. **Decision:** M3-T05a: retire (hide, restorable, outside the cap) instead of delete; a refused delete lists the quizzes using the question.
- M3-T05 built (quiz builder: questions from the course's bank, settings, states, extensions), reviewed (blocking: worktree links committed, a quiz closed by hand could not be renamed; fixed with should-fix items), merged into the local `main`.
- **User:** "stop when you finish current task". **Decision:** work stops after M3-T05; next is M3-T05a (retire questions), then M3-T06.
- **User:** "do next task and stop after". M3-T05a built (retire and restore, the quizzes using a question, taking it out of a quiz not yet open), reviewed, merged into the local `main`; work stops. Next: M3-T06.
- **User:** "continue". M3-T06 built (start or resume, the snapshot in the attempt's order, the deadline, the device log), reviewed, merged into the local `main`. Next: M3-T07 (the student's quiz screen).
- **User** (on a note that started students would keep the old close): "what need to be done". **Decision:** the deadlines of attempts in progress follow the quiz: a moved close, a hand close, an extension given during it (moved here from M3-T11).
- **User:** "rounding should be two decimals unless the professor decides on another rounding strategy for that quiz". **Decision:** M3-T04a: two decimals by default for a class's final grade and a quiz's score; 0.25, 0.5 or 1 stay a choice (per class, per quiz).
- **User:** "continue". M3-T07 built (the class page's quizzes, the quiz screen with the six renderers, server-clock timer, map, confirmation; prompt images during an attempt), reviewed, merged into the local `main`. Submit waits for M3-T08.
- **User:** "404 error on student quizzes". **Decision:** the local API predated the route; restarted from the merged `main` (migrations 51–52 applied). No code change.
- **User:** "continue". M3-T08 built (answers saved over the socket with revisions, sequential order enforced on save, resume on any device, REST submit with the rev check), reviewed, merged into the local `main`.
- **User:** "continue". M3-T09 built (scoring of every kind, the sweeper submitting and scoring at the deadline in batches, `attempt.scored` pushed, the student's results on 20 by policy and rounding, shown once grades are released), reviewed, merged into the local `main`.
- **User:** "continue". M3-T10 built (`quiz.opened` / `quiz.closed` on the class, from a publish, a close by hand and the sweeper; the class list's badges with the student's own close; open classes first), reviewed, merged into the local `main`. `DB_MAX_CONNS` ≥ 7 since M3-T09: check production before the next deploy.
- **User:** "continue". M3-T11 built (the professor's live panel on the quiz's staff channel: each student's state, answers given, time left, submit time; extra time on the spot, also after the close for a student still answering, only longer then; the student's screen follows a deadline change at once), reviewed (nothing blocking; should-fix applied), merged into the local `main`.
- **User:** "continue". M3-T12 built (quizzes imported from another own class of the institution as drafts; questions kept in the same course, copied once into another course's bank and named by their origin; retired questions left out; prompt images shared), reviewed (nothing blocking; should-fix applied), merged into the local `main`.
- **User:** "after you finish the current task, merge push and deploy". **Decision:** M3-T01 to M3-T12 go to production in one PR after M3-T12 (rule 11's deploy recipe).
- **User:** "continue". M3-T13 built (the gradebook computed on read: quiz cells from attempts by policy, manual cells and overrides from two new tables, pending / missing / excused, category means, the final exact and rounded by the class's rule; eight queries per class), reviewed (nothing blocking), merged into the local `main`.
- **User:** "remove the apogee export from this milestone". **Decision:** M3-T18 (Apogee CSV export) is out of M3 and not scheduled elsewhere; M3 is 20 tasks, the numbers after it are kept, and the M3 exit checklist loses its export line.
- **User:** "continue"; during the task: "always keep a running dev server". M3-T14 built (the gradebook grid in the Notes tab: keyboard entry of manual columns, manual columns added, changed and deleted, an override with its reason on any cell, markers for missing, below-pass and overridden, group filter, virtualized rows; every write audited), reviewed in a separate pass (nothing blocking), merged into the local `main`. **Decision:** the local stack (`make dev`: API :8080, web :5173) stays running during the work and is restarted after backend changes.
- **User:** "continue", then "check agent work". M3-T15 built (a rattrapage column linked to the manual column or closed quiz it replaces, for every student, combined by the class's rule; the exam's cell shows what it then counts for). **Decision:** "check agent work" was taken as the independent review AGENTS.md asks for: M3-T13 to M3-T15 reviewed together by a separate agent (nothing blocking; six should-fix applied), then merged into the local `main`.
- **User** (during M3-T16): "when you finish m3, merge and deploy". **Decision:** once the last M3 task (M3-T21) is done and verified locally, the local commits go up in one PR, CI runs, and the deploy is verified (rule 11's recipe), without asking again. Not before the end of M3.
- **User** (during M3-T16, on a note that a publication could not be undone): "professor should be able to undo publishing columns at any moment". **Decision:** a published column can be withdrawn at any time (a draft again, no email, the students' screens told); the automatic release does not publish a withdrawn quiz again; publishing it again by hand is a new action with its email.
- **User** (during M3-T16, on a note that a published quiz showed the student only the score of their attempts): "the student should see both of them ( his original result and professor override)". **Decision:** on a published quiz the student's results show their own result and the professor's override (a grade, or an excusal) side by side; the override's reason stays the professor's and is not shown (assistant's choice: say so if students should read it).
- **User:** "continue". M3-T17 built (the student's Grades tab with the class's numbers, the grades and attempts section of the professor's student details page), reviewed by a separate agent (nothing blocking; the mean and median rounded to two decimals), merged into the local `main`. Three behaviours left for the owner's word: ROADMAP M3-T17, open risks.
- M3-T19 split into T19a to T19d (rule 2). M3-T19a built (export and deletion extended to attempts and grades), reviewed by a separate agent, merged into the local `main`. For the owner's word: per-attempt scores in the export, and the answers kept after a deletion (ROADMAP M3-T19, `docs/specs/data-rights.md`).
- M3-T19b built (a deactivated professor's open quizzes close within 5 s; attempts submitted at the close or after a student's extension), reviewed by a separate agent, merged into the local `main`. For the owner's word: whether a deactivation should cut students' extensions (kept for now).
- **User:** "after finishing, merge and deploy everything", then "continue next task". M3-T13 to M3-T19b went up in PR #103 (a CI-only failure fixed: a test hard-coded Casablanca's offset, which Node 22's zone data gives differently), merged and deployed, revision checked on the live site; back to local-first. M3-T19c split (the class purge; unreferenced files become T19e), built, reviewed by a separate agent, merged into the local `main`.
- M3-T19e (unreferenced org files) and M3-T19d (audit coverage, checklist signed off by the reviewer) built and merged into the local `main`; the purge email no longer promises a gradebook export (none exists). Open for the owner: a gradebook export (CSV) before the release?
- **User** (during M3-T20): asked to run the load test in the dev class "1A Génie logiciel — Bases de données" and to keep the 300 test students, questions and quiz there; reported the live panel's countdown frozen (fixed, "fix works"); then "merge, deploy and continue next task" and "stop load test and go to next task". M3-T19c to T19d and the fix deployed (PR #104); M3-T20 closed with the 20-minute dev-class run, the 300-student deadline timing left unmeasured.
- M3-T21 built (admin quiz counters, full Playwright suite, Lighthouse on the quiz screen, release note) and deployed with M3-T19c to M3-T20 in PR #104 (a CI-only failure fixed first: the purge test's MinIO bucket did not exist on a fresh MinIO). The `pilot-v1.0` tag waits for the owner's production checks.

## Round 104 — Decisions delegated to the assistant (2026-11-13)
- **User:** "make decisions yourself, choose the most rational and safe options" (on M4's open questions, the gradebook export, the class stats threshold, deactivation and extensions, the export and deletion details). **Decisions (assistant's, owner may overturn):**
  - M4 plan approved (`docs/plans/M4.md`, Decisions): submissions are text and images only (5 per exercise, 2 MB after resizing); a live lab attaches to an existing session; the lab grade is typed; nobody sees another's work. M4 starts locally; the `pilot-v1.0` tag waits for the owner's production checks.
  - **Gradebook export: built now** (M3-T22, a CSV of the class's gradebook for its professor), before any class can be purged; the purge email then names it.
  - **Class stats: only graded cells count toward the five** (M3-T23): missing zeros no longer let one graded student learn that the others scored 0. They still count in the mean once five grades exist.
  - Kept as they are: a deactivation keeps students' extensions (accommodations); a student's export keeps each attempt's own score (their own data); a deletion keeps the answers anonymously (the gradebook stays whole); a draft rattrapage still holds back its category's average (no leak).
- **User** (Round 104, on the M4 decisions): "any file type can be uploaded, size must be less than 10mb each". **Decision:** lab submissions take files of any type, each under 10 MB (replaces "text and images only, 2 MB"); at most 5 per exercise kept; every submitted file served as a download, images previewed (`docs/plans/M4.md`, Decisions).
- **User** (Round 104, on the gradebook export): "use excel file and comma for decimals". **Decision:** the export is Excel by default, grades as number cells (shown with a comma in French Excel); CSV kept on request, with decimal commas (the attendance export's rate too). An absence stays the text "0 (Absent)" so the file keeps who was absent (assistant's choice).
- **User** (Round 105): "morocco already back to its universal time and will not switch time anymore". Checked: Morocco is at UTC+0 for good from 2026-09-20 01:00 UTC (tz 2026c). Go's and Postgres's data had it; the server image's base (distroless, April 2026) and older browsers did not. **Decision:** the server image takes its zone data from the Go toolchain (`ZONEINFO=/zoneinfo.zip`) and logs an error at startup on stale data; the web formats Casablanca instants from the switch on in UTC when the engine's data is stale (`intlZone` in `web/src/i18n/format.ts`, also the date-time field pre-fill and day bounds), so an old phone neither shows times an hour late nor moves an event by an hour when a form is saved. Ships with the next deploy.

## Round 106 — Plan revision (2026-11-13)
- **User** (after M4-T04): "stop after you finish the current task, we need to revise the plan", then asked to go through the remaining milestones task by task.
- **Decisions (owner):**
  - **M4:** all remaining tasks kept (T05 quick feedback, T06 per-student reopen, T07 lab grade → gradebook, T08 import labs, T09 release `v1.1`).
  - **M5:** kept (essay + code questions, file-submission assignments, rubrics, speed grading, student feedback view, quiz review modes, release). Defaults recorded (assistant's, open to the owner): file-submission assignments stay separate from labs; whether rubrics also grade labs is settled in `M5.md`.
  - **M6 (teaching assistants): dropped entirely** — "no need for TA role or any task related". The TA role leaves the plan everywhere (the chat-moderation toggle for TAs included).
  - **M7:** T03 (PWA install) and T04 (web push) **dropped**; T01 notification center, T02 announcements, T05 calendar + iCal, T06 weekly timetable, T07 absence alerts, T08 release kept. Notifications go through the in-app bell and email.
  - **M8 (class chat), M9 (AI assist, BYOK), M10 (assessment depth + sharing), M11 (engagement + early warning), M12 (projects), M13 (PhD supervision):** kept as listed. The backlog is unchanged.
  - **Numbering:** milestone numbers and versions kept; M6 stays marked dropped.
  - **Google sign-in** (M0-T15, M1-T04b): kept, blocked on G4 (domain) and G8 (Google client).
  - **Backups** (M0-T22): kept, deferred as is until G5.
  - **Apogee CSV export** (M3-T18): dropped from the plan.
- Updated: `ROADMAP.md` (§1 roles, §4 milestone table and the revision note, §4b M6/M7, M3-T18), `STATUS.md`, `CONTEXT-PROMPT.md`.
- **User** (2026-11-14, on a note that a submitted, never graded assignment drops from the final unseen): "fix it". **Decision (M5-T02d):** work handed in and not graded is marked in the gradebook's grid, and publishing its column asks for a confirmation (`409 ungraded_work` without it); M5-T02c (extensions) parked on its branch meanwhile.
- **User** (2026-11-14): wipe the production database and fill it with realistic Moroccan data (several orgs, professors, classes of 30 students; attendance, quizzes, labs, live labs, grades; courses with full content and question banks of every kind) "that expose all features implemented in the system up to now". **Choices (asked):** wipe without a dump (production held 4 accounts, 4 orgs, 2 classes, 1 member); keep only the platform admin; 3 orgs × 3 professors × 3 classes × 30 students; deploy local `main` first so the seed covers M5-T02b to T03b (deployed in PR #106 at `d775fad`, migration 77). SSH to the server as `jassam@152.70.152.165` (owner, 2026-11-14). The seed tool is a separate branch (`docs/ops/demo-seed.md`); seeded addresses never deliver mail and the seed queues no job.
  - **Done 2026-11-14:** production wiped (platform admin kept) and seeded with the demo seed (branch `worktree-agent-a176b3b1bd1be6436`, commit `f6f2b79`, `backend/cmd/demoseed`, `docs/ops/demo-seed.md`; not merged into `main`): 2 orgs (FST Mohammedia, ENSA Marrakech) × 3 professors × 3 classes × 30 students, plus an archived class; 734 files; 1m10s. API restarted; read-only smoke check through the public URL, both orgs: 488 calls, 0 failures. Post-deploy e2e of `d775fad` green. Owner's scope change in passing: 2 orgs instead of 3; default demo passwords kept.
- **M5-T04b (2026-11-14, delegated):** the assignment's speed grader, web only; decisions and the review's findings in `docs/specs/rubrics.md` (Speed grader: an assignment). Not deployed (rule 11).
- **M5-T04c (2026-11-15, delegated; owner: "continue"):** the speed grader of a quiz's essay or code question, web only, over the page shared with the assignment's; decisions and the review's findings in `docs/specs/rubrics.md` (Speed grader: a quiz question). Not deployed (rule 11).
- **M5-T05 (2026-11-15, delegated; owner: "continue"):** the student's feedback under a published assignment's grade (the comment; the rubric's detail when "Montrer la grille" is on, never on an overridden cell); quizzes' essay feedback left for T06. Decisions and the review in `docs/specs/rubrics.md` (The student's feedback). Not deployed (rule 11).
- **M5-T06 (2026-11-15, delegated; owner: "go ahead with remaining tasks in this milestone with no interruption"):** quiz review modes (score, answers, answers and key) once the quiz is closed for everyone and its grades published; the setting changeable in any state; the answer comment in both modes; never the grading notes. Decisions in `docs/specs/attempts.md` (Review modes). Not deployed (rule 11).
- **M5-T07a (2026-11-15, delegated):** M5 data rights; essay/code grades and comments exported once published and closed for everyone whatever the review mode (access right, law 09-08), the rubric detail under "Montrer la grille". Details in `docs/specs/data-rights.md`. Not deployed (rule 11).
- **M5-T07b (2026-11-15, delegated):** M5 journey, Lighthouse on the speed graders and the review, release note `v1.2`; no speed-grading load test (not a hot path). Tag waits for the owner's "deploy".
- **User** (2026-11-15): "deploy" → M5-T04 to T07 deployed (PR #107, `009b9ee`, e2e green); "add favicon with letter k" → `web/public/favicon.svg`, a white K on the brand violet (PR #108). Tag `v1.2` waits for the production checks.
- **User** (2026-11-15): "continue" → M7 planned under the delegation (Round 104): `docs/plans/M7.md` (durable notifications beside the event log, kept 90 days; email per category; announcements; calendar and a tokenized iCal feed; timetable creating planned sessions 14 days ahead; absence limit per class, off by default). T01 split into T01a–T01d; T01a started.
- **M7-T01a (2026-11-15, delegated):** notifications core on the server (`docs/specs/notifications.md`); per active org, admin empty, impersonation read-only; reviewed, merged locally. Not deployed (rule 11).
- **M7-T01b (2026-11-15, delegated; owner: "continue"):** the bell in the header (`docs/specs/notifications.md`, The bell); merged locally. Not deployed (rule 11).
- **M7-T01d2 (2026-11-15, delegated):** the email-preference switches on `/account` (student "Me", professor account page); merged locally. Not deployed (rule 11).
- **User** (2026-11-15): "every email notification feature should be gated with a switch, all email notifications are disabled by default" → M7-T01d3 (ROADMAP §2.9 rule 12): all categories off by default; join decisions (`join_decisions`), justification decisions (`absence`) and the purge notice (`purge_notices`, professor) gain switches; the account emails stay always on (decided under the delegation: they are the sign-in/security flow, not notifications). Risk accepted by the owner's rule: a professor who never turns purge notices on is not emailed before an archived class is purged.
- **User** (2026-11-15): "toggles on both sides … professors have toggles in class settings to let notification emails be sent or not to students about class events" → M7-T01d4: per-class switches by the professor, the student's switch AND the class's switch both needed, class switches off by default.
- **User** (2026-11-15): "this warning should go always" (the purge notice) → M7-T01d3a: `class_purge_notice` always sent to an active owner, no switch (ROADMAP §2.9 rule 12 updated); the T01d3 accepted risk is gone.
- **User** (2026-11-15, on T02b's finding that the web always reads and writes dates in `Africa/Casablanca` while the server uses the org's zone): "yes, create its own task to always rely on org timezone" → M7-T09 (`docs/plans/M7.md`): every date and wall-clock field in the web uses the org's zone (the active org for a professor, the class's org for a student, the org for the admin), never a default for signed-in data; built next, before T05.
- **User** (2026-11-16): "complete both tasks and finish up m7 and merge and deploy everything without stop" → M7-T08 split into T08a (data rights) and T08b (journey, Lighthouse, fan-out check, release note); both built, reviewed and merged, then local `main` deployed without asking again (the owner's "deploy" for M7). Tag `v1.4` still waits for the production checks.
- **User** (2026-11-17): "version seems ok, set the tag" → annotated tag `v1.4` on `36ee201` (the deployed commit), pushed; the release note's remaining owner items (Arabic copy, Lighthouse on production, a real inbox) stay unticked.
- **User** (2026-11-17): "continue" → M8 planned under the delegation (Round 104): `docs/plans/M8.md` (class channel + professor↔student DMs, off by default per class; ids-only events; 20 messages/10 s; attachments ≤ 10 MiB; delete, mute, report; unread/typing/presence; no chat emails or bell except reports).
- **M8-T01a (2026-11-17, delegated):** class chat server (`docs/specs/chat.md`); reviewed, fixes applied, merged locally. Not deployed (rule 11).
- **M8-T01b (2026-11-17, delegated):** class chat screens (`docs/specs/chat.md`, Screens); reviewed, fixes applied, merged locally. **User:** "stop when current task finish" → work stops after T01b; next is M8-T02 (DMs). Not deployed (rule 11).
- **User** (2026-11-18): audit `web/` against the modern-web-guidance skill, then "ok add them in to the milestone" → three M8 tasks before the release (`docs/plans/M8.md`): T07 dialogs, focus, form errors (fixes the busy-modal Esc bug); T08 control sizing, fonts, images; T09 Trusted Types and security headers (reviewer). Prose keeps the full width (Round 81).
- **User** (2026-11-18): "for m9 record that connectors for anthropic and gemini are required along with chatgpt" → M9-T03 (native Anthropic and Gemini adapters) is required, no longer "if still needed"; v1.6 ships connectors for OpenAI (ChatGPT), Anthropic (Claude) and Google Gemini (`ROADMAP.md` §4b M9). `docs/plans/M9.md` carries it when written.
- **User** (2026-11-18): "in m9, the notice should be optional and controlled by the professor in a toggle in class settings" → M9-T07: the students' AI notice is a per-class switch in the class settings, set by the owner professor (`ROADMAP.md` §4b M9). Default: on (owner, 2026-11-18, "…toggle in class settings on"); the professor may turn it off.
- **M8-T04a/T04b (2026-11-18, delegated):** chat moderation, server then screens (`docs/specs/chat.md`); each reviewed, fixes applied, merged locally. Not deployed (rule 11).
- **M8-T05a (2026-11-18, delegated):** chat read marks, unread counts, typing and presence, server (`docs/specs/chat.md`); reviewed, fixes applied, merged locally. Not deployed (rule 11).
- **M8-T05b (2026-11-18, delegated):** unread badges, read marks, typing and presence screens (`docs/specs/chat.md`); reviewed, fixes applied, merged locally. **M8-T05 done.** Not deployed (rule 11).
- **M8-T07 (2026-11-18, delegated):** dialogs, focus and form errors from the modern-web-guidance audit (`docs/specs/web-app.md`); reviewed, fixes applied, merged locally. Decided: error toasts announced politely (one live mechanism, guide `ui-components/persistent-toast-notifications`). Not deployed (rule 11).
- **M8-T08 (2026-11-19, delegated):** control sizing, fonts and images from the modern-web-guidance audit (`docs/specs/web-app.md`); reviewed, fixes applied, merged locally. Decided: no `font-size-adjust` (it rescaled Arabic text in the French UI; the metric-matched fallback faces keep the swap stable); tight groups of small buttons get `pointer-coarse:gap-3` so 48px tap areas never cover a neighbour; the reset page has no hidden username (the reset link carries only a token). Not deployed (rule 11).
- **User** (2026-11-18): "when m8 finishes, merge and deploy it without asking" → once M8's last task (T06 ★, after T05, T07–T09) is built, reviewed and merged locally, local `main` is deployed without asking again (the owner's "deploy" for M8). Tag `v1.5` still waits for the production checks.
- **M8-T09 (2026-11-19, delegated):** Trusted Types and security headers (`docs/specs/web-app.md`, `docs/specs/auth.md`); reviewed, fixes applied, merged locally. Decided: Trusted Types enforced at once (clean e2e in three browsers) instead of Report-Only first; the old session cookie name read for one release, turned off in M9-T01. Not deployed (rule 11).
- **User** (2026-11-19): "for m9 org key, an admin need to enable it per class to be used by a professor of that class" → M9-T01: the org default AI key serves a class only once an admin turns it on for that class (off by default); a professor's own key needs no switch (`ROADMAP.md` §4b M9).
- **User** (2026-11-19): "continue without stopping until you finish m8 and merge and deploy everything", then "stop after you deploy m8" → work stops once v1.5 is deployed and verified; M9 does not start until told.
- **M8-T06a (2026-11-19, delegated):** chat messages in the student export; deletion and purge proven by tests (`docs/specs/data-rights.md` "M8"); reviewed, fixes applied (moderation audit meta names the member, not the account), merged locally. Not deployed (rule 11).
- **M8-T06b (2026-11-20, delegated):** journey, chat fan-out load check, Lighthouse, release note `v1.5`; reviewed, fixes applied, merged locally. Decided: the invite link limit is env-configurable (rule 9) and raised for local e2e. **M8 done**; deployed at the owner's word (2026-11-18/19).
- **User** (2026-11-19): "continue" → M9 planned under the delegation (Round 104): `docs/plans/M9.md` (AI off without `AI_KEYRING`; AES-GCM keys bound to their row by AAD; own key first, org key only where the admin turned it on per class; async requests through jobs; drafts and suggestions the professor must accept, kept 7 days; pseudonymized prompts; caps before features). T01 split into T01a–T01c; T01a started.
- **M9-T01a (2026-11-19, delegated):** AI keys on the server (`docs/specs/ai.md`); reviewed, fixes applied (row lock on save, base URL length), merged locally. Decided: two key tables (owner RLS / org RLS) instead of one; a changed base URL needs the key typed again. Not deployed (rule 11).
- **M9-T01c (2026-11-19, delegated):** production reads only `__Host-kourassa_session`; the v1.5 rollout code removed (`docs/specs/auth.md`); reviewed, merged locally. Accepted: a device unused since v1.5 signs in again. Not deployed (rule 11).
- **M9-T01b (2026-11-19, delegated):** the AI key screens (`/account` card for the professor; org keys and the per-class org-key switch on the admin's org page; `docs/specs/ai.md` "Key screens"); reviewed, fixes applied (mutation cache cleared, key field not a password field, e2e robustness), merged locally. Decided: the key field is CSS-masked text so browsers never store it as the site password; `make dev` carries a fixed dev-only `AI_KEYRING`. Not deployed (rule 11).
- **M9-T02c (2026-11-19, delegated):** "Tester la clé" on the professor's key rows, result live from `ai.request_done` (`docs/specs/ai.md` "Key test screen"); reviewed, fixes applied (the fake's readiness checked in `e2e-local`, a start 404 just reloads the list), merged locally. Decided: a local fake provider (`cmd/aifake`) in `make dev` and `make e2e-local`; a plain-http loopback base URL is accepted on save only with `AI_ALLOW_INSECURE_LOCAL` (never in production). Not deployed (rule 11).
- **M9-T03 (2026-11-19, delegated):** Anthropic Messages and Gemini generateContent adapters, same contract as OpenAI (`docs/specs/ai.md` "Anthropic and Gemini adapters"); reviewed, fixes applied (Gemini 503 counts as busy), merged locally. Decided: an overload (Anthropic 529, Gemini 503) is `ai_provider_busy`, not an error; the fixed hosts are replaceable only by a loopback fake in insecure-local mode. Not deployed (rule 11).
- **M9-T06a (2026-11-19, delegated):** caps and usage, server side (`docs/specs/ai.md` "Caps and usage"); reviewed, fixes applied (a price left out of a key save is kept, windows on the database clock, more tests), merged locally. Decided: M9-T06 split into T06a server and T06b screens; every request kind and status counts toward the monthly cap; the professor's month is Casablanca's, the org budget's is the org's zone; in-flight requests may pass the budget by their own tokens; estimates need both prices and use the current ones. Not deployed (rule 11).
- **M9-T06b (2026-11-19, delegated; owner chose this session over a parallel one):** the usage screens (`docs/specs/ai.md` "Usage screens"); reviewed, fixes applied (usage refreshed after a key's price change, more admin tests, Arabic grammar), merged locally. Decided: the key dialog always sends both prices (empty clears); the current month comes from the server; the admin's usage is not live (no topic), it reads again on focus and save. Not deployed (rule 11).
- **M9-T07 (2026-11-19, delegated):** per-class AI comment language and the students' AI notice (`docs/specs/ai.md` "Class AI settings"); reviewed, fixes applied (`null` no longer turns the notice off), merged locally. Decided: the notice shows only where AI is set up on the server as well as the class switch (on by default); shown to pending members too. Not deployed (rule 11).
- **M9-T04a (2026-11-19, delegated):** question generation, server side (`docs/specs/ai.md` "Question generation"); reviewed, fixes applied (tokens kept when a course goes mid-call, output cap left to the provider, 8 AI worker slots, random fence), merged locally. Decided: generated kinds are single, multiple, true/false, numeric and short text only; the org key also needs an active membership and an unarchived class; provider calls may take 120 s. Not deployed (rule 11).
- **M9-T04b (2026-11-19, delegated):** the generation screens in the bank (`docs/specs/ai.md` "Generation screens"): generate dialog, recent generations, drafts accepted, edited then accepted, or discarded, live on `ai.request_done`. Decided: a discard needs no confirmation; the panel hides on any failure to read the keys; a typed `IA` tag is dropped (the server adds it). Not deployed (rule 11).
- **M9-T05a (2026-11-19, delegated):** grading suggestions, server (`docs/specs/ai.md` "Grading suggestions"): the student's text pseudonymized (`[étudiant]`) and framed as untrusted, rubric levels by label (unknown dropped), points clamped, nothing graded, kept 7 days. Decided: students get `403` (route class) rather than `404`; the work is read at run time, never stored; an archived class or org at run time fails `class_read_only`. Not deployed (rule 11).
- **M9-T05b (2026-11-19, delegated):** the grading suggestion screens (`docs/specs/ai.md` "Suggestion screens"): an "Assistant IA" panel in both speed graders, Suggérer, live result, Appliquer fills the form without saving. Decided: Appliquer merges over what the professor chose (criteria the AI left out are kept) and never blanks a comment; a suggestion from another rubric snapshot or other points cannot be applied, one from an older revision can (said); the panel is hidden on an archived class. Owner, same day: balance models (Sonnet for simple, straightforward work, Opus where decisions are needed). Not deployed (rule 11).
- **M9-T08a (2026-11-19, delegated):** data rights for M9 (`docs/specs/data-rights.md` "M9"). Found: a deleted student's suggestions survived (her member row moves to the "former" account, so no cascade); migration 00102 deletes them in `app_purge_student`. Decided: a disabled account (former or admin-disabled) gets no suggestion, neither at the start (404) nor at run time (`ai_target_gone`, no provider call); `ai_requests` stay (ids and tokens, the professor's usage). **Owner, same day:** "when you finish current task deploy": T05 and T08a deployed with the rest of M9 so far (the release T08b and the tag wait).
- **M10 planned (2026-11-19, delegated):** `docs/plans/M10.md`. Decided: pools ("Tirage") belong to the quiz with frozen candidates, one points value per draw so every attempt has the same total, a fresh draw per attempt; matching one-to-one with distractors (selects), ordering scored by neighbouring pairs (up/down buttons), cloze with typed or list blanks in `{{…}}` beside the word bag; partial credit on by default for the three; AI generation keeps its five kinds; drop-lowest built off by default; T01 split into T01a–T01c, T02 and T03 into server and screens. Not started.
- **Parallel work (owner, 2026-11-20):** parallelize tasks whenever possible and start the next task as soon as one is done or in review, pausing only to avoid conflicts while fixes or merges land; same approach, faster. Recorded as ROADMAP §2.9 rule 14 and in `AGENTS.md`.
- **UX redesign planned (owner, 2026-11-20):** the UI must match the Design canvas "Kourassa — Accueil de classe" exactly (fonts, colors, spacing, shapes), and every feature or counter drawn there must be built with its backend; foundation (theme, kit, utilities) before screens. Plan `docs/plans/UX.md` (UX0–UX13), mockup snapshot and spec in `docs/ui-redesign/`. Owner chose: rail = Classes, Calendrier, Cours, Grilles; finish all of M10 first, then UX0. Supersedes Poppins (Round 87), the smsgate palette (Round 73) and full-width pages (Round 81) once UX0 lands.
- **M10-T04b (2026-11-20, delegated):** copying from a shared course (`docs/specs/courses.md` "Copying from a shared course"). Decided: the copier gets their own files rows naming the owner's objects (no bytes copied, an object goes with its last row, the delete job checks under an advisory lock); a copy refused (409) when the source changed under it, a pre-existing broken reference copied as it is.
