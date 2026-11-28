# One account per email (owner, 2026-11-27)

Second release, with Google sign-in (`GOOGLE-SIGNIN.md`). Arabic and French names (`NAMES.md`) were postponed (owner, 2026-11-28). Replaces the 2026-11-26 version of this plan: a student
account no longer spans institutions.

## Owner decisions
1. **An email belongs to exactly one account**, whatever its type: platform
   admin, professor or student.
2. **A student account belongs to one institution.** Professors stay as they
   are: one account, a membership per institution.
3. A professor who is also a student uses another email.
4. Inviting a professor whose email is already a student's (or the admin's) is
   refused, and the admin is told the person needs another email.
5. A Google sign-in with an unknown email is a student: professors are only
   invited.
6. The live database holds test data only: **wipe it with this release** (a
   backup first) and seed the platform admin, one institution with a semester,
   one professor, one course and class, three students.

## Rules derived (the owner may overturn)
- Inviting an existing professor to another institution still works.
- A student who changes institution signs up with another email. An admin
  transfer is not planned.
- Student sign-up and class join with an email that has any account anywhere:
  refused, "log in, or use another address".
- The data model otherwise stays: `accounts.org_id`, row-level security and
  the per-institution data are unchanged.

## Tasks (one at a time)
- **A-T01s** (server, migration `00154`): unique index on `lower(email)` over
  all accounts; the checks above in student sign-up and join, professor
  invitation (create, resend, accept), seeds and any other path that creates an
  account or changes its email, with a clear error code and no 500 on a race;
  drop code that only served one email in several accounts; specs. The
  migration refuses duplicates, so the live database is wiped before it runs
  there, and dev databases are reset. Standard implementer, heavy reviewer.
- **A-T02** (screens): the new errors in `fr`/`ar`; remove the account picker
  where it can no longer occur. Standard.
- Then Google sign-in (`GOOGLE-SIGNIN.md`).
- Last: the release, with the backup, the wipe and the seed. The wipe is
  confirmed with the owner again just before it runs.
