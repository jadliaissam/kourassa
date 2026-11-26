# Kourassa — task status

Authoritative build plan: `docs/plans/ROADMAP.md` (milestones, task specs, acceptance checks). Decision history: `docs/plans/PLAN.md` (Interaction Log). Post-pilot milestones M4–M13 are detailed in `M<n>.md` before they start.

Legend: `todo` · `doing` · `review` · `done` · `blocked (reason)`. ★ = release task (tag + release note + demo checklist).

> **Finished tasks are archived** in `docs/plans/STATUS-ARCHIVE.md` (moved 2026-11-24 to save tokens). **Agents: ignore the archive unless the owner explicitly asks you to check it.** Add new finished rows to this file as usual; the controller moves them to the archive when they pile up.

## Housekeeping (before M0-T01)
- [ ] H1. Move `github_token.txt` and `r2_secret.txt` out of the project folder before `git init` (and rotate both credentials, since they sat in plain files)

## Gate (details in ROADMAP.md section 5; G2, G3, G9 done in Round 69)
- [ ] Replace the GHCR pull credential in CapRover with a `read:packages`-only token
- [ ] G4. Domain + DNS + HTTPS
- [ ] G5. R2 backup bucket + scoped token, 30-day lifecycle (M0-T22) — CapRover env has `CHANGE_ME` placeholders
- [ ] G6. R2 `kourassa-files` bucket + scoped token + CORS (M0-T21) — interim: production files on CapRover MinIO `kourassa-minio` (Round 77, scoped key `kourassa-api`, root credentials in `~/.kourassa/`); switching to R2 needs the presigned tests to pass against it
- [ ] G7. SMTP credentials + SPF/DKIM/DMARC — partly: production sends through the owner's Gmail (`MAILER=smtp`, smtp.gmail.com:465, since 2026-10-30; password in `~/.kourassa/smtp_password`); a domain sender with SPF/DKIM/DMARC waits for G4
- [ ] G8. Google OAuth client (M0-T15)
- [ ] G11. Uptime monitor on `/healthz` (M0-T24)


