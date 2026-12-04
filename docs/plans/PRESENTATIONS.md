# Student presentations (owner request, 2026-12-03)

A separate **Presentations** tab in a class, for professors and for students.
Professors create presentations, assign students to each one and define its
mark categories. Students see the presentations assigned to them, upload
resources and set the status of their presentation. Local only until the
owner says so. Status: **planned, not started**.

## Owner decisions (2026-12-03, from the request)
1. A **Presentations tab** on the class page, for both roles (professor: manage;
   student: their own).
2. The professor **creates** presentations and **assigns students** to each.
3. The professor defines **mark categories** per presentation (criteria with a
   maximum).
4. A student sees **only the presentations assigned to them**.
5. A student can **upload resources** to their presentation.
6. A student can set the **status**: `in_progress`, `ready_to_present`, `done`,
   `cancelled` (with a motif) or `excused` (with a motif).

## Rules derived (controller; the owner may overturn)
- One presentation has one or more assigned students (a group); every assigned
  student can upload and set the status, and sees the group's resources.
- Initial status is `in_progress`. The professor can set any status too and
  can reset one (audited). `cancelled` and `excused` need a motif (1 to 500
  characters); the motif is shown to the professor and the assigned students,
  never to other students.
- Optional fields: title (required), description, planned date and time, room,
  duration. A date is not required (a presentation can be unscheduled).
- Presentations with a date appear in the class calendar and the iCal feed
  for the assigned students and the professor only (same visibility rule as
  office hours: through membership of the class).
- Marks: the professor enters one mark per category per student (so a group
  can be marked individually); a total is computed from the categories.
  Marks are **hidden from students until the professor publishes** them, with
  the same publish-then-notify pattern as the gradebook.
- Gradebook link: a presentation can feed one manual gradebook column through
  its total (to decide with the gradebook rules; default: not linked until
  the professor links it).
- Resources use the existing file pipeline (`docs/specs/files.md`: types,
  size limits, scanning, signed access), attached to the presentation, listed
  with the uploader and date; the uploader or the professor can remove one.
  Uploads close when the status is `done`, `cancelled` or `excused`, unless
  the professor reopens it.
- Notifications: a student is notified when assigned or unassigned and when
  marks are published; the professor when a status changes (in-app, existing
  categories, no new email template).
- Students who leave the class, are merged or purged follow the existing
  member rules (assignments removed, data export includes their own
  presentations and marks, resources deleted with the account).
- Archived classes: read-only.

## Open questions (defaults in place; the owner may answer any time)
- Should students be able to **view other students' presentations** (title,
  date only)? Default: no.
- Should a student's **self-set status `done`** be confirmed by the professor?
  Default: no, the status is informational; marks are the professor's.
- Should the mark categories come from a **rubric** (M5 rubrics) instead of a
  free list? Default: a simple list of categories, rubric reuse deferred.

## Tasks (one at a time, one concern each)
- **PR-T01s** (server, Opus + Opus reviewer; migration next free): tables for
  presentations, assignees, categories, marks, resources; RLS and ownership;
  routes (professor CRUD, assignment, categories, marks, publish; student
  list/read, status with motif, upload and remove); `authz.Registry`;
  audit (ids only); notifications; calendar item and iCal; data export,
  deletion, merge and purge coverage; spec `docs/specs/presentations.md`.
- **PR-T02** (screens, professor, desktop + phone): the tab with the list,
  create/edit dialog, assignment picker, categories, marks grid, publish.
- **PR-T03** (screens, student, desktop + phone): the tab with assigned
  presentations, resources upload, status control with the motif dialog.
- **PR-T04** (e2e journey + release note): professor creates and assigns,
  student uploads and sets a status, marks published; cross-student
  invisibility checked.

## Constraints
Standing process ROADMAP section 2.9 and `AGENTS.md`: additive migration,
`authz.Registry`, RLS and ownership checks, `data-testid` on every element,
fr and ar copy, no AI attribution. The plan sits after the UX redesign
(UX12 and UX13) unless the owner moves it earlier.
