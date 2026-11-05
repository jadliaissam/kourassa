# pilot-v0.2 — Classes and QR attendance (M1)

- **Tag:** `pilot-v0.2`. **Not set yet:** it waits for the owner's review of the Arabic copy and the open checklist items below. It will point to the merge commit of M1-T26; the deployed image tag is that commit's sha.
- **Live:** the M1 tasks are deployed as they merge, the last on 2026-11-05 at https://kourassa-web.captain-3.duckdns.org.
- **Tasks:** M1-T01 to M1-T26, after `pilot-v0.2-rc1` (M1-T01–T15, T24):
  - M1-T07b account and security;
  - M1-T16 participation marks; M1-T17 corrections, excused status and flags;
  - M1-T18 the Attendance tab; M1-T19 stats, exports and the printable sheet;
  - M1-T20 the student's page for the professor; M1-T21 absence justifications; M1-T22 archive and deactivation effects;
  - M1-T23a data export and M1-T23b account deletion;
  - M1-T25 the landing page and contact form; M1-T26 the admin home counters.
- **Not in it:** M1-T04b (Google sign-in; blocked on the domain and the OAuth client, G4/G8).

## What changed for users since rc1
- **Professors:**
  - **Marks and corrections:** +/− participation marks from the live roster; corrections with a reason, and excused status.
  - **Attendance tab and exports:** advisory flags on check-ins, the sessions list and grid, stats per group, CSV/XLSX exports and the printable sign-in sheet.
  - **Student page:** history, marks and a private note.
  - **Justifications:** the pending ones on the Présence tab, each session's on its page.
  - **Archiving:** a class can be archived (read-only, purged a year later) and unarchived.
- **Students:**
  - **Account:** password change, sessions and devices, saved preferences.
  - **Justifications:** a justification (file and/or note) for an absence or a lateness.
  - **Data rights:** a download of their data (no professor notes nor marks), and account deletion. The account is frozen 7 days, and signing in or resetting the password cancels it.
- **Visitors:** a landing page at `/` with a contact form.
- **Admin:** classes, students, sessions this week and professors without a class on the home page.

## Operator notes
- **Migrations:** up to 00033 run on start. All are additive: 00030 read-only sessions, 00031 student deletion, 00032 the contact daily counter, 00033 the admin counters.
- **New environment variables** (all optional, in `backend/.env.example`):
  - `CONTACT_RATE_PER_HOUR` (default 3 per IP);
  - `CONTACT_MAX_PER_DAY` (default 100 emails a day).
- **New sweeper task:** `datarights.purge_due` (every 10 min) purges students 7 days after their deletion request. Their files leave the storage too.
- **Deploys:** the deploy job twice met `ECONNREFUSED` on the server's port 443 (2026-11-05, 17:02–17:04 UTC); the site was briefly unreachable, and the third attempt deployed. Rerun a failed deploy once before assuming a fault. Watch the CapRover proxy if it recurs.
- **E2E:** the post-deploy run had two flaky logins on 2026-11-05 (a rerun passed). The journeys that need the mail catcher (join + approve, deep-link check-in) run locally with `make e2e-local ARGS="tests/students.spec.ts tests/classes.spec.ts"`: both passed on 2026-11-05.

## M1 exit checklist (ROADMAP M1)
On the deployed site unless noted. Items marked "owner" wait for the owner; "local" ones ran in `make e2e-local`.
- [x] Professor: course shell and class (semester, groups), roster import with groups, the join link (`classes.spec`, local and production).
- [ ] Student sign-up, joining from a phone, approval:
  - [x] Email with verification, the approval seen live (`students.spec`, local).
  - [ ] Google sign-in: blocked (M1-T04b, G4/G8).
  - [x] Bulk approve and auto-approve: unit and web tests (M1-T05).
- [x] Apogee ID and institutional email, the roster match confirmed, the right groups (M1-T07a/T09 tests; `students.spec` local for the identity).
- [ ] Start now → projector QR, code, count and names, late in orange:
  - [x] Checked by `students.spec` (local) for a few students.
  - [ ] 20 real phones in a room: owner.
- [x] The phone remote marks present and gives a +/− mark; the auto-close at the end writes absent rows (`TestAutoCloseWritesAbsentOnce`, `classes.spec`).
- [x] Corrections and excused, justification review, sessions list and grid, stats, CSV/XLSX export, printable sheet (M1-T17–T21 tests).
- [x] Student class details page; archive makes the class read-only; a deactivated professor's classes are read-only, and their open sessions close (M1-T20, M1-T22 tests).
- [ ] Data rights, feedback and the landing page:
  - [x] Student export and deletion request with the 7-day grace (M1-T23 tests); professors send feedback (M1-T24).
  - [x] The landing page is live (at the CapRover URL).
  - [ ] Live at the domain (G4): open.
  - [ ] A real contact email and a real feedback email: owner checks.
- [ ] Load test and time zone:
  - [x] 300-check-in load test recorded on a laptop (`docs/perf/checkin.md`); Ramadan time-zone tests green.
  - [ ] The run on the real 2 GB server: owner.

## Owner checks before the tag
- [ ] The Arabic copy (`web/src/i18n/ar.json` and the emails' `ar` templates): reviewed by the owner.
- [ ] A real contact message and a real feedback email received.
- [ ] The load test on the real server, or the risk accepted again for the first class.
