# Student portal: missing features and redesign (audit of 2026-11-26)

**Status:** proposal, not approved. Nothing here is started.

## How it was checked
Student routes in `web/src/router.tsx`, the API routes with `authz.Student`
against the calls and payload fields the student screens use, `docs/plans/UX.md`,
`docs/ui-redesign/screen-map.md` and the specs of the features found missing.
Not done: a visual check in a browser, and a line-by-line read of the whole
repository. Discussion features were checked by their shared components only.

## 1. Redesign state
The student redesign (`UX13-T01`) was never started: the redesign stopped after
`UX10-T02s`. Student screens take the new colours and fonts from the tokens and
the shell header from `UX1-T01`, and little else. The mockups have no student
artboard.

| Screen | State |
|---|---|
| Classes home and class page (`StudentAppPages`), announcements, chat cards | old layout and type scale |
| Materials and item (`StudentMaterials`) | old |
| Quizzes list, attempt, review | old |
| Assignments (`StudentAssignments`) | old, untouched since 2026-11-14 |
| Grades, points, badges | old |
| Labs (`StudentLabs`) | old, untouched since 2026-11-15 |
| Check-in, attendance, justifications | old |
| Calendar, account, join / sign-up / verify | old |
| PhD (`StudentPhdPages`) | new kit (built with M13), one long page, no tabs |
| Projects | redesigned (PX-T04) |

"Old" means the pre-redesign type classes, no kit `Card`, mostly no shared page
header or empty state.

## 2. Features the server has and the student cannot use
| # | Gap | Server | Web today |
|---|---|---|---|
| G1 | **Late submission is blocked.** With a late-penalty rule the server accepts late work (`UX9-T01s`), but the form is disabled after the due date and the assignment reads as missed. | done | bug |
| G2 | The late-penalty rule is not announced on assignments, and the points removed are not shown with the grade. | `late_penalty` in both reads | ignored |
| G3 | **PDF annotations are never shown to the student** (decision D11 says they are). | `GET /app/me/.../annotations` | no call |
| G4 | Lab help request ("Demander de l'aide"). | done (`UX10-T02s`) | none |
| G5 | The professor's message to the lab room. | `room_message`, `lab.room_message` | ignored |
| G6 | The "writing now" signal (`lab.drafting`), which inactivity and the lab statistics rely on, is never sent. | done | none |
| G7 | A muted student is not told when the mute ends. | `muted_until` | typed, unused |
| G8 | The "my data" hint names neither projects nor PhD. | export done | copy |
| G9 | Comments on one PhD report or publication. | API accepts the target | record only (both roles) |

**Dependency for G4 and G5:** the professor has no screen for them either (no
call to the lab room, the help queue or the room message). A student help button
alone would send requests nobody sees, so both sides ship together
(`UX10-T03` / `T04`, never built).

No gap found: all quiz question kinds can be answered; every notification kind
has a bell entry.

## 3. Plan
One task at a time, `AGENTS.md` rules. Screen tasks: `fr`/`ar`, phone first,
`data-testid`, component tests, loading / empty / error / read-only states.

### Part A: fixes (no redesign needed, ship first)
- **SX-T01** Late work: allow it when the rule says so, announce the rule, show
  the penalty with the grade (G1, G2).
- **SX-T02** Annotated copy: the student opens their graded PDF with the
  annotations, reusing the lazy PDF viewer, older versions included (G3).
- **SX-T03** Live lab, both sides: help button and queue, room message, drafting
  signal (G4 to G6). Includes the professor's part of the live lab page.
- **SX-T04** Mute end date, "my data" hint (G7, G8).

### Part B: student redesign (replaces `UX13-T01`)
- **SX-T05** Student patterns and shell: page header, cards, list rows, empty
  and read-only states, bottom navigation. One screen (class page) drawn first
  and approved by the owner, since there is no artboard.
- **SX-T06** Classes home and class page, announcements, chat cards. Tabs in the
  URL, like the project page, instead of one long page if the owner agrees.
- **SX-T07** Materials and item.
- **SX-T08** Quizzes: list, attempt, review. The attempt screen is the most
  sensitive: autosave, timer and reconnect behaviour must not change.
- **SX-T09** Assignments and grades.
- **SX-T10** Labs.
- **SX-T11** Check-in, attendance, justifications, points and badges.
- **SX-T12** Calendar, account, join, sign-up, verify.
- **SX-T13** (optional) PhD pages in tabs; G9.
- **SX-T14** Release: e2e journeys updated, screenshots at 390 and 1440 in `fr`,
  `ar` and dark, release note.

## 4. Outside this plan
Redesign work never built on the professor side: `UX10-T03/T04` (except the
parts in SX-T03), `UX11` gradebook, `UX12` calendar, classes, rubrics and account
(including office hours, which would also appear in student calendars).

## 5. Questions for the owner
1. Ship Part A before the redesign? (recommended)
2. SX-T03 needs professor screens too: include them? (recommended)
3. Class page in tabs, like projects?
4. Redesign PhD pages (SX-T13)?
