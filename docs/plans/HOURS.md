# Teaching hours and session cancellation (owner, 2026-11-26)

Hours per class are decided at yearly meetings, per activity type (cours, TD,
TP). The class overview shows allocated against done. A session can be
cancelled, with a reason. Local only: no deploy until the owner says so.

## Owner decisions (2026-11-26)
1. An allocation is **per type for the whole class**: all TD groups together use
   up the TD hours.
2. A completed session counts its **actual time, capped at its planned length**:
   from opening to close, never past its planned end.
3. A session can be cancelled **until it ends** (planned or running), not after.
4. A cancelled session's attendance records are kept but **count nowhere**.
5. The allocation is optional, set at class creation. Without it the overview
   shows time done only.
6. Only taught sessions count, live labs included. Offline (normal) labs and
   assignments never count.

## Rules derived (controller; the owner may overturn)
- Type of a session: its group's kind; a whole-class session is **cours**.
- A live lab runs inside a session, so its time is counted once, as that
  session. Cancelling the session closes its live lab; submissions are kept.
- Allocations can be changed later in the class settings (whole minutes,
  entered in hours; none, or 0 to 1000 h per type).
- A session closed automatically with nobody checked in ("to verify") counts
  **only once the professor confirms it**: otherwise a session that never took
  place would use up hours, and it can no longer be cancelled.
- A reason is required (1 to 500 characters). It is **not shown to students**
  (owner, 2026-11-26): they only see that the session is cancelled.
- A cancelled planned session stays on record, so the timetable does not
  generate it again. Cancellation is final.
- An open or planned session is not "done": only closed ones count.

## Tasks (one at a time)
- **H-T01s** (server, migration `00150`): cancel a planned or open session with a
  reason; state `cancelled`; excluded from every attendance computation
  (rates, grid, history, stats, exports, alerts, risk, engagement, overview,
  calendar, student views); live lab closed; audit; notification to the
  students concerned; data rights.
- **H-T02s** (server, migration `00151`): allocated minutes per type on a class
  (create and edit); hours breakdown (allocated, done, remaining or over,
  sessions counted, sessions awaiting confirmation, cancelled) in the class
  overview read.
- **H-T03** (screens): cancel action with the reason (live session, planned
  list, phone remote), cancelled state for professor and students. Also the
  screens that treat any status but `closed` or `planned` as live: the lab
  session pickers (`ClassLabs`, `LabPage`, `ImportLabsDialog`) and
  `LiveRosterPage` (status label, correction button); the bell sentence
  `attendance.session_cancelled`. Must ship together with H-T01s.
- **H-T04** (screens): also coalesce the overview refresh on
  `attendance.session` events (`session-event.ts` invalidates once per event)
  and test it. Hours inputs at class creation and in settings; the
  breakdown on the class overview.
- **H-T05**: e2e journey, release note.
