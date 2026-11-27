# One account per email (owner, 2026-11-26)

Second release, with Google sign-in (`GOOGLE-SIGNIN.md`), after the current one.
Not started; the first task is the design.

## Owner decisions
1. **An email belongs to exactly one account**, whatever its type: platform
   admin, professor or student.
2. **A student has one account that can belong to several institutions**, in
   the same way as a professor (one account, a membership per institution,
   the same institution switching; confirmed 2026-11-27).
3. A professor who is also a student somewhere uses another email.
4. The live database holds test data only: **wipe it with this release** (a
   backup first) and seed minimal data: the platform admin, one institution with
   a semester, one professor, one course and class, three students.

**Also in this release** (owner request 2026-11-27): names in Arabic and French,
shown in the language in use. Plan: `NAMES.md` (after the schema tasks here and
before the student Google sign-in task).

## What it touches (to be designed before any code)
Today a student account carries its institution (`accounts.org_id`, unique
`(org_id, lower(email))` and `(org_id, google_sub)`; ROADMAP 2.4). The change
reaches: account schema and indexes, sign-in, sign-up and the institution
picker, sessions and the active institution, row-level security, class joins,
institutional email and ID (per institution), student merge (mostly obsolete),
data export and deletion (per institution or the whole account), the staff data
requests (`DATA-REQUESTS.md`), search, rosters and imports, invitations (an
email already used by another type), seeds, ROADMAP 2.4.

## Tasks
- **A-T01** (design, no code): spec of the new model and its rules, the list of
  every affected query, policy and function, and the open questions for the
  owner.
- Then implementation tasks, set by the design.
- Last: the release, including the backup, the wipe and the seed of the live
  database. The wipe is confirmed with the owner again just before it runs.
