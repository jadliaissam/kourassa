# Kourassa — task status

Authoritative build plan: `docs/plans/ROADMAP.md` (milestones, task specs, acceptance checks). Decision history: `docs/plans/PLAN.md` (Interaction Log). Post-pilot milestones M4–M13 are detailed in `M<n>.md` before they start.

Legend: `todo` · `doing` · `review` · `done` · `blocked (reason)`. ★ = release task (tag + release note + demo checklist).

## Housekeeping (before M0-T01)
- [ ] H1. Move `github_token.txt` and `r2_secret.txt` out of the project folder before `git init` (and rotate both credentials, since they sat in plain files)
- [x] H2. Reconcile PLAN.md / P0.md / STATUS.md with ROADMAP.md
- [x] H3. CI: build once, ship what was tested (owner 2026-11-19): `ops` builds each image once, pushes `:<sha>` to GHCR and smoke-tests that image; `deploy` deploys the existing `:<sha>` without rebuilding (the rollback path); a push to `main` skips the tests when that commit already has a green `ci-ok` from its PR; a cleanup policy for unmerged PR images; README and `docs/ops/rollback.md`. Done 2026-11-19 (PR #116, c66758e).

## Gate (details in ROADMAP.md section 5; G2, G3, G9 done in Round 69)
- [ ] Replace the GHCR pull credential in CapRover with a `read:packages`-only token
- [x] G1. GitHub private repo `jadliaissam/kourassa`; `main` protected with `ci-ok` required
- [x] G2. Actions secrets `CAPROVER_URL`, `CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`; variable `PUBLIC_BASE_URL` = https://kourassa-web.captain-3.duckdns.org
- [x] G3. CapRover captain-3.duckdns.org: `kourassa-db` (Postgres 17, running), `kourassa-api`, `kourassa-web` (HTTPS), WebSocket on, deploy tokens, ghcr.io pull registry
- [ ] G4. Domain + DNS + HTTPS
- [ ] G5. R2 backup bucket + scoped token, 30-day lifecycle (M0-T22) — CapRover env has `CHANGE_ME` placeholders
- [ ] G6. R2 `kourassa-files` bucket + scoped token + CORS (M0-T21) — interim: production files on CapRover MinIO `kourassa-minio` (Round 77, scoped key `kourassa-api`, root credentials in `~/.kourassa/`); switching to R2 needs the presigned tests to pass against it
- [ ] G7. SMTP credentials + SPF/DKIM/DMARC — partly: production sends through the owner's Gmail (`MAILER=smtp`, smtp.gmail.com:465, since 2026-10-30; password in `~/.kourassa/smtp_password`); a domain sender with SPF/DKIM/DMARC waits for G4
- [ ] G8. Google OAuth client (M0-T15)
- [x] G9. Seed admin env in CapRover (`jadliaissam@gmail.com`; password in `~/.kourassa/admin_password`)
- [x] G10. Local tooling: Go 1.27.3, Node 25 (CI pins 22), Docker 29, `gh`
- [ ] G11. Uptime monitor on `/healthz` (M0-T24)


## M0 — Foundation + admin (`pilot-v0.1`)
| ID | Task | Status |
|---|---|---|
| M0-T01 | Repo scaffold + PR checks | done 2026-10-29 (PR #1) |
| M0-T02 ★ | Deploy pipeline (hello world live) | done 2026-10-29 (PRs #2, #3; tag `pilot-v0.0`) |
| M0-T03 | DB foundation + RLS pattern | done 2026-10-29 (PR #5) |
| M0-T04 | Auth core (password + sessions) | done 2026-10-29 (PR #7) |
| M0-T05 | Authorization layer + isolation harness | done 2026-10-29 (PR #10) |
| M0-T06 | Design tokens + UI kit base + layouts | done 2026-10-29 (PR #9) |
| M0-T07 | i18n + RTL + Arabic font + time formatting | done 2026-10-30 (PR #12); Arabic font Cairo picked (PR #17); owner review of the Arabic copy and screenshots still open |
| M0-T08 | Frontend app wiring + login screen | done 2026-10-30 (PR #16) |
| M0-T08a | Visual refresh: smsgate look, palette and motion | done 2026-10-30 (PR #19); owner review of the deployed pages open |
| M0-T09 | Jobs queue + sweeper + mailer | done 2026-10-30 (PRs #13, #14); live delivery check waits for G4 + G7 |
| M0-T10 | Orgs + org settings (admin) | done 2026-10-30 (PR #22) |
| M0-T11 | Academic years + semesters | done 2026-10-30 (PR #24) |
| M0-T12 | Professor invites (admin) | done 2026-10-30 (PR #26) |
| M0-T13 | Invite acceptance + professor workspace + org switcher | done 2026-10-30 (PR #28) |
| M0-T14 | Password reset + devices | done 2026-10-30 (PR #30); students' reset in M1-T04, admin button shipped in M0-T16 |
| M0-T15 | Google OIDC | blocked (G4 domain, G8 Google OAuth client) |
| M0-T16 | Professor account actions + audit log UI | done 2026-10-30 (PR #32); owner check on production open |
| M0-T17 | WS hub core | done 2026-10-30 (PR #34; flaky sweeper test fixed in PR #35) |
| M0-T18 | Stored events (class/user topics) | done 2026-10-30 (PR #37) |
| M0-T19 | Frontend socket client | done 2026-10-30 (PR #39) |
| M0-T20 | Read-only impersonation | done 2026-10-30 (PR #40); impersonation e2e needs the mail catcher (skipped in production) |
| M0-T21 | Files service (R2) | done 2026-10-30 (PR #43); storage is MinIO on CapRover until G6 |
| M0-T22 | Backups + restore drill | deferred (owner, Round 78; needs G5) |
| M0-T23 | Admin home | done 2026-10-30 (PR #45); backup line waits for M0-T22 |
| M0-T24 ★ | M0 release (`pilot-v0.1`) | todo |

## M1 — Classes + QR attendance (`pilot-v0.2`, checkpoint `pilot-v0.2-rc1` after M1-T15)
| ID | Task | Status |
|---|---|---|
| M1-T01 | Courses (shell) | done 2026-10-30 (PR #48) |
| M1-T01a | App header + collapsible sidebar (Round 80) | done 2026-10-30 (PR #50) |
| M1-T01b | Header order + full-width pages (Round 81) | done 2026-10-30 (PR #52) |
| M1-T02 | Classes + class page shell | done 2026-10-31 (PR #54) |
| M1-T03 | Groups + members + Students tab (+ join QR, Round 82) | done 2026-10-31 (PR #56) |
| M1-T04a | Student accounts: email + password (Round 87) | done 2026-10-31 (PR #67) |
| M1-T04b | Student Google sign-in + linking | blocked (M0-T15: G4 domain, G8 Google OAuth client) |
| M1-T05 | Join flow + approval queue | done 2026-10-31 (PR #68) |
| M1-T06 | Student app shell | done 2026-10-31 (PR #70) |
| M1-T07a | "Me" tab: profile + institutional identity (split, Round 91) | done 2026-10-31 (PR #72) |
| M1-T07b | Account and security + saved preferences (split, Round 91) | done 2026-11-01 (PR #80) |
| M1-T08 | Roster import | done 2026-10-31 (PR #56) |
| M1-T09 | Roster matching (+ ID reviews, Round 91) | done 2026-10-31 (PR #74) |
| M1-T10 | Attendance sessions core | done 2026-10-31 (PR #58) |
| M1-T11 | Check-in core (REST) | done 2026-10-31 (PR #60) |
| M1-T12 | Projector view | done 2026-10-31 (PR #62) |
| M1-T13 | Student check-in UX | done 2026-10-31 (PR #76) |
| M1-T14 | Live roster + phone remote + close | done 2026-10-31 (PR #78) |
| M1-T15 | Check-in load test (gate for the first real class) | done 2026-11-01 (PR #79; tag `pilot-v0.2-rc1`); the real-server run waits for the owner |
| M1-T16 | Participation +/− marks | done 2026-11-01 (PR #81) |
| M1-T17 | Corrections, excused, advisory flags | done 2026-11-01 (PR #82) |
| M1-T18 | Attendance tab: sessions list + grid | done 2026-11-01 (PR #83) |
| M1-T19 | Stats + exports + printable sheet | done 2026-11-01 (PR #85) |
| M1-T20 | Student class details page (professor) | done 2026-11-01 (PR #86) |
| M1-T21 | Absence justifications (student upload + professor approval) | done 2026-11-05 (PR #87) |
| M1-T22 | Archive + deactivation effects | done 2026-11-05 (PR #88) |
| M1-T23a | Student data export | done 2026-11-05 (PR #89, #90) |
| M1-T23b | Student account deletion | done 2026-11-05 (PR #91, #92) |
| M1-T24 | Feedback form (professors) | done 2026-10-31 (PR #64); owner check of a real feedback email on production open |
| M1-T25 | Landing page + contact form | done 2026-11-05 (PR #94, #95, #96); the domain root waits for G4; owner check of a real contact email on production open |
| M1-T26 ★ | M1 release (`pilot-v0.2`) | done 2026-11-05 (PR #97); tag `pilot-v0.2` waits for the owner's checks (`docs/releases/pilot-v0.2.md`) |

## M2 — Courses + materials (`pilot-v0.3`)
| ID | Task | Status |
|---|---|---|
| M2-T01 | Markdown editor + renderer + syllabus | done 2026-11-05 (PR #98) |
| M2-T02 | Sections + chapters | done 2026-11-05 (PR #99) |
| M2-T03 | Page + link items | done 2026-11-06 (PR #100) |
| M2-T04 | File items + images in pages | done 2026-11-06 (PR #100) |
| M2-T05 | Video embeds | done 2026-11-06 (PR #100) |
| M2-T06 | Class release settings | done 2026-11-06 (PR #100) |
| M2-T07 | Student materials reader | done 2026-11-06 (PR #100) |
| M2-T08 | Progress for the professor | done 2026-11-06 (PR #101) |
| M2-T09 | Copy sections between courses | done 2026-11-06 (PR #101) |
| M2-T10 ★ | M2 release (`pilot-v0.3`) | doing: prepared and deployed in PR #101 (with M2-T10a: live course edits, class page layout shift); tag waits for the owner's production checks |

## M3 — Quizzes + gradebook (`pilot-v1.0`)
| ID | Task | Status |
|---|---|---|
| M3-T01 | Question bank + choice types | done locally 2026-11-10 (not deployed; rule 11) |
| M3-T02 | Numeric + short-text types | done locally 2026-11-10 (not deployed; rule 11) |
| M3-T03 | Word-bag fill-in-the-blank | done locally 2026-11-10 (not deployed; rule 11) |
| M3-T04 | Grade categories + class grading config | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T05 | Quiz builder | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T05a | Retire questions (owner, Round 103) | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T06 | Attempt engine | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T04a | Two-decimal rounding (owner, Round 103) | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T07 | Student quiz UI | done locally 2026-11-11 (not deployed; rule 11) |
| M3-T08 | Autosave over WS + resume + submit | done locally 2026-11-12 (not deployed; rule 11) |
| M3-T09 | Scoring + batched auto-submit + results | done locally 2026-11-12 (not deployed; rule 11) |
| M3-T10 | Open-quiz badges | done locally 2026-11-12 (not deployed; rule 11) |
| M3-T11 | Live progress panel + on-the-spot extension | done locally 2026-11-12 (not deployed; rule 11) |
| M3-T12 | Quiz import between classes | done locally 2026-11-12 (not deployed; rule 11) |
| M3-T13 | Gradebook engine | done locally 2026-11-12 (rule 11) |
| M3-T14 | Gradebook grid UI + manual columns + overrides | done locally 2026-11-12 (rule 11) |
| M3-T15 | Rattrapage column | done locally 2026-11-12 (rule 11) |
| M3-T16 | Publishing + grade email | done locally 2026-11-12 (rule 11) |
| M3-T17 | Student Grades tab + stats | done locally 2026-11-13 (rule 11) |
| M3-T18 | Apogee CSV export | dropped (removed from M3 by the owner 2026-11-12; dropped from the plan 2026-11-13) |
| M3-T19 | Data rights, deactivation, purge, audit review | done locally 2026-11-13 (split into T19a to T19e, rule 2) |
| M3-T19a | Export and deletion: attempts and grades | done locally 2026-11-13 (rule 11) |
| M3-T19b | Deactivation closes open quiz windows | done locally 2026-11-13 (rule 11) |
| M3-T19c | Purge archived classes (owner prompted) and their files | done locally 2026-11-13 (rule 11) |
| M3-T19e | Retention: unreferenced files (split from T19c) | done locally 2026-11-13 (rule 11) |
| M3-T19d | Audit coverage review | done locally 2026-11-13 (rule 11; checklist signed off by the reviewer) |
| M3-T20 | Quiz load test + exam-day notes | done locally 2026-11-13 (rule 11); the 300-student deadline timing not measured (owner stopped the rerun) |
| M3-T22 | Gradebook export (CSV) (Round 104) | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M3-T23 | Class stats: five graded cells (Round 104) | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M3-T21 ★ | M3 release (`pilot-v1.0`) | done 2026-11-13 (deployed with PR #104); the `pilot-v1.0` tag waits for the owner's production checks (`docs/releases/pilot-v1.0.md`) |


## M4 — Labs (`v1.1`; plan `docs/plans/M4.md`, approved 2026-11-13 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M4-T01a | Lab model + authoring (split) | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T01b | Lab files (split) | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T02 | Normal labs + submissions | split into T02a, T02b (rule 2) |
| M4-T02a | Students see normal labs; due-date close | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T02b | Submissions (text, files, revisions) | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T03 | Live labs | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T04 | `lab:{id}` channel + progress grid | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T05 | Quick feedback | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T06 | Per-student reopen | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T07 | Lab grade → gradebook | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T08 | Import labs between classes | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T09 ★ | Release `v1.1` | split into T09a–T09d (rule 2) |
| M4-T09a | Lab data in the student's export | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T09b | "TP en cours" badge | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M4-T09c | Load check (60 students, images, live lab) | tool done locally 2026-11-13; the 2-hour run stopped by the owner at 1 h 23 min (0 errors so far, no report): a complete run is owed |
| M4-T09d ★ | Journey, Lighthouse, release note, tag `v1.1` | done 2026-11-13, deployed (PR #105) except the tag (waits for the deploy and the owner's checks, `docs/releases/v1.1.md`) |
## M5 — Open answers + rubrics (`v1.2`; plan `docs/plans/M5.md`, approved 2026-11-13 under the owner's delegation; started at the owner's word while M4-T09c/T09d finish)
| ID | Task | Status |
|---|---|---|
| M5-T01 | Essay + code question types | split into T01a, T01b, T01c (rule 2) |
| M5-T01a | Essay and code in the bank | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M5-T01b | Essay and code answered in an attempt; pending until graded | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M5-T01c | Manual grading of an answer | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M5-T02 | File-submission assignments | split into T02a, T02b, T02c (rule 2) |
| M5-T02a | Assignments: authoring and submissions | done 2026-11-13, deployed 2026-11-13 (PR #105) |
| M5-T02b | Grading from the submissions; pending while ungraded | done 2026-11-14, deployed 2026-11-14 (PR #106) |
| M5-T02c | Per-student extensions of an assignment | done 2026-11-14, deployed 2026-11-14 (PR #106) |
| M5-T02d | Work waiting for a grade: marked in the grid, confirmed before publishing (owner, 2026-11-14) | done 2026-11-14, deployed 2026-11-14 (PR #106) |
| M5-T03 | Rubrics | done 2026-11-14 (T03a, T03b), deployed (PR #106) |
| M5-T03a | The professor's rubric library | done 2026-11-14, deployed 2026-11-14 (PR #106) |
| M5-T03b | A rubric attached to an assignment or an essay/code question (snapshot) | done 2026-11-14, deployed 2026-11-14 (PR #106) |
| M5-T04 | Speed grading | done 2026-11-15, deployed 2026-11-15 (PR #107) |
| M5-T04a | Rubric grades and feedback (server) | done 2026-11-14, deployed 2026-11-15 (PR #107) |
| M5-T04b | Speed grader: an assignment | done 2026-11-14, deployed 2026-11-15 (PR #107) |
| M5-T04c | Speed grader: a quiz's essay or code question | done 2026-11-15, deployed 2026-11-15 (PR #107) |
| M5-T05 | Student feedback view | done 2026-11-15, deployed 2026-11-15 (PR #107) |
| M5-T06 | Quiz review modes | done 2026-11-15, deployed 2026-11-15 (PR #107) |
| M5-T07 ★ | Release `v1.2` | done 2026-11-15, deployed (PR #107); tag waits for the owner's production checks |
| M5-T07a | Data rights for M5 (export, deletion, purge) | done 2026-11-15, deployed 2026-11-15 (PR #107) |
| M5-T07b ★ | Journey, Lighthouse, release note, tag `v1.2` | done 2026-11-15, deployed (PR #107) except the tag (waits for the owner's production checks, `docs/releases/v1.2.md`) |
## M7 — Notifications, calendar, alerts (`v1.4`; plan `docs/plans/M7.md`, written 2026-11-15 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M7-T01 | Notification center | split into T01a–T01d (rule 2) |
| M7-T01a | Notifications core (server) + first producers | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01b | The bell in the header | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01c | Remaining producers | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01d | Email preferences | split into T01d1, T01d2 (rule 2) |
| M7-T01d1 | Email preferences: server (categories, routes, the emails) | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01d2 | Email preferences: the settings screens | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01d3 | Every notification email behind a switch, all off by default (owner, 2026-11-15) | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01d3a | The purge warning always sent (owner, 2026-11-15) | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T01d4 | Class email switches: the professor allows each class-event email per class (owner, 2026-11-15) | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T02 | Announcements per class | done 2026-11-15 (T02a, T02b; local, rule 11) |
| M7-T02a | Announcements: server (data, routes, scheduled publication, notification + email) | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T02b | Announcements: the professor's and the student's tabs | done 2026-11-15 (deployed 2026-11-17, PR #110) |
| M7-T09 | The org's time zone everywhere in the web (owner, 2026-11-15) | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T05 | Calendar view + per-user iCal feed | done 2026-11-16 (T05a, T05b; local, rule 11) |
| M7-T05a | Calendar: the read and the view (student and professor) | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T05b | Calendar: the per-account iCal feed | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T06 | Weekly timetable → planned sessions | done 2026-11-16 (T06a, T06b; local, rule 11) |
| M7-T06a | Timetable: server (slots, generation, sweeper, skips) | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T06b | Timetable: the screens + e2e | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T07 | Absence threshold alerts | done 2026-11-16 (T07a, T07b; local, rule 11) |
| M7-T07a | Absence alerts: server (limit, count, alerts, notifications) | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T07b | Absence alerts: the screens + e2e | done 2026-11-16 (deployed 2026-11-17, PR #110) |
| M7-T08 ★ | Release `v1.4` | done 2026-11-16 (T08a, T08b); deployed 2026-11-17 (PR #110 `ca22478`, e2e fixes PR #111 `36ee201`, post-deploy e2e green); tag `v1.4` set 2026-11-17 on `36ee201` (owner) |
| M7-T08a | Data rights for M7 (export, deletion, purge) | done 2026-11-16, deployed 2026-11-17 (PR #110) |
| M7-T08b ★ | Journey, Lighthouse, fan-out check, release note, tag `v1.4` | done 2026-11-16, deployed 2026-11-17 (PR #110, #111); tag `v1.4` set 2026-11-17 |
## M8 — Class chat (`v1.5`; plan `docs/plans/M8.md`, written 2026-11-17 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M8-T01 | Class channel + messages over the socket | done 2026-11-17 (T01a, T01b; local, rule 11) |
| M8-T01a | Class channel: server (data, routes, `chat.send`, events, rate limit) | done 2026-11-17 (local, rule 11) |
| M8-T01b | Class channel: the screens + e2e | done 2026-11-17 (local, rule 11) |
| M8-T02 | Professor↔student DMs | done 2026-11-17 (T02a, T02b; local, rule 11) |
| M8-T02a | DMs: server (switch, channel, lists, events, refusals) | done 2026-11-17 (local, rule 11) |
| M8-T02b | DMs: the screens + e2e | done 2026-11-17 (local, rule 11) |
| M8-T03 | Attachments | done 2026-11-18 (T03a, T03b; local, rule 11) |
| M8-T03a | Attachments: server (purpose, send with a file, read check, release) | done 2026-11-17 (local, rule 11) |
| M8-T03b | Attachments: the screens + e2e | done 2026-11-18 (local, rule 11) |
| M8-T04 | Moderation (delete, mute, report, chat off) | done 2026-11-18 (T04a, T04b; local, rule 11) |
| M8-T04a | Moderation: server (owner delete, mute, reports, notification) | done 2026-11-18 (local, rule 11) |
| M8-T04b | Moderation: the screens + e2e | done 2026-11-18 (local, rule 11) |
| M8-T05 | Unread counts, typing, presence | done 2026-11-18 (T05a, T05b; local, rule 11) |
| M8-T05a | Unread, typing, presence: server | done 2026-11-18 (local, rule 11) |
| M8-T05b | Unread, typing, presence: the screens + e2e | done 2026-11-18 (local, rule 11) |
| M8-T07 | Web fixes: dialogs, focus, form errors (modern-web-guidance audit) | done 2026-11-18 (local, rule 11) |
| M8-T08 | Web fixes: control sizing, fonts, images (modern-web-guidance audit) | done 2026-11-19 (local, rule 11) |
| M8-T09 | Trusted Types + security headers (modern-web-guidance audit) | done 2026-11-19 (local, rule 11) |
| M8-T06 ★ | Release `v1.5` | done 2026-11-20 (T06a, T06b; deployed); tag waits for the owner's checks (`docs/releases/v1.5.md`) |
| M8-T06a | Data rights for M8 (chat export, deletion, purge) | done 2026-11-19 (local, rule 11) |
| M8-T06b | Journey, load check, Lighthouse, release note, deploy | done 2026-11-20 (merged locally; deploy below) |
## M9 — AI assist, BYOK (`v1.6`; plan `docs/plans/M9.md`, written 2026-11-19 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M9-T01 | Key storage | split into T01a, T01b, T01c (rule 2) |
| M9-T01a | Keys: server (keyring, `ai_keys`, routes, org-key class switch, rekey) | done 2026-11-19 (local, rule 11) |
| M9-T01c | Stop reading the old session cookie | done 2026-11-19 (local, rule 11) |
| M9-T01b | Keys: the screens | done 2026-11-19 (local, rule 11) |
| M9-T02 | OpenAI-compatible adapter + SSRF guard + request pipeline | done 2026-11-19 (T02a–T02c; local, rule 11) |
| M9-T02a | Outbound: SSRF guard, provider interface, OpenAI adapter, fake provider | done 2026-11-19 (local, rule 11) |
| M9-T02b | Request pipeline: `ai_requests`, job, sweeper, event, key test route | done 2026-11-19 (local, rule 11) |
| M9-T02c | "Tester la clé" in the key screen + e2e | done 2026-11-19 (local, rule 11) |
| M9-T03 | Anthropic and Gemini adapters | done 2026-11-19 (local, rule 11) |
| M9-T06 | Caps + usage | done 2026-11-19 (T06a, T06b; local, rule 11) |
| M9-T06a | Caps + usage: server (caps, org budget, prices, usage routes) | done 2026-11-19 (local, rule 11) |
| M9-T06b | Caps + usage: the screens | done 2026-11-19 (local, rule 11) |
| M9-T07 | Class AI language + student notice | done 2026-11-19 (local, rule 11) |
| M9-T04 | Question generation (T04a server, T04b screens) | done 2026-11-19 (T04a, T04b; local, rule 11) |
| M9-T04a | Question generation: server (request, prompt, schema, drafts, accept/discard) | done 2026-11-19 (local, rule 11) |
| M9-T04b | Question generation: the screens | done 2026-11-19 (local, rule 11) |
| M9-T05 | Grading suggestions (T05a server, T05b screens) | done 2026-11-19 (T05a, T05b; local, rule 11) |
| M9-T05a | Grading suggestions: server (pseudonymized prompt, levels and points checked, `ai_suggestions`, routes) | done 2026-11-19 (local, rule 11) |
| M9-T05b | Grading suggestions: the screens (speed graders' panel, Suggérer, Appliquer) | done 2026-11-19 (local, rule 11) |
| M9-T08 ★ | Release `v1.6` (T08a data rights, T08b journey + note) | done 2026-11-19 (T08a, T08b; T08b local, merge pending); the `v1.6` tag waits for the owner's production checks with a real key of each provider (`docs/releases/v1.6.md`) |
| M9-T08a | Data rights for M9 (suggestions deleted with the student, migration 00102) | done 2026-11-19 (local) |
| M9-T08b | Journey e2e (`m9.spec`), Lighthouse record, `docs/releases/v1.6.md` | done 2026-11-19 (local; implementer Sonnet, reviewer Opus: two blocking fixed (note said M9 undeployed; attribution trailer), should-fix applied) |
| M9-T09 | Prompts: class system prompt, section prompt (generates section content), professor prompt (sent with every AI prompt, question bank included) | todo (owner request 2026-11-19; recorded in `docs/plans/M9.md`) |
## M10 — Assessment depth + sharing (`v1.7`; plan `docs/plans/M10.md`, written 2026-11-19 under the owner's delegation)
| ID | Task | Status |
|---|---|---|
| M10-T01 | Question pools (pick N) | split into T01a, T01b, T01c (rule 2) |
| M10-T01a | Pools: server (draws in a quiz, the draw at the start, totals, purge) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; spec errors, mixed-entry 400, stronger tests applied). Open: T01c must ship before this reaches users (the web builder save drops draws); T01b candidate removal must keep a draw at or above its pick count |
| M10-T01b | Pools: import, uses, retire and removal over draws | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; four should-fix applied in a follow-up commit; migration 00104) |
| M10-T01c | Pools: the builder's screens | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: a draw's edits and a tag's questions land by the draw's key against the current layout; nits applied). Web 1205 tests, lint, `quiz-pools` e2e green on 3 reruns (two earlier runs timed out at the login page, not reproduced) |
| M10-T02 | Matching + ordering types | split into T02a, T02b (rule 2) |
| M10-T02a | Matching + ordering: server (kinds, checks, grading, attempts, review key) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; ordering now 3 to 10 items, empty matching answer stored null, nits applied; migration 00105). Partial credit defaults off at the API: the T02b form sends true |
| M10-T02b | Matching + ordering: the screens (form, answers, reviews) + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: ordering review marks follow the scored neighbouring pairs (controller decision, delegated), hidden Cc/Cf characters refused in the form as on the server, matching extras error, arrow per language). Web 1217 tests; e2e matching-ordering, quiz-pools, quiz-take, quiz-badges green on main. Risk: text with ZWNJ/RLM is refused (server rule since T02a) |
| M10-T03 | Cloze type | split into T03a, T03b (rule 2) |
| M10-T03a | Cloze: server (`{{…}}` parser, typed and list blanks, grading, attempts) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: every blank empty is stored as unanswered; migration 00106). Backend `go test ./...` green. For T03b: render only real `{{n}}` markers, explain escaping `{{` in code |
| M10-T03b | Cloze: the screens (form, inline answers, reviews) + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: only a private-use character is a blank marker, also in the word bag; alt/title markers read as written). Web 1293 tests; e2e cloze, matching-ordering, quiz-take, quiz-pools green on main. Decisions: typed fields fixed width (no lengths sent, no key hint); a marker in code or a link answered below the text; per-blank review marks computed in the browser with the ported Normalize (points stay the server's) |
| M10-T04 | Course / bank sharing with named professors (read/copy/edit) | split into T04a, T04b, T04c1, T04c2, T04d (M10.md): all done locally 2026-11-20; next is T07 |
| M10-T04a | Sharing: server (`course_collaborators`, collaborator RLS, routes, lookup within shared orgs, audit) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: files policy through a definer (no scan of course_files), an editor cannot delete content that classes release or use as a prerequisite (409 `used_by_classes`), no rubric for non-owners, IDOR and refusal tests; migrations 00109, 00110). Backend tests green. Decisions: title/description/language owner-only at the API only; uploads owner-only; `copy` = `read` until T04b; lookup is a POST; for T04c: warn editors about deleting released content, owner-only routes give 403 |
| M10-T04b | Sharing: copying from a shared course | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: a copied text naming a source-course file outside the copy's mapping (the source edited mid-copy) refused 409, tests for file_gone under the object lock, the mapping check, the delete job keeping an object a copier names, reverse reuse, impersonation; down-migration note; migration 00111). Backend `go test ./...` green. Decisions: the copier gets their own files rows over the owner's objects (no bytes copied; an object goes with its last row); a pre-existing broken image reference is copied as it is. For T04c: map `file_gone`, `403 forbidden`, `404 not_found` (was 400 for another professor's course) in the copy dialogs; a copier sees no "Copiée de" course when the origin is the owner's unshared course |
| M10-T04c | Sharing: the screens | split into T04c1, T04c2 (rule 2: the dialog and lists, then the role limits across the outline, items and bank, and the copy dialogs) |
| M10-T04c1 | Sharing screens: the "Partager" dialog (look-up by email, role, change, remove, suspended mark), "Partagés avec moi" tab in the courses list, a shared course's page by role (banner with owner and access, title/description/language read-only for non-owners, syllabus rendered for `read`/`copy` and edited without image upload for `edit`) | done 2026-11-20 (local, rule 11; implementer and reviewer were separate passes by one agent, no separate reviewer: UI only, authorisation stays server-side). Web 1316 tests, lint, build, e2e `course-sharing` + `courses` green. Open: T04c2 must ship before this reaches users (the outline, items and bank still show write controls to a `read`/`copy` collaborator; the server refuses them with 403). Decisions: the list tabs are local state, not a search param; unsharing has no confirmation (it is reversible by sharing again); the e2e header check uses `course-header-title` |
| M10-T04c2 | Sharing screens: role limits in the outline, items, bank, item and question pages (writes hidden for `read`/`copy`; an editor has no copy-into, upload, AI drafts, rubric, nor the owner-only releases and uses reads), both copy dialogs list the shared sources at `copy`/`edit` with the refusals mapped, a bank copy dialog | done 2026-11-20 (local, rule 11; implementer and review were separate passes by one agent, no separate reviewer: UI only, the server stays the check). Web 1324 tests, lint, build, e2e `course-sharing` (a `read` colleague sees no write controls, then at `copy` copies a section into their own course through the UI) and `courses` green. Decisions: while the course's access loads the caller counts as the owner (existing screens and tests unchanged; a brief flash of owner controls on a direct link); the read-only question form is a disabled fieldset. Not done: no e2e for the bank copy (unit tests only); an editor's delete confirmation does not name the owner's classes; the read-only question form keeps the "Modifier" heading |
| M10-T04d | Sharing across orgs (owner request, 2026-11-20): any active professor can be found by email and shared with; migration 00112 relaxes `app_professors_share_org` | done 2026-11-20 (local, rule 11; controller self-review, no separate reviewer). Backend `go test ./...` green (RLS, API and cross-org tests updated), spec and plan text updated. Risk: the look-up now tells whether an address is a professor account on the platform and has no rate limit (follow-up if wanted); a disabled membership or an archived org no longer suspends a share, only a deactivated account does |
| M10-T05 | Drop-lowest per category (off by default) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: one blocking fixed (export marks a dropped exam with a rattrapage), should-fix applied: bound checked only when the value changes, absent `drop_lowest` keeps the stored one, the professor's student page marks the cell; migration 00107). Web 1298 tests, backend green. Decisions: the student's dropped mark shows once the category is complete; no e2e (the gradebook e2e needs the mail catcher) |
| M10-T06 | Progress-prerequisite release | split into T06a, T06b (rule 2) |
| M10-T06a | Prerequisite release: server (`after_item` mode, `app_section_visible` per student, unlock event, hidden-prerequisite refusal) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking, no leak found; should-fix applied: user-topic events carry the class id, refetch contract in the spec; migration 00108). Backend `go test ./...` green. Decisions: no chains (the prerequisite's section must be released to the whole class); hiding a held section refused; deleting the prerequisite hides the dependent. For T06b: refetch the outline on class and user-topic events, the type knows `after_item`, delete confirmation names the sections that would close, a lock hint `unlocks` only (no hidden title) unless the owner decides otherwise |
| M10-T06b | Prerequisite release: the screens (release settings, the reader's hint) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: parent-hidden badge first, picker loading/error/retry, the date state, the picker stays open after a refusal, candidate-filter tests, neutral delete wording). Web 1308 tests. Not done: no e2e (two live students); the delete confirmation does not name the dependent sections (needs a small dependents read, candidate for a later task); students see only an `unlocks` hint, no lock line (spec) |
| M10-T07 | Admin merge of duplicate student accounts | split into T07a, T07b (spec `docs/specs/student-merge.md`) |
| M10-T07a | Merge: server (look-up, preview, merge definer, per-table test, audit; migration 00113) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: a merge that deadlocks with a join decision or a deletion request is retried 3 times, then `409 merge_busy`; the catalog test checks each professor/admin column's ON DELETE against a named allowlist; nits applied: a wider name pattern and uuid[] columns, the chat count taken after request drops, `dropped` in the audit). Backend `go test ./...` green; controller reran studentmerge and the merge/deletion tests. Decisions: the absorbed account is deleted in the transaction (no "former" account); queued emails to an address both accounts use are kept. For T07b: treat `membership.changed` for removed/rejected memberships as a no-op; show `dropped_requests` with their side; map `merge_busy`, `merge_conflict`, `reauth_required`. Risk: only the decision deadlock has a real test |
| M10-T07b | Merge: the admin's screen + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, controller self-review, no separate reviewer: UI only, the server stays the check). Web 1336 tests, lint, build; e2e `student-merge` green (merge through the UI after a wrong password; both accounts active in one class refused). Decisions: a page `/admin/orgs/$orgId/student-merge` linked from the org header, not a section of the org form; look-up is submitted, not live; the merge button is disabled on conflicts, whose text points to T07c; no link to the kept account. Not done: Arabic copy not owner-reviewed; no e2e for dropped requests or a `merge_busy` retry (unit tests only) |
| M10-T07c | A professor deletes a student from a class permanently (owner request 2026-11-20) | split into T07c1, T07c2 (spec `docs/specs/class-members.md` "Deleting a student from a class permanently") |
| M10-T07c1 | Member delete: server (preview counts, definer, files jobs, re-auth, event, audit; migration 00114) | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: the preview definer checks the owner itself (`p_actor`, as the delete), a test for an archived org). Backend `go vet` and `go test ./...` green. For T07c2: accept `membership.changed` status `deleted` (also sent to a pending/removed/rejected student); compare the typed name as `normalize('NFC').trim().toLowerCase()`. Risks, accepted: the owner's own notifications (absence threshold, join requested) and stored `events` keep the member id in their payload, so an old notification opens a 404; a student write racing the delete can answer 500; a class-channel message sent during the delete can stay live (spec); reports by other students on a tombstoned message stay. Dev DB still at migration 113: restart the dev server after merge |
| M10-T07c2 | Member delete: the professor's dialog + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, controller self-review, no separate reviewer: UI only, the server stays the check). Web 1348 tests, lint, typecheck; e2e `member-delete` green (an absence counted, wrong password refused, delete through the UI, the student's home loses the class). Decisions: a "Zone sensible" section at the end of the student's page, hidden when the chat read reports a read-only class, under impersonation or when that read failed; the dialog reads the preview each time it opens and blocks the button on its `read_only`; export link is the xlsx; on success back to the Students tab with a toast. Not done: Arabic copy not owner-reviewed; no test of the live drop of the student's socket from the screen (server tests cover it) |
| M10-T08a | Data rights for M10 (export of item progress, catalog test of every account reference, class purge, merge then deletion) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: the definer test runs in the student's scope, the share check filters on the purged class's course, spec wording). Audit found no purge or merge bug; migration 00115 adds `app_export_item_progress` and `item_progress.csv`. Backend `go vet` and the datarights, attendance and db tests green. Risks: audit meta keeps account ids (known); item titles are current titles; the catalog scan misses an id stored in jsonb |
| M10-T08b | Journey `m10.spec`, Lighthouse record `docs/perf/quiz-m10.md`, release note `docs/releases/v1.7.md` | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: realtime and routes lists completed in the note, the merge's class-check wording, spec lookups by id). `m10.spec` green on 3 runs; Lighthouse: accessibility and best practices 100, performance 84–85 phone and 99 desktop, phone layout shift 0.040–0.046 on matching and ordering (not investigated). Risks: Lighthouse raw runs not committed; the journey's prerequisite and merge steps go through the API |
| M10-T08 ★ | Release `v1.7` (T08a data rights, T08b journey + note) | done 2026-11-20, deployed with PR #117 (merge `34b8639`, migrations 00111–00116; tag `v1.7` pushed). Owner's production checks of the release note still open |

## M11 — Engagement + early warning (`v1.8`; plan `docs/plans/M11.md`, 2026-11-20)
| ID | Task | Status |
|---|---|---|
| M11-T01 | Points with professor-defined rules | split into T01a, T01b |
| M11-T01a | Points: server (rules, derived totals, routes, preset; migration 00116) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: `breakdown` is `[]` when points are on with every rule at 0, spec cost note). Backend `go vet` and full `go test ./...` green, 11 new tests none skipped; 300-member read ≈ 30–50 ms. Decisions: spec `docs/specs/engagement.md`; students see a participation event only when its rule is above 0 (controller-accepted; T01b's card must say so); `quiz_pass` counts only once the quiz's grades are published; each event counts once per record; the points route answers even when off (professor preview). Risks: `attendance_records` has no class index (re-measure on a large table if a screen polls the points); `quiz_pass` uses any scored attempt, not the gradebook cell's policy; a due date moved earlier can retroactively remove points. Dev DB at migration 00116 only after an API restart |
| M11-T01b | Points: the screens (settings card, professor's columns, the student's strip) + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: the strip also follows `grade.published`/`grade.unpublished`, `attempt.scored` and a material marked done, the switch hint says the saved rules come back after the first activation). Web 1355 tests, lint, typecheck; e2e `engagement` green. Decisions: nine inputs (the server needs every event); the PUT sends only what changed; points also refresh on `attendance.session` and after a check-in (derived points have no record event). Not done: the e2e uses a +1 mark and attendance, not a quiz (the quiz and lab events are in the backend tests); the Points column was not checked at 360 px; a slow engagement read delays the student's class content; the professor's column updates on a session close or a reload, not on each mark |
| Known issue (2026-11-20) | Intermittent layout shift on the quiz screens in the e2e (`matching-ordering`, `cloze`, `quiz-take` assert < 0.01 and failed once each in a full `make e2e-local` run, then passed alone; `docs/perf/quiz-m10.md` measured 0.040–0.046 on cold phone loads of matching and ordering, the navigation row moving while the lazy answer chunk loads). Not caused by M11 (`web/src/quiz` unchanged since `v1.7`). A fix (a reserved height for the lazy answer fallback, or preloading the chunks at the attempt's start) is a follow-up; `matching-ordering.spec` also had a race (the shuffle already showing the target left nothing answered), fixed | open |
| M11-T02 | Badges + leaderboard | split into T02a, T02b |
| M11-T02a | Badges + leaderboard: server (migration 00117) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking, the leaderboard's no-account read judged safe; should-fix applied: a test that archived class/org and a deactivated owner award nothing, spec and migration wording on the sweep's scope). Backend `go vet` and full `go test ./...` green, 16 new tests none skipped. Decisions in `docs/specs/engagement.md` (steady_5 counts present and late, excused neutral; removed badges are re-awarded by the next sweep; badges bell only, no email). For T02b: the bell needs a `badge.earned` case with fr/ar text (an unknown kind shows the generic class sentence without a link, `web/src/app/notification-kinds.ts`). Risks (spec "Known limits"): sweep order and cost, the opt-in survives a removal, the list length shows the opted-in count. Dev DB at 00117 after an API restart |
| M11-T02b | Badges + leaderboard: screens + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: opt-in assertions made real, bell kind unit tests, Retirer dialog reset and 404 close, class refresh on `class_read_only`, a notice when the board is switched off during a join). Web tests, lint, typecheck, build green; e2e `badges` (leaderboard test) and `engagement` green. Decisions: a leaderboard switch added to the settings card (nothing could turn the board on); the opt-in shows on the student's page only, not the Students tab. Not done / risks: the badge e2e waits for the 5-minute sweep and is `test.slow()` (a configurable sweep interval is a follow-up, owner's call); the slow badge e2e was not rerun after the review fixes; a student opted in while the board is off cannot leave until it is on again; the professor's page does not update live on an award; `engagement.studentsSee` text does not mention the leaderboard |
| M11-T03 | Transparent at-risk flags | split into T03a, T03b |
| M11-T03a | At-risk flags: server (spec `docs/specs/early-warning.md`, migration 00118) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: the grade-drop test compares the reported value, record queries routed through indexed class paths (EXPLAIN test, `GET /risk` on 300 members median 63 ms), known limits in the spec). Backend `go vet` and tests for risk, db, server, classes, studentmerge and attendance rerun green by the controller. Decisions: on by default per class (plan decision 7; a class with no row is evaluated), snooze 14 days with a note never written to the audit, no realtime event, snooze PUT needs a JSON body. For T03b: response `{enabled, rules, server_time, members:[{member_id, flags:[{rule, reasons, numbers, records}], snoozed:[{rule, until, note}]}]}`; a member may have only a snooze; count members with at least one flag; refetch after save, snooze or lift; names come from the members list. Risks: T04a must delete a deleted student's snoozes (`app_purge_student`); 2000-member cap is silent; `joined_at` is the request date; unpublished rattrapage still counts |
| M11-T03b | At-risk flags: screens + e2e | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: the filter's paging stops after a failed page and shows a loading state, order/snooze/impersonation tests made real, note counted in code points, group filter clears "À suivre"). Web tests 1384 (full run once by the implementer), touched suites, lint, typecheck rerun green by the controller; e2e `risk` and `engagement` only (owner rule: no full suite before the milestone's release). Decisions: the filter is client-side over the loaded list (pages fetched while it is on); no realtime, every write refetches; `risk.*` keys without plurals. Not done: the 14-day return is not in e2e (no clock); no test of a failed page fetch; read-only follows the archived class only |
| M11-T04a | Data rights for M11 (export `badges.csv` and the opt-in, deletion removes badges, opt-in and snoozes, merge, opt-in reset on removal; migration 00119) | done 2026-11-20 (local, rule 11; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: reset trigger also fires on `leaderboard_optin`, spec wording, merge tests for a same-class conflict and a dropped pending request). Backend `go vet` and attendance, datarights, engagement, risk, db, studentmerge, classes tests rerun green by the controller. Decisions (controller-ratified): the opt-in reset is a trigger on the status; each moved membership keeps its own opt-in; no earliest-`earned_at` guard (a merge cannot create a duplicate). Risks: the 00119 backfill is irreversible (no-op in production, M11 unreleased); dev DB applies 00118 and 00119 at the next API restart |
| M11-T04b | Journey `m11.spec`, Lighthouse record `docs/perf/engagement-m11.md`, release note `docs/releases/v1.8.md` | done 2026-11-20 (local, rule 11; implementer Sonnet, reviewer Opus: one blocking fixed (the gradebook export check read xlsx and could not fail: now CSV), should-fix applied: privacy checks on Sara's own export, Lighthouse findings, e2e result and accepted risks in the note). The one full `make e2e-local` run: 61 passed, 1 failed (`cloze.spec` layout shift 0.3135, passed alone: the known quiz layout-shift issue, far above the 0.04–0.046 measured in M10); `m11.spec` and `badges.spec` green; web, backend green. Lighthouse (local build): student card 82–83 phone / 98 desktop, Students tab with flags 81 phone / 83–85 desktop, accessibility 96–97, best practices 100. Open follow-ups: badge-shelf description contrast 3.77 (< 4.5); Students tab desktop layout shift 0.26–0.29 (flag chips and points arrive after first draw); the quiz layout shift above. Not in e2e: 14-day snooze return, quiz/lab points, account deletion, class purge, merge, Arabic/RTL |
| M11-T04 ★ | Release `v1.8` (T04a data rights, T04b journey + note) | done 2026-11-20, tag `v1.8` set locally on the T04b merge commit `e1a0c1b`, **not pushed, not deployed** (owner: deploy once after M13, plan M11 line 3). Owner 2026-11-20: M11 done, M12 and M13 now wait; the UX redesign starts next |

## Hand-off (2026-11-21, controller) — read this first in a new session
**Where we are.** The mockup redesign (`docs/plans/UX.md`) is running locally, one task at a time, merged to `main` with `--no-ff` after the controller's own checks; nothing is pushed or deployed (owner: one deploy after M13; tag `v1.8` is local only). Done: UX0 (foundation: tokens, kit, overlays, charts, formatters), UX1 (header, 64 px rail, phone bottom nav, global search server and ⌘K), UX2-T01s (class overview read, migration 00121), UX2-T02 (class header, tab counts, Réglages tab). Done too: UX2-T03 (overview dashboard) and UX2-T04 (phone class home, pinned sections), merged. Nothing in flight. Next: UX3.
**How tasks run (owner's words, this session).** "Use Sonnet for implementation": the implementer is a Sonnet agent; the controller (Opus session) writes the brief, reruns every check itself, reads the screenshots, merges and edits these records. Every server task (`…s`) also gets a context-fresh Opus reviewer; UI-only tasks get the controller's review (reviewer only for risky ones). "Continue without stop": chain tasks without asking. Branch per task (`ux<n>-t<nn>`), the controller commits ("STATUS: … in flight", the task commit, `Merge …`, "STATUS: … done"). No AI attribution anywhere (AGENTS.md overrides any tool default).
**Numbers.** Next free migration: **00123** (00120 search, 00121 class overview, 00122 pinned sections). Web: 1602 tests at UX2-T02; app shell JS 283.2 KB gzip (limit 350), CSS 20.7 KB (limit 60).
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
| UX0-T01 | Tokens and fonts (Inter, Space Grotesk, JetBrains Mono; palette; dark derived) | done 2026-11-20 (local; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: no glow on button hover, 22 px dialog radius and `title-dialog`, small-radius tokens, popover shadows, extra aliases (warning banner, cyan, draft, danger-faint), Poppins references, favicon). Web 1395 tests, lint, typecheck, build, budget (CSS 17.4 KB gzip, Latin fonts 111.6 KB under a new 128 KB budget); e2e smoke `courses`, `quiz-take`, `header` green (owner rule: no full suite before the milestone). Decisions: artboard wins over the spec (title line height 1.45, `heading-lg`, two overline styles, `accent` vs `brand`); body text now 14 px; old token names kept until screens are restyled. Risks: derived dark theme not seen by the owner; U+202F missing in the fonts; existing screens change slightly (radii, shadows, 14 px base) |
| UX0-T02 | Visual comparison harness (`render.mjs`, `make ux-compare`) | done 2026-11-20 (local; implementer Sonnet, controller check: tooling only, no reviewer; the controller re-rendered Main at 1440x900). `docs/ui-redesign/render.mjs` (artboard to PNG, Playwright from `e2e/node_modules`), `compare.mjs` (login as the seeded professor, pair at 1440 and 390, `VARIANT=rtl\|dark`), `scripts/ux-compare.sh`, README; `ROUTE` takes `{org}` and `{class}`; shots are gitignored (`git add -f` to keep). Limits: the mockup side needs network for Google Fonts, the QR in Main is a broken canvas blob, the app shot is viewport-only, the rtl variant was not run, a pre-existing React warning (`AccountTimeZone`) shows in the app console |
| UX0-T03 | Demo seed matching the mockups (`make seed-ux`, `seed-ux-reset`) | done 2026-11-20 (local; implementer Sonnet, controller check: `go vet`, localhost-only guard shared with `make seed`; dev-only, no reviewer). Org "Université Hassan II — FS", L3 Informatique — Algorithmique (48 students, 8 sessions, 87 % mean) and GI2 (38 students, assignments, labs, quizzes, gradebook 30/20/50), key figures confirmed by SQL by the implementer; written as plain SQL by the DB owner like the base seed. Not reproduced (README): the artboards contradict each other (36 vs 48 students, other classes), per-student attendance/status, overview KPIs, rooms and timetable, pins/reactions/presence, uploads, relative "now" hours. Notes: `{class}` in `ux-compare` resolves to GI2, pass the L3 id for Main; the local dev DB was reset and reseeded (old browser sessions invalid); one extra discussion message added to reach the badge 7 |
| UX0-T04 | Kit primitives restyled (Button, IconButton, Field/Input/Select/Textarea, SearchField, Checkbox, Radio, Menu, Badge/StatusPill, Avatar, Tabs, Card, Kbd, 83 artboard icons) | done 2026-11-20/21 (local; implementer Opus, reviewer Opus: nothing blocking; should-fix applied: icons by meaning, checkbox/radio whole-row target, chip Select on phones, Markdown upload busy state, `students.spec` preference-save race). Web 1451 tests, lint, typecheck, build, budget (shell JS 279.8 KB, CSS 18.2 KB); e2e smoke courses, quiz-take, header, login, students plus the 9 other specs using `.check()` green. Existing component APIs kept. **Owner decision pending:** input borders follow the artboards (about 1.25:1 on white, below the 3:1 non-text guideline), recorded as an exception in design-spec §1.6; one token `--border-input`, the alternative `#8E8B84` (3.4:1) is a one-line change. Other changes: ghost buttons now ink, md buttons 40 px on phones with a 48 px touch area on touch screens, Tabs count pill accent, the plan's "43 icons" is 55 new + 28 replaced |
| UX0-T05 | Kit additions (Switch, SegmentedControl, FilterChip/ChipRow, RadioCardGroup, StatCard/StatGrid, ProgressBar, ListRow, SelectionBar, Stepper, InfoBanner, CodeChars, DayBadge, Pagination, EmptyState restyle) | done 2026-11-21 (local; implementer Opus, reviewer Opus: no code blocker; applied: switch off-track and radio ring at 3:1 (`--switch-off`, `--radio-ring` = #8E8B84, controller decision, deviates from the artboard on purpose, one-token revert in design-spec §1.6), hideLabel touch target, segmented overflow, SelectionBar role group, Pagination 0 sur 0). Web 1475 tests, lint, typecheck, build, budget (shell 280.1 KB, CSS 19.6 KB); e2e smoke courses, quiz-take, header, login, students, engagement, chat green; 13 artboard-vs-kit pairs in `docs/ui-redesign/shots/UX0-T05/`. The 9 production switches and the LiveRoster filters now use the kit components (look changes before their screens are restyled). Warning-banner border follows the artboards (#F3E3B3). Left for screen tasks: SegmentedControl candidates (ClassAttendance, ClassStudents, ClassChat, AttendanceStats, MarkdownEditor, LabPage, language/theme toggles), SpeedGrader radio cards, ChatConversation progress. Accepted exceptions: input borders (owner decision pending), progress fills under 3:1 (decorative) |
| UX0-T06 | Overlays, phone patterns, page layout | done 2026-11-21 (local; implementer Opus, reviewer Opus: no blocker; should-fix applied by a Sonnet implementer: focus return after `close()`, `/dev/shell` test, action bar offset by `--bottom-bar-height`, demo links, Breadcrumb span). Web 1502 tests (7 timeout flakes under full-suite load, green alone), lint, typecheck, build; e2e smoke courses, header, login, quiz-take, security-headers green. Risks: iOS Safari ignores `overflow:hidden` scroll lock on `html`; `tabbables()` does not skip hidden elements; Modal default 37.5rem and 1400px cap change 39 modals and wide pages unseen visually; PageHeader actions now bottom-aligned for 62 callers; nav height in `--bottom-bar-height` is a hand-written expression |
| UX0-T07 | DataTable restyle + hand-rolled charts | done 2026-11-21 (local; implementer Opus, controller self-review, no separate reviewer: kit styling, the 15 table callers keep their API). Table: sortable headers (`sort`, `onSortChange`, `aria-sort`, `sortRows` in `ui/table-sort.ts`), selection column, sticky first column, row action menu (`Menu fixed`: placed against the viewport so the scrolling card does not clip it, closes on scroll or resize), toolbar and footer slots, three densities; charts `BarChart`, `Histogram`, `HBarList`, `RingTimer` in `ui/charts` with a hidden text alternative each; tokens `--row-selected`, `--chart-low`. Web 1522 tests (20 new), lint, typecheck, build; budget reports charts 2.6 KB gzip (under 5 KB, stays in the shell, check added to `check-bundle.mjs`); e2e smoke courses, students, header, security-headers green; gallery shots light and dark in `docs/ui-redesign/shots/UX0-T07/`. Risks: existing tables change look (r24 card, 36 px header, row hover) before their screens are restyled; a fixed row menu closes on any scroll; `chart-low` and the histogram red bins are decorative (counts written above each bar); charts not yet used by a page |
| UX0-T08 | Formatting utilities (fr/ar, org zone) | done 2026-11-21 (local; implementer and controller one pass, no separate reviewer: pure formatting functions, no server or authorisation). In `web/src/i18n/format.ts`: `formatNumber`, `formatPercent` (`87 %`, no-break space in fr), `formatGrade` + `gradeParts`, `formatShortDate` (`jeu. 19 nov.`, `19/11`, `19/11/2026 · 10:00`), `formatRelative` (`il y a 2 h`, `Hier`, `Mar.`, `dans 1 j 4 h`), `formatDuration` (`64 min`, `12:40`), `formatBytes`, all taking the org-zone formatters; `initials` is now one implementation (`ui/avatar-tone.ts`; the header's account button and `StudentProfile` use it). Web 1550 tests (28 new), lint, typecheck, build, budget green; no e2e run (nothing a journey reads changed except units below). Changes to existing prints: fr sizes read `Ko`/`Mo`/`Go` (were `ko`), the student profile's initials come from the first and last word (were the first two). Not done: the new formatters are not yet called by screens (the screen tasks adopt them); Arabic compact relative drops to Intl wording and has no mockup to check against |
| UX1-T01 | Header, rail and phone navigation | done 2026-11-21 (local; implementer Sonnet at the owner's word, controller review: diff read, checks rerun, the 1440 and 390 frames compared with Main and MClasses; no separate reviewer: UI only, authorisation unchanged). One frame for professor, student and admin: Main's header (logo tile, org button, `search` slot left empty for UX1-T02, language text, theme, bell as a dot with the count in its name, accent avatar), the 64 px rail from 768 px (Classes, Calendrier, Cours, Grilles; students and admin keep their own items) and `MobileBottomNav` below it. Sidebar, drawer, collapse timer, `kourassa.sidebar` and the keys `nav.collapse/expand/menu/close` removed. Web 1547 tests (4 timeout flakes under full-suite load, green alone), lint, typecheck, build, budget; e2e header, m7, m8, chat-unread, chat, courses, students, invite-accept, login, absence-alerts, badges, chat-moderation green at 2 workers (the implementer's first 14-spec run at default parallelism had load flakes). Pairs in `docs/ui-redesign/shots/UX1-T01/`. Renamed ids: `*-sidebar-nav-item-*` to `*-rail-item-*`; `-topbar-org` is now a menu button (`-topbar-org-label` when plain); the bell badge is a dot. Risks: `/admin` overflows 360 px by ~50 px with health data (a later admin task); the org name is cut at 9 rem on phones; the rail's sticky offset and the phone header height are constants; RTL and dark not checked by screenshot; the unread dot not seen in a screenshot (seed has none); `/workspace` org picker has neither rail nor bottom nav |
| UX1-T02s | Global search, server (`GET /app/orgs/{org}/search?q=`, spec `docs/specs/search.md`, migration 00120) | done 2026-11-21 (local; implementer Sonnet, reviewer Opus: one blocking fixed (assignment hits returned `assessments.state`, always `draft`; now the assignment's own state, exact-state test), should-fix applied: materials limited to page, link and video (a file item's title can be a file name), spec RLS text, zero-width characters folded, a query that folds under 3 code points is `400 q_too_short`, the collaborator-RLS test asserts both ways). Backend `go vet`, `gofmt` and the full `go test ./...` rerun green by the controller with `DATABASE_URL` set (14 search tests, 0 skipped; **without `DATABASE_URL` they skip**). Dev API restarted (migration 00120 applied). Decisions: only classes the professor owns in the path's org, active members of active accounts, archived classes flagged, join codes and notes never searched or returned, no audit, no rate limit, 7 statements per request, 5 per kind. Risks: `app_fold` is not inlined (`SET search_path`), about 1 s at 100k member rows (50 classes x 2000), next step a persisted folded column or a trigram index; `unaccent` must be creatable by the migration role (a trusted extension); no Arabic letter-variant folding; course titles and question-bank items are not searched. Web contract for UX1-T02: hits carry `class_id`, `class_title`, `class_archived`; links under `/w/$orgId/` (student `classes/$classId/students/$memberId`, assignment, quiz, lab, class, material `courses/$courseId/items/$itemId`, link `courses/$courseId`); `q_too_short` is a state, not an error |
| UX1-T02 | ⌘K search (header field, popover, recent queries, phone search page) | done 2026-11-21 (local; implementer Sonnet, controller review: checks rerun, popover and phone shots read, `search` and `header` e2e rerun at 2 workers; no separate reviewer: UI only over the reviewed T02s read). Professor header only: combobox (ARIA 1.2 listbox), ⌘K / Ctrl+K (ignored while a dialog is open), arrows/Home/End/Enter/Esc, groups Devoirs, Quiz, TP, Supports, Classes, Étudiants, states (hint under 3 characters, skeleton, empty, error with retry), recent queries (5, text only); phone: icon in the top bar and a page `/workspace/$orgId/search`. Web 1596 tests, lint, typecheck, build, budget (shell 282.9 KB); e2e `search`, `header`, `courses`, `invite-accept`, `orgs` green. Decisions: recents key `kourassa.search-recents.<accountId>` is deliberately NOT in `DEVICE_KEYS` (those survive logout; a shared device would keep the last professor's student-name queries), dropped by logout's Clear-Site-Data, not written under impersonation; on phones the org button is the icon (the header overflowed 360 px before) and the name is its accessible name. Note: the `MobileSearch` artboard is the discussion search (messages, files), UX3-T03s/T05; only its field pattern (pill + Annuler) was reused. Risks: each page renders its own `ProfessorShell`, so the header field remounts when a lazy page replaces the previous one (text typed in that instant is lost); no match highlighting; no Delete key for recents; the console warning (`AccountTimeZone`/`RealtimeProvider`) is still not investigated |
| UX1 | Shell and search | done 2026-11-21 (T01, T02s, T02) |
| UX2-T01s | Class overview read (`GET /app/classes/{id}/overview`, spec `docs/specs/class-overview.md`, migration 00121) | done 2026-11-21 (local; implementer Sonnet, reviewer Opus: nothing blocking; should-fix applied: the assignment counts scanned the whole `assignments` table (now through `assessments`, EXPLAIN checked for every overview query), the migration backfill is set-based (no per-class audit-log scans under the table lock), spec corrections). Backend `go vet`, `gofmt` and the full `go test ./...` rerun green by the controller with `DATABASE_URL` set (overview tests 0 skipped). Dev API restarted (00121 applied). Decisions: owner only (others 404, student/admin 403); `to_grade` and the last quiz mean come from `grading.LoadBook` (agrees with the grid; adds 9 statements, 24 per read in all, flat from a handful of rows to 301 members, median 18 ms); attendance rate (present+late)/(present+late+absent), excused out, over the last 8 closed sessions, active members; `under_rate` = below 70 % with at least 4 counted sessions (risk's rule); a join-code use is a join creating a pending or active membership (a re-ask by a rejected student counts, repeats, approvals and refusals do not); the room comes from the session's timetable slot. Contract for UX2-T02..T04: see the spec (`counts`, `next_session`, `kpis`, `attendance`, `todo` ≤6 in fixed order join_requests, assignment_closing, discussion, draft_lab, `join`). Not done / for the web tasks: no session-to-material link, so `next_session.materials` is 0 until UX6 (hide "Supports" at 0); chat has no threads, so the discussion item has no title until UX3; no session title (write "Séance {number}"); no room edit path (T02 adds a nullable `classes.default_room` and its edit if wanted); after "Nouveau code" refetch the overview; `join_code_uses` for existing classes is an approximation; `unread` counts archived classes too |
| UX2-T02 | Class header, tabs with counts, Réglages tab | done 2026-11-21 (local; implementer Sonnet, controller review: checks rerun, header shot read, `chat-unread` and `m11` e2e rerun by the controller; no separate reviewer: UI only over the reviewed overview read). Header per Main (breadcrumb, h1 32 px, semester pill, course, students, room when known, hero "Démarrer une séance", disabled when `read_only`); counts from the one overview read (Discussion = unread accent pill, Étudiants = students, Devoirs = to grade, warning tone; nothing at 0, while loading or on error), refreshed on window focus and by a debounced refetch when any class query or the chat totals are invalidated; Réglages = last tab (`?tab=settings`) holding SettingsForm, emails, absence limit, AI, engagement, risk and the archive card unchanged; the join queue, join code card and class attendance rate stay on the Overview until UX2-T03. `PageHeader` gained optional `metaSize`/`titleSize` (defaults unchanged) and the phone title block now takes the full row. Web 1602 tests, lint, typecheck, build, budget (shell 283.2 KB); e2e `classes`, `ai-class-settings`, `absence-alerts`, `badges`, `quiz-badges`, `engagement`, `gradebook`, `m9`, `risk`, `courses`, `students`, `header`, `search`, `chat-unread`, `m11` green (nine specs now open `?tab=settings`; the agent's first `chat-unread`/`m11` admin sign-in failures were environmental and did not reproduce). Not done / risks: breadcrumb shows the full class title (the artboard's short name has no source); no room line in the seed (unit-tested); dark theme and the live Discussion pill not seen in a screenshot; `ux-compare VARIANT=rtl` still renders LTR (tooling bug, the agent toggled the language by script); Arabic copy is a draft for the owner. The agent switched the dev professor's active org to uh2-fs while looking up ids |
| UX2-T03 | Overview dashboard (Main) | done 2026-11-21 (local; implementer Sonnet, reviewer Opus; the implementer stopped with lint and test failures, which the controller fixed; review findings applied: e2e specs `classes`, `materials`, `students` updated and green, kebab-case todo test ids, no "Planifier" link when read-only, unused `overview.error` key removed, `JoinQueue` card styling dropped). Web 1616 tests, lint, typecheck, build, budget (shell 285.7 KB, CSS 21.2 KB). Not done / risks: the join queue opens only from the "Valider" to-do item (nothing opens it if the overview read fails); relative times use the client clock; attendance rounds to whole percent; Arabic copy is a draft; dark theme not seen in a screenshot |
| UX2-T04 | Phone class home + pinned sections | done 2026-11-21 (local; implementer Sonnet, reviewer Opus: nothing blocking; applied: auth spec row, pinned save merges only its field into the cached account, panel keyed per section). Migration 00122 `accounts.pinned_class_sections` (NULL = default four), `PUT /app/me/pinned-sections`. Web 1624 tests, lint, typecheck, build, budget (shell 286.5 KB); full backend `go test ./...` green; e2e `classes`, `chat-unread`, `students`, `m8`, `materials` green. Not done / risks: no phone screenshot compared with the artboard; three buttons on the phone join card may be tight at 360 px (check fr/ar); no summary for Annonces/Présence/Notes and "N TP"/"N éléments" instead of the artboard's wording (no source in the read); Arabic draft; no e2e for the phone home |
| UX4-T08 | Risk flags as icons with tooltips (owner request 2026-11-21, `UX.md` §UX4; queued, runs after UX3-T01s) | todo |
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
| M11 Engagement + early warning (`v1.8`) | todo (T01–T04) |
| M12 Projects / internships (`v2.0`) | todo (T01–T07) |
| M13 PhD supervision (`v2.1`) | todo (T01–T06) |