## M0 — Foundation + admin (`pilot-v0.1`)
| ID | Task | Status |
|---|---|---|
| M0-T07 | i18n + RTL + Arabic font + time formatting | done 2026-10-30 (PR #12); Arabic font Cairo picked (PR #17); owner review of the Arabic copy and screenshots still open |
| M0-T08a | Visual refresh: smsgate look, palette and motion | done 2026-10-30 (PR #19); owner review of the deployed pages open |
| M0-T09 | Jobs queue + sweeper + mailer | done 2026-10-30 (PRs #13, #14); live delivery check waits for G4 + G7 |
| M0-T15 | Google OIDC | blocked (G4 domain, G8 Google OAuth client) |
| M0-T16 | Professor account actions + audit log UI | done 2026-10-30 (PR #32); owner check on production open |
| M0-T22 | Backups + restore drill | deferred (owner, Round 78; needs G5) |
| M0-T23 | Admin home | done 2026-10-30 (PR #45); backup line waits for M0-T22 |
| M0-T24 ★ | M0 release (`pilot-v0.1`) | todo |

## M1 — Classes + QR attendance (`pilot-v0.2`, checkpoint `pilot-v0.2-rc1` after M1-T15)
| ID | Task | Status |
|---|---|---|
| M1-T04b | Student Google sign-in + linking | blocked (M0-T15: G4 domain, G8 Google OAuth client) |
| M1-T15 | Check-in load test (gate for the first real class) | done 2026-11-01 (PR #79; tag `pilot-v0.2-rc1`); the real-server run waits for the owner |
| M1-T24 | Feedback form (professors) | done 2026-10-31 (PR #64); owner check of a real feedback email on production open |
| M1-T25 | Landing page + contact form | done 2026-11-05 (PR #94, #95, #96); the domain root waits for G4; owner check of a real contact email on production open |
| M1-T26 ★ | M1 release (`pilot-v0.2`) | done 2026-11-05 (PR #97); tag `pilot-v0.2` waits for the owner's checks (`docs/releases/pilot-v0.2.md`) |

## M2 — Courses + materials (`pilot-v0.3`)
| ID | Task | Status |
|---|---|---|
| M2-T10 ★ | M2 release (`pilot-v0.3`) | doing: prepared and deployed in PR #101 (with M2-T10a: live course edits, class page layout shift); tag waits for the owner's production checks |

## M3 — Quizzes + gradebook (`pilot-v1.0`)
| ID | Task | Status |
|---|---|---|
| M3-T21 ★ | M3 release (`pilot-v1.0`) | done 2026-11-13 (deployed with PR #104); the `pilot-v1.0` tag waits for the owner's production checks (`docs/releases/pilot-v1.0.md`) |


## M4 — Labs (`v1.1`; plan `docs/plans/M4.md`, approved 2026-11-13 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M4-T02 | Normal labs + submissions | split into T02a, T02b (rule 2) |
| M4-T09 ★ | Release `v1.1` | split into T09a–T09d (rule 2) |
| M4-T09c | Load check (60 students, images, live lab) | tool done locally 2026-11-13; the 2-hour run stopped by the owner at 1 h 23 min (0 errors so far, no report): a complete run is owed |
| M4-T09d ★ | Journey, Lighthouse, release note, tag `v1.1` | done 2026-11-13, deployed (PR #105) except the tag (waits for the deploy and the owner's checks, `docs/releases/v1.1.md`) |
## M5 — Open answers + rubrics (`v1.2`; plan `docs/plans/M5.md`, approved 2026-11-13 under the owner's delegation; started at the owner's word while M4-T09c/T09d finish)
| ID | Task | Status |
|---|---|---|
| M5-T01 | Essay + code question types | split into T01a, T01b, T01c (rule 2) |
| M5-T02 | File-submission assignments | split into T02a, T02b, T02c (rule 2) |
| M5-T07 ★ | Release `v1.2` | done 2026-11-15, deployed (PR #107); tag waits for the owner's production checks |
| M5-T07b ★ | Journey, Lighthouse, release note, tag `v1.2` | done 2026-11-15, deployed (PR #107) except the tag (waits for the owner's production checks, `docs/releases/v1.2.md`) |
## M7 — Notifications, calendar, alerts (`v1.4`; plan `docs/plans/M7.md`, written 2026-11-15 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M7-T01 | Notification center | split into T01a–T01d (rule 2) |
| M7-T01d | Email preferences | split into T01d1, T01d2 (rule 2) |
## M8 — Class chat (`v1.5`; plan `docs/plans/M8.md`, written 2026-11-17 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M8-T06 ★ | Release `v1.5` | done 2026-11-20 (T06a, T06b; deployed); tag waits for the owner's checks (`docs/releases/v1.5.md`) |
## M9 — AI assist, BYOK (`v1.6`; plan `docs/plans/M9.md`, written 2026-11-19 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M9-T01 | Key storage | split into T01a, T01b, T01c (rule 2) |
| M9-T08 ★ | Release `v1.6` (T08a data rights, T08b journey + note) | done 2026-11-19 (T08a, T08b; T08b local, merge pending); the `v1.6` tag waits for the owner's production checks with a real key of each provider (`docs/releases/v1.6.md`) |
| M9-T09 | Prompts: class system prompt, section prompt (generates section content), professor prompt (sent with every AI prompt, question bank included) | todo (owner request 2026-11-19; recorded in `docs/plans/M9.md`) |
## M10 — Assessment depth + sharing (`v1.7`; plan `docs/plans/M10.md`, written 2026-11-19 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M10-T01 | Question pools (pick N) | split into T01a, T01b, T01c (rule 2) |
| M10-T02 | Matching + ordering types | split into T02a, T02b (rule 2) |
| M10-T03 | Cloze type | split into T03a, T03b (rule 2) |
| M10-T04 | Course / bank sharing with named professors (read/copy/edit) | split into T04a, T04b, T04c1, T04c2, T04d (M10.md): all done locally 2026-11-20; next is T07 |
| M10-T04c | Sharing: the screens | split into T04c1, T04c2 (rule 2: the dialog and lists, then the role limits across the outline, items and bank, and the copy dialogs) |
| M10-T06 | Progress-prerequisite release | split into T06a, T06b (rule 2) |
| M10-T07 | Admin merge of duplicate student accounts | split into T07a, T07b (spec `docs/specs/student-merge.md`) |
| M10-T07c | A professor deletes a student from a class permanently (owner request 2026-11-20) | split into T07c1, T07c2 (spec `docs/specs/class-members.md` "Deleting a student from a class permanently") |
| M10-T08 ★ | Release `v1.7` (T08a data rights, T08b journey + note) | done 2026-11-20, deployed with PR #117 (merge `34b8639`, migrations 00111–00116; tag `v1.7` pushed). Owner's production checks of the release note still open |

## M11 — Engagement + early warning (`v1.8`; plan `docs/plans/M11.md`, 2026-11-20)
| ID | Task | Status |
|---|---|---|
| M11-T01 | Points with professor-defined rules | split into T01a, T01b |
| Known issue (2026-11-20) | Intermittent layout shift on the quiz screens in the e2e (`matching-ordering`, `cloze`, `quiz-take` assert < 0.01 and failed once each in a full `make e2e-local` run, then passed alone; `docs/perf/quiz-m10.md` measured 0.040–0.046 on cold phone loads of matching and ordering, the navigation row moving while the lazy answer chunk loads). Not caused by M11 (`web/src/quiz` unchanged since `v1.7`). A fix (a reserved height for the lazy answer fallback, or preloading the chunks at the attempt's start) is a follow-up; `matching-ordering.spec` also had a race (the shuffle already showing the target left nothing answered), fixed | open |
| M11-T02 | Badges + leaderboard | split into T02a, T02b |
| M11-T02b | Badges + leaderboard: screens + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: opt-in assertions made real, bell kind unit tests, Retirer dialog reset and 404 close, class refresh on `class_read_only`, a notice when the board is switched off during a join). Web tests, lint, typecheck, build green; e2e `badges` (leaderboard test) and `engagement` green. Decisions: a leaderboard switch added to the settings card (nothing could turn the board on); the opt-in shows on the student's page only, not the Students tab. Not done / risks: the badge e2e waits for the 5-minute sweep and is `test.slow()` (a configurable sweep interval is a follow-up, owner's call); the slow badge e2e was not rerun after the review fixes; a student opted in while the board is off cannot leave until it is on again; the professor's page does not update live on an award; `engagement.studentsSee` text does not mention the leaderboard |
| M11-T03 | Transparent at-risk flags | split into T03a, T03b |

## Hand-off (2026-11-21, controller) — read this first in a new session
**Where we are.** UX redesign (`docs/plans/UX.md`) paused after `UX10-T02s` per owner request (2026-11-24); `M12` done (`v2.0`, `788f1fa`) and deployed (`8cfba71`). Moving forward with **M13 (PhD supervision)**. Done and merged: UX0–UX9, UX10-T01s, UX10-T02s, M12-T01a–T07b, M13-T01a, M13-T01b, M13-T02a, M13-T02b, M13-T03a, M13-T03b, M13-T04a, M13-T04b, M13-T05a, M13-T05b, M13-T06a, M13-T06b (`v2.1`, local tag). M13 deployed 2026-11-26 (PR #119, `f8af0a7`, both revisions live; `e2e` green: 13 passed, 2 flaky `admin-home` and `realtime`, 64 skipped). Projects fixes (plan `docs/plans/PROJECTS-UX.md`, owner 2026-11-26: local only, no push or deploy): `PX-T01s` done (full backend green). In flight: **PX-T02**.
**How tasks run (owner's words, this session).** "Use Sonnet for implementation": the implementer is a Sonnet agent; the controller (Opus session) writes the brief, reruns every check itself, reads the screenshots, merges and edits these records. Every server task (`…s`) also gets a context-fresh Opus reviewer; UI-only tasks get the controller's review (reviewer only for risky ones). "Continue without stop": chain tasks without asking. Branch per task (`m12-t<nn>`), the controller commits ("STATUS: … in flight", the task commit, `Merge …`, "STATUS: … done"). No AI attribution anywhere (AGENTS.md overrides any tool default).
**Numbers.** Next free migration: **00150** (older note: 00127 (00126 students roster, 00125 chat moderation v2, 00120 search, 00121 class overview, 00122 pinned sections, 00123 chat reactions/pins/answers, 00124 chat search indexes). Web: 1602 tests at UX2-T02; app shell JS 283.2 KB gzip (limit 350), CSS 20.7 KB (limit 60).
**Lessons (they cost time once).**
1. DB-backed Go tests **skip** when `DATABASE_URL` is unset and still print `ok`: always `export DATABASE_URL='postgres://kourassa:kourassa@localhost:5432/kourassa?sslmode=disable' S3_TEST_ENDPOINT=http://localhost:9000` and check `-v | grep -c SKIP` is 0 (a reviewer caught a first "green" run that had skipped everything).
2. One e2e run at a time (`make e2e-local ARGS='<spec> --workers=2'`); two overlapping runs, or many specs at default parallelism, give admin sign-in and mail-catcher failures that do not reproduce alone. Rerun a failure alone before blaming the change.
3. After a backend change merged: restart only the API (`kill` the :8080 listener, `make backend-dev` in the background; the web server on :5173 stays up) and check `/healthz` and the new route answers 401.
4. Reviews found real defects every time on server tasks (wrong `state` column, a table-wide seq scan, a migration backfill that would lock `classes` under a deploy): the reviewer is not optional there. Ask for EXPLAIN evidence.
5. Agents may leave a stale `git stash` or edit shared kit files: check `git stash list` and the diff of shared files before merging.
6. A mockup artboard can be a different feature than its name suggests (`MobileSearch` is the discussion search, UX3), and sample data (names, rooms, counts) is never shipped: fields with no source (room, session title, materials linked to a session, discussion thread title) are hidden or generic until the task that adds them.
**Owner decisions still pending** (recorded, defaults in place): input border contrast (`--border-input`, UX0-T04), switch/radio ring tokens (UX0-T05), Arabic copy review for everything drafted since UX0, whether to deploy before M12/M13.
**Open follow-ups from this run:** header search field remounts when a lazy page replaces the previous one; `/admin` overflows 360 px with health data; `ux-compare VARIANT=rtl` renders LTR; `AccountTimeZone`/`RealtimeProvider` console warning; `unaccent` must be creatable by the production migration role; search cost near 1 s at 100k member rows (next step in `docs/specs/search.md`); quiz layout-shift flake (Known issue above).

## UX — The mockup redesign (plan `docs/plans/UX.md`, written 2026-11-20 at the owner's request)
Reference: Design canvas https://claude.ai/artifact/ACzJ3BvbpJFcnBMkNqzC6U, snapshot in `docs/ui-redesign/mockups/` (70 artboards), spec `docs/ui-redesign/design-spec.md`, gaps `docs/ui-redesign/screen-map.md`. Owner 2026-11-20 (final): starts **right after M11** (M12 and M13 after the redesign; supersedes the earlier "after M13"); a feature with no artboard gets a design in the new system (screens without artboards: M10 sharing, M11 points, badges, leaderboard, risk); the canvas was re-fetched the same day and is identical to the snapshot; the rail holds Classes, Calendrier, Cours, Grilles (D3, D16).
| ID | Task | Status |
|---|---|---|
| UX1-T02 | ⌘K search (header field, popover, recent queries, phone search page) | done 2026-11-21 (local; implementer Sonnet, controller review: checks rerun, popover and phone shots read, `search` and `header` e2e rerun at 2 workers; no separate reviewer: UI only over the reviewed T02s read). Professor header only: combobox (ARIA 1.2 listbox), ⌘K / Ctrl+K (ignored while a dialog is open), arrows/Home/End/Enter/Esc, groups Devoirs, Quiz, TP, Supports, Classes, Étudiants, states (hint under 3 characters, skeleton, empty, error with retry), recent queries (5, text only); phone: icon in the top bar and a page `/workspace/$orgId/search`. Web 1596 tests, lint, typecheck, build, budget (shell 282.9 KB); e2e `search`, `header`, `courses`, `invite-accept`, `orgs` green. Decisions: recents key `kourassa.search-recents.<accountId>` is deliberately NOT in `DEVICE_KEYS` (those survive logout; a shared device would keep the last professor's student-name queries), dropped by logout's Clear-Site-Data, not written under impersonation; on phones the org button is the icon (the header overflowed 360 px before) and the name is its accessible name. Note: the `MobileSearch` artboard is the discussion search (messages, files), UX3-T03s/T05; only its field pattern (pill + Annuler) was reused. Risks: each page renders its own `ProfessorShell`, so the header field remounts when a lazy page replaces the previous one (text typed in that instant is lost); no match highlighting; no Delete key for recents; the console warning (`AccountTimeZone`/`RealtimeProvider`) is still not investigated |
| UX3-T04s | Moderation v2 (backend + spec `chat.md`, migration 00125) | done 2026-11-21 (local; implementer Sonnet, reviewer Opus: nothing blocking, six should-fix applied). Report kinds (enum + details), decisions `POST …/reports/{id}/decision` (delete, mute until, warn by DM, dismiss; one transaction, decided once, audited), mute with an end (`class_members.chat_muted_until`, expiry by comparison on one clock, no sweeper; a decision never shortens a mute), owner reads: report review (reporter note, author, stats for the semester in the org zone, history ≤20, around-message context), recent decisions (keyset), open/handled counts. Reporter anonymity tested everywhere. 00125 also redefines `app_delete_class_member`, `app_merge_students`, `app_purge_student` (one step each; diffed against the previous bodies). Plan test as `kourassa_app` found and fixed three slow shapes plus a full-table unread count in `ChatClass`. Full backend suite, vet, gofmt, web lint/typecheck/1625 tests green. Not done: no screens (UX3-T06/T07); `ChatDMList` has the same unread-count shape as the one fixed in `ChatClass` (follow-up: check its plan); `chat_messages_author_idx` overlaps `chat_messages_sender_channel_idx` (write cost, revisit); other open reports on the same message stay open; the client must refetch at `muted_until` (no expiry event) and URL-encode cursors |
| UX4-T06 | Student profile (professor's screen, desktop/tablet) | done 2026-11-22 (local; implementer Sonnet, reviewer Opus: one blocker and twelve should-fix applied: page state keyed by member so prev/next never carries a DM or note draft, alert in one decimal and naming the rule that fired, reminder hint by real cause, strip limited to closed sessions, neutral tone for empty categories, gap-3/md:gap-4 spacing between blocks at the owner's request). Header card with prev/next (list order kept in sessionStorage), alert banner, KPIs, attendance strip with per-group rates, course progress, grades, activity feed, discussion stats, "Envoyer un rappel" (bell only), `student.reminder` bell sentence fr/ar. Web 1830 tests, lint, typecheck, build, budget. Not done: e2e not run (no seeded admin credentials here), no screenshot comparison, no "Justifier" button or ⋯ menu from the mockup, rattrapage/dropped markers still from the old `/grades` read, reminder email waits for an owner decision (category + template), arrows follow the desktop list only (phone: UX4-T07) |
| UX8-T04 | Quiz results (QuizResults, MQuizResults) | done 2026-11-24 (local, merged `bc9a691`; implementer Sonnet, controller review: frontend only, tsc, lint, build, budget green, quiz tests green, full vitest 1909/1910 with 4 files failing identically on a clean tree: CRLF checkout of `index.css` and one `StudentsPhone` test, not this task). Open or closed quizzes now open on the results screen at the builder route (drafts and scheduled keep the builder): KPIs, histogram, success per question, students table with excuse, publish, browser CSV export, phone layout. Owed: visual comparison (1440, 390, Arabic RTL, dark) and the e2e run in CI (five specs edited unrun: cloze, m5, matching-ordering, m10, quiz-pools). Deferred: server export and XLSX, un-publish stays in the gradebook, phone histogram shows all ten labels, the Arabic copy is a draft. |
| UX9-T01s | Assignment stats, reminders, late penalty (class rule; migration 00136) | done 2026-11-24 (local; implementer Sonnet, reviewer Opus: 0 blocking, 3 should-fix applied: the stored penalty is clamped to the points lost, a graded submission is closed past the due date (`409 assignment_closed`, spec `assignments.md`), the `assignment_feedback` CHECKs are `NOT VALID` then validated). Go tests `assignments`, `grading`, `server` green, 0 skips, run in a Linux container (see the Docker note below). Open: the list's stats read up to 200k rows per page load on huge classes; "Relancer" is allowed past due with no rule or extension (decide in the screens, UX9-T05). Next free migration: 00137. |
| UX9-T02 | Assignments list with quick create (Assignments, MAssignments) | done 2026-11-24 (local, merged; implementer Sonnet, controller review: frontend only, tsc, lint, 19 tests on the touched files, build, budget green: shell 322.9 KB gzip, CSS 23.9 KB). Quick-create box, filter chips with counts, rows with state, progress, to grade, average, late (only real `stats`), phone cards with a floating create button. Owed: visual comparison and CI e2e. Deferred: "Relancer" and the late-penalty setting (UX9-T03/T05), Arabic copy is a draft, phone chips always show all five. |
| UX9-T03 | Assignment page (Assignment, MAssignment) | done 2026-11-24 (local, merged; implementer Sonnet, controller review: frontend only, tsc, lint, 170 tests on related files, build, budget green: shell 324.3 KB gzip, CSS 23.9 KB). Tabs Rendus / Consignes / Grille, KPI cards from `stats`, students list with filters, Relancer (429 and `reminded_at` states), Prolonger, Noter / Revoir, publish with confirm, rubric aside, phone layout. `m5.spec.ts` edited unrun (rubric picker is in the Grille tab). Owed: visual comparison and CI e2e. Deferred: "Exporter les rendus" (M5-T07), file column, Arabic copy is a draft; late status of a row is computed on the client and can differ from `stats.late`. |
| UX9-T04s | PDF annotations (D11; migration 00137) | done 2026-11-24 (local, merged; implementer Opus, reviewer Opus: 0 blocking; should-fix applied: student-route refusal tests (`?rev`, removed member, draft) mutation-checked; known risks written in the spec). New table `assignment_annotations` (org RLS, FK cascade from `assignment_revision_files`), 5 routes (professor list/create/update/delete per submission; student read), published-only for the student, `?rev=` for older versions, PDF files only, page anchor in fractions, 200 per revision under the class lock, audit with ids only, data export carries the published ones. Tests `assignments` (3 new), `server`, coverage lists green in a Linux container, 0 skips; gofmt checked on LF content. Not pushed or deployed. Local-only failures, not this task (CI on LF passes): `attendance` `TestAutoOpenAndToVerifyPlans` and its 10-minute timeout come from `core.autocrlf=true` (a test searches `AS $$
` in a CRLF migration), `classes` `TestGroupsJourney`, `materials` timing. Open: screens (UX9-T05), no notice when an annotation is added after publication, pages bounded at 2000 not to the real count (the screen hides the excess). Next free migration: 00138. |
| UX9-T05 | Grading screen (Grading, MGrading; PDF viewer chunk, annotations, rubric aside, penalty) | done 2026-11-24 (local, merged; implementer Sonnet, controller review: frontend only, tsc, lint, 235 tests on related files, build, budget green: shell 325.8 KB gzip, CSS 24.1 KB; `npm audit` 0 vulnerabilities). Header "Copie N sur M" with prev/next, late badge, version switch, file tabs, lazy PDF viewer (`pdfjs-dist` 6.5.438 pinned, worker bundled; chunk 148.6 KB gzip + worker 373.3 KB gzip, reported not budgeted) with page, zoom and annotations (point or rectangle, create, edit, delete, aside list, hidden past the last page), late-penalty line, "Enregistrer et copie suivante", phone segments. CSP: trusted-types now lists `pdfjs-worker` (`nginx/security.conf`, spec `web-app.md` updated, `security-headers.spec.ts` regex edited unrun). Owed: manual check of real pdf.js rendering, worker under the CSP and the drag (viewer mocked in tests), visual comparison, CI e2e. Deferred: move or resize an annotation, text layer, Arabic copy is a draft, phone student list sits above the segments. Not pushed or deployed. |
| UX10-T01s | Lab stats (list, per exercise, median time, drafting state; no migration) | done 2026-11-24 (local, merged; implementer Opus, reviewer Opus: 0 blocking; two should-fix applied: the save's clock is read after the lab lock again (the shared `answerable` had moved it before), and tests for another class's lab, a colleague's channel and a member who left the group, mutation-checked). `GET …/labs` adds `grade` and `progress` (one read, `LabListProgress`); `GET …/labs/{lid}/submissions` adds `stats` (progress, per exercise answers/revised/median seconds, `hardest`) and `drafting`; student socket message `lab.drafting` held in memory 45 s, never stored, 15 s throttle, pushed to the lab's owner channel. Spec `labs.md` "Lab stats (UX10-T01s)". `go test -race ./internal/labs/` and `db`, `server` green in a Linux container, 0 skips; sqlc diff clean; plan test as the application role. Not pushed or deployed. Open: the list reads every submission of every non-draft lab per call (no cache), the grid's pre-existing 20,000-row cap can make its stats differ from the list on huge labs, drafting is per API instance, screens (UX10-T03/T04) and the student page sending `lab.drafting`. Next free migration: 00138. |
| UX10-T02s | Live lab tools (help requests, inactivity, auto-unlock threshold, message to the room, progress projection; migration 00138) | done 2026-11-24 (local, merged; implementer Opus, reviewer Opus: 0 blocking; should-fix applied: `\r\n`/`\r` normalized in `sendMessage`, `closed_at`/`closed_reason` paired CHECK + `class_members_account_org_idx` in `00138`, `l.class_id` filter in `AutoReleaseCount`/`LabRoomStudents` for generic plans, impersonation/archived/reopen/export tests added). `labs`, `datarights`, `studentmerge`, `server`, `TestStudentExport`, `TestM10Data`, `TestMemberDelete` green in `golang:1.27` (`-race`); `go vet ./...` green. Not pushed or deployed; screens are UX10-T04 (paused). Next free migration: 00139. |
| FUTURE (owner 2026-11-22, not now) | Bilingual names: persons and organisations get a second, Arabic name (two additional fields); each name shows in the selected language and the other version is available in the other language | planned, needs a spec before any work (data model, forms for professor, student and org name, search and exports across both versions, fallback when one is empty, roster import and merge, data rights) |
| UX3–UX13 | Discussion, students, presence, course/supports, bank/AI, quizzes, assignments, labs, gradebook, calendar/classes/rubrics/account, screens without artboards + release | todo (≈55 tasks listed in `UX.md`) |

## M4–M13 (post-pilot)
M10 planned (`docs/plans/M10.md`, above); M11 done (v1.8, local); M12–M13 not started (M4, M5, M7, M8, M9, M10 above). Coarse task lists in ROADMAP.md section 4b; each milestone gets `M<n>.md` before it starts.

**Plan revision 2026-11-13 (owner, Round 106):** kept: M4 (T05–T09), M5, M7 (T01, T02, T05–T08), M8, M9, M10, M11, M12, M13. Dropped: M6 (teaching assistants, all tasks), M7-T03 (PWA), M7-T04 (web push), M3-T18 (Apogee export). Numbers kept. M0-T15 / M1-T04b stay blocked (G4, G8); M0-T22 stays deferred (G5).

| Milestone | Status |
|---|---|
| M5 Open answers + rubrics (`v1.2`) | done, deployed 2026-11-15 (PR #107); tag `v1.2` waits for the owner's production checks |
| M6 Teaching assistants | dropped |
| M7 Notifications, calendar, alerts (`v1.4`) | done 2026-11-16, deployed 2026-11-17 (plan `docs/plans/M7.md`; T03, T04 dropped); tag `v1.4` set 2026-11-17 |
| M8 Class chat (`v1.5`) | done 2026-11-20, deployed (plan `docs/plans/M8.md`); tag `v1.5` waits for the owner's production checks |
| M9 AI assist, BYOK (`v1.6`) | doing (plan `docs/plans/M9.md`, 2026-11-19); T01–T04, T06, T07 deployed 2026-11-19 (PR #114, `f1b664f`; `AI_KEYRING` set on captain-3; post-deploy e2e green); T05, T08a deployed 2026-11-19 (PR #115, `e3a1668`; migrations 00101–00102; post-deploy e2e green) |
| M10 Assessment depth + sharing (`v1.7`) | done and deployed 2026-11-20 (PR #117; plan `docs/plans/M10.md`; tag `v1.7`) |
| M11 Engagement + early warning (`v1.8`) | done, local (v1.8, `e1a0c1b`) |
| M12 Projects / internships (`v2.0`) | done, local (`v2.0`, `788f1fa`, 2026-11-25; migrations `00139`–`00144`, `docs/releases/v2.0.md`, `e2e/tests/m12.spec.ts`) |
| M13 PhD supervision (`v2.1`) | done 2026-11-26 (plan `docs/plans/M13.md`, 2026-11-25): `M13-T01a` (00145), `M13-T01b` done; `M13-T02a` done 2026-11-25 (local, merged; migration `00147`, `phd`, `db`, `server`, `studentmerge`, `attendance` purge green); `M13-T02b` done 2026-11-26 (local, merged; frontend only, controller review: tsc, lint, build, budget green: shell 339.3 KB gzip; vitest 1964/1965, 4 failing suites/tests predate the task: `tokens`, `contrast`, `KitGalleryPage` fail on a CRLF checkout of `index.css`, `Risk` Students-tab test fails without the change too, to fix before deploy). `M13-T03a` done 2026-11-26 (local, merged; migration `00148`, implementer and reviewer Opus: 0 blocking, minor findings fixed; whole backend `go test` green with 0 skips in a Linux container except `TestGroupsJourney` (local collation) and `TestAutoOpenAndToVerifyPlans` (hangs), both also failing without the change). `M13-T03b` done 2026-11-26 (local, merged; controller review: tsc, lint, 180 PhD/notification/i18n tests, build, budget: shell 340.8 KB gzip of 350; deferred: comments targeted at a report; not checked in a browser; Arabic draft; `Risk` snoozed-flag test also looks flaky under load). `M13-T04a` done 2026-11-26 (local, merged; migration `00149`, implementer and reviewer Opus: 0 blocking, minor findings fixed; whole backend green, 53 packages, 0 skips, same two tests left out). `M13-T04b` done 2026-11-26 (local, merged; controller review: DOI `#`/`?` encoding fixed; tsc, lint, 191 tests, build, budget: shell 342.5 KB gzip of 350; deferred: comments targeted at a report or publication; not checked in a browser; Arabic draft). `M13-T05a` done 2026-11-26 (local, merged; no migration, implementer and reviewer Opus: 0 blocking, test gaps filled; whole backend green, 0 skips, same two tests left out; `materials/TestSupportsLarge` failed once with `integer out of range` (`abs(hashtext(..))` in the test seed, random flake from UX6-T01s) and passed on rerun). `M13-T05b` done 2026-11-26 (local, merged; controller review: tsc, lint, 199 tests, build, budget: shell 343.0 KB gzip of 350; not checked in a browser; Arabic draft). `M13-T06a` done 2026-11-26 (local, merged; PhD CSVs in the student export, deletion coverage, no migration; full backend green); `M13-T06b` done 2026-11-26 (local, merged, tag `v2.1`; `e2e/tests/m13.spec.ts` typechecked only, it needs the mail catcher so the `e2e` workflow skips it) |
