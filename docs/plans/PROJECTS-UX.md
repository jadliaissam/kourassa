# Projects section: fixes and new flows (owner, 2026-11-26)

Follows a review of the M12 screens. Owner: apply all the fixes; **keep
Projects and PhD separate** (no merged navigation entry, PhD screens
unchanged). One release once every task is merged (owner, 2026-11-26).
Spec: `docs/specs/projects.md`. Rules: `AGENTS.md`, ROADMAP §2.9.

## Tasks (one at a time, in order)

- **PX-T01s** (server): data export gaps. Project chat messages are missing from
  `chat_messages.csv` / reactions (the queries inner-join `classes`), and
  project milestones are not exported. Specs: `projects.md`, `data-rights.md`.
- **PX-T02** (screens): safety and flow fixes.
  - No preselected feedback verdict; one feedback form, opened on demand.
  - Creating a project takes students too and opens the new project.
  - Archive and unlink ask for confirmation; delete is not beside "complete".
  - Meetings: upcoming (soonest first), then past (latest first).
- **PX-T03** (screens): professor project page.
  - Header with the students; tabs in the URL: Overview, Plan, Meetings,
    Reports, Discussion (unread count), Details.
  - Overview: what to do (report without feedback, overdue milestones), next
    meeting, milestone progress.
  - Plan: compact rows, status changed in place, other actions in a row menu.
  - Meetings: "close meeting" records the minutes and marks it held.
  - Reports: latest open, older collapsed.
  - Details: read view with "Edit"; students; complete, archive, delete.
  - Limits ("3/100") shown only when reached. Markdown rendered as Markdown.
- **PX-T04** (screens): student project page, same tabs. One project: open it
  directly. "Submit a version" is the main action; the upload form appears on
  demand. Markdown rendered.
- **PX-T05s** (server): list attention data (overdue milestones, reports without
  feedback, next due date, next meeting, unread messages) and title / student
  search, bounded, no N+1.
- **PX-T06** (screens): lists show active projects by default, with search and
  the attention flags, those needing action first.
- **PX-T07** (screens): student navigation shows Projects and PhD only to
  students who have one. Professor navigation unchanged.

Every screen task: `fr` and `ar`, `data-testid`, phone layout, read-only and
impersonation states, component tests, lint, typecheck, budget. No e2e runs on
the development machine.
