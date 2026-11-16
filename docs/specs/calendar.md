# Calendar (M7-T05a)

Plan: `docs/plans/M7.md` (decision 7; task M7-T05, T05a). Code: `backend/internal/calendar` (`calendar.go`: the reads and `Student` / `Professor`, the builders the iCal feed of M7-T05b reuses), queries `internal/db/queries/calendar.sql`; web `web/src/app/calendar-api.ts` (the reads, the month arithmetic in a zone), `web/src/pages/CalendarPage.tsx` (both pages). No migration.

T05a is the read and the view; T05b the iCal feed (`GET /cal/{token}.ics`), which calls `calendar.Student` or `calendar.Professor` for its account and its own window (past 14 + next 90 days, so in several ≤ 62-day reads, or one call to the builder, which has no bound of its own).

## Decided (M7-T05a, by the implementer; the controller may overturn)
- **Paths follow the repo's convention:** the student's reads live under `/app/me/…`, so the student's calendar is `GET /app/me/calendar` (the plan said `/app/student/calendar`); the professor's is `GET /app/calendar`.
- **Active classes:** a class not archived, in an org not archived. A student: the classes of the active org they are an **active** member of (a pending, rejected or removed member gets nothing of that class). A professor: the classes they own in the active org (a colleague's, another org's: never).
- **Published only, and what a student would see on the class page:** a quiz out of draft; an assignment `open` **once its opening (`opens_at`, "Visible à partir du") has passed**; a normal lab out of draft once its opening has passed. Before their opening, assignments and labs are hidden from students (the class page does not show them either), so the calendar does not show them early. The professor sees every one out of draft, the future ones too. Deleted rows are gone (quizzes, labs, assignments and planned sessions are deleted outright); closed sessions are not listed (planned and open only).
- **Extensions:** a student's quiz ends at `closes_at + their own extension_s`; an assignment's due date is the later of the due date and their own `assignment_extensions.until`; a lab ends at their own `lab_extensions.until` when it runs past the due date or the lab is closed (the class list's rule, M4-T06; here also once past, since the calendar shows history). Each such item has `extended: true`. Another student's extension never moves anything: every extension is joined on the reader's own membership. The professor sees the plain windows (`extended` always false).
- **Live labs** have no dates of their own: they are not listed (their session is). A normal lab with an opening and a due date is a window; with only one of the two, a point at it; with neither, nothing.
- **Sessions:** planned (`planned_for` → `ends_at`) or open (`opened_at` → `ends_at`), with their group. A student sees the whole class's and their own groups'; the professor all of their classes'.
- **Overlap:** a window item `[start, end)` is listed when `start < to` and `end > from`; a point when `from ≤ start < to`.
- **One query per kind** (four per read), over all the person's classes; each bounded at 1,000 rows (a 62-day window over ~10 classes is far below).
- **The zone:** every item carries `timezone`, its class's org's (rule 13). A student's read is scoped to the active org (one account per org), so in practice it equals the account's zone; the view still reads each student item in its own `timezone`, and the professor's in the active org's (`useTimeZone()`).
- **Link target:** the web builds it from `kind`, `id` and `class_id` (no URL in the answer; the feed builds its own).

## API
`Cache-Control: no-store`. A read transaction in the active org's scope (RLS).

| Route | Access | |
|---|---|---|
| `GET /app/me/calendar?from=&to=` | `authz.Student` | the student's items |
| `GET /app/calendar?from=&to=` | `authz.Professor` (an impersonation reads) | the items of the classes they own in the active org |

- `from`, `to`: RFC 3339 instants, `[from, to)`. Missing, malformed, or `to` not after `from`: `400 invalid_window`. Longer than 62 days: `400 window_too_long`.
- Answer: `{from, to, items: [{kind, id, class_id, class_title, title, start, end, group, status, extended, timezone}]}` by `start`, then kind and id.
  - `kind`: `quiz`, `assignment`, `lab`, `session`. `title`: the item's (`""` for a session; the view says "Séance").
  - `start`, `end`: instants; `end` `null` for a point (an assignment's due date, a lab with one date).
  - `group`: a session's `{id, kind, name}`, `null` for the whole class and the other kinds. `status`: a session's `planned` or `open`, else `""`.
- The admin and the other role: `403`; signed out `401`.

## Screens
- **Nav:** "Calendrier" (ar "التقويم", the calendar icon) after Grades in the student's tabs (`/home/calendar`) and after Classes in the professor's sidebar (`/workspace/$orgId/calendar`).
- **Month:** `?month=YYYY-MM` (none: this month in the org's zone). The toolbar: previous, next, "Aujourd'hui" (back to this month, disabled on it), the month's name. The read's window is the grid's days (whole weeks from Monday, 28 to 42 days), from midnight in the org's zone. Drawn once the zone is known (`WithTimeZone`, `calendar-zone-loading` / `-zone-failed`).
- **Laptops (`lg`):** a 7-column month grid; the neighbouring months' days dimmed, today marked (`aria-current="date"`). **Phones:** an agenda of the month's days that have something, or "Rien de prévu ce mois-ci".
- **Entries:** an item shows on its start's day and its end's day (once when the same, and a point once): "19:00–21:00", "Début 08:00", "Fin 08:00", "À rendre 23:59"; an item running across all the days shows once on the first, "En cours". Each with its kind (badge), title ("Séance · TD G1" for a session), class, and "Prolongé pour vous" when the student's extension moved it. Times in the item's zone (above).
- **Links:** a student: a lab to its page, the rest to the class page; a professor: the quiz, assignment or lab editor, a session to the class's attendance tab.
- **Live:** the student's key sits under `['me','classes']` and the professor's under `['classes']`, so membership changes, quiz and lab opened / closed refetch it; `attendance.session`, `lab.extension` and `assignment.extension` invalidate it too. Read only (nothing to write), so it works the same under impersonation.
- Test ids: `calendar-prev`, `-next`, `-today`, `-month`, `-grid`, `calendar-day-{date}`, `calendar-grid-{kind}-{id}-{part}` (`part`: `single`, `start`, `end`, `ongoing`), `calendar-agenda`, `calendar-agenda-{date}`, `calendar-agenda-{kind}-{id}-{part}`, `calendar-empty`, `calendar-loading`, `calendar-error`; each entry's `-link`, `-link-when`, `-link-title`, `-link-class`, `-link-extended`.

## Tests
- `internal/calendar/calendar_test.go`: `TestCalendar` (each student sees their own quiz, assignment and lab extension, never the other's; drafts, a deleted lab, an archived class, a closed session, an assignment before its opening never appear for a student; pending, removed and outside students see nothing; the whole class's and their group's sessions, not another group's; the professor's plain windows, the future assignment included; an impersonation reads; a colleague and another org's professor never see the class; overlap at the edges, an extension extending past a window's start), `TestCalendarAccess` (62 days ok, more `window_too_long`, every malformed window `invalid_window`, the roles, `no-store`). The org is in `Pacific/Honolulu`.
- `internal/server/server_test.go`: the routes' access classes.
- `web/src/pages/Calendar.test.tsx`: the professor's grid and agenda in `Pacific/Honolulu` (an instant at 05:00 UTC on Dec 2 is on Dec 1, 19:00), the read's window from Honolulu midnight, links, prev / next / today, the nav entry, every element's test id; a failed read, refetched by `attendance.session`; the student's agenda, extension mark, links and tab; Arabic (copy, month, RTL); the empty month; the month arithmetic. `StudentAppPages.test.tsx`: the four tabs.

## Open
- **No per-student view for the professor** (who has an extension until when): the class's pages say it.
- **T06's timetable** creates ordinary planned sessions: they appear with no change here.
- **Today** is computed at the page's mount; a page left open across midnight keeps the old day marked until it is opened again.
- **Live:** a professor's own edits (a quiz's dates) refetch the calendar when the page is opened again (it reads on mount), not while it is open in another tab.
