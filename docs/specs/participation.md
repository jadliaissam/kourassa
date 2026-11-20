# Participation marks (M1-T16)

Code: `backend/internal/participation`, migration `00025_participation.sql`, queries `internal/db/queries/participation.sql`; web `web/src/workspace/participation-api.ts`, `web/src/pages/ParticipationModal.tsx` (opened from the live roster, `LiveRosterPage.tsx`).

## Data
`participation_marks(id, org_id, class_id, member_id, session_id?, value, tag?, note?, created_by, created_at)`: `value` +1 or −1; `tag` one of the quick tags of its sign (`answer`, `question`, `help`, `board` for a +1; `chatter`, `phone`, `unprepared`, `disruption` for a −1; a CHECK keeps the pairing); `note` 1–200 characters. `session_id` is an opened session of the class, never a planned one (which could be deleted). Composite FKs keep the member and the session (when set) in the same class and org. Org RLS; `kourassa_app` has `SELECT, INSERT, DELETE` (a mark never changes).

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `POST /app/classes/{id}/participation` `{member_id, value, tag?, note?, session_id?}` | `201 {mark}`. The member is an active student of the class (`400 invalid_member`); the tag is one of the value's (`invalid_tag`); the note is trimmed, an empty one dropped, at most 200 characters and no NUL (`invalid_note`); the session, when given, is an opened (open or closed) session of the class (`invalid_session`); `invalid_value`. The class's read-only predicate applies (`409 class_read_only`). Audit `participation.mark_added` (mark, member, value, tag, session). |
| `GET /app/classes/{id}/participation?member_id=&before=` | `{marks, next}`: one student's marks, newest first, 50 a page (`next` is the cursor `<unix µs>_<id>`, or empty). |
| `GET /app/classes/{id}/participation/totals` | `{totals}`: `{member_id, plus, minus}` for each member with a mark. |
| `DELETE /app/classes/{id}/participation/{markId}` | `204`: the toast's undo and the history's delete remove the row. Audit `participation.mark_deleted`. `404` for another class's mark. |

Another professor's class or another org's is `404`; the admin and students `403`; an impersonation reads and is refused writes. **No student route reads the table** (test: the routes refuse a student, and the student's class, classes and attendance answers carry no mark). Exception (M11-T01a, `docs/specs/engagement.md`): when the class has engagement points on and the professor values `participation_plus` or `participation_minus` above 0, the student's own points show that event's count and points (never a tag, note or date).

## Web
On the live roster each name is a button (its accessible name carries the totals): it opens "Participation — <name>" with "+1" and "−1" (bare) and the quick tags as one-tap buttons, an optional comment (sent with the next mark, with the live session even once it closed), and the student's history in the class (value, tag, date, comment; the latest 50) with a delete per mark (one tap, no confirm: a mark is small and the action is audited). A mark closes the dialog (it stays mounted, so the focus goes back to the name) and toasts "+1 pour <name> · <tag>" with "Annuler" (the toast's action, `ui/ToastProvider.tsx`; a toast with an action lasts 15 s), which deletes it; a mark already deleted elsewhere counts as undone. Marks stay left to right in Arabic (`<bdi dir="ltr">`, isolates in the toast). The wording says "point" for a mark and "commentaire" for its note. The row shows the totals ("+2 −1"). The admin audit filter has a "Participation" family. From the student's class details page (no session) the same dialog comes with M1-T20.

## Tests
`internal/participation/participation_test.go` (`TestMarksJourney`: with a session, tag and note; bare; list and totals; undo removes the row, audited; validation, a planned session, a NUL, the database's tag check; `TestStudentsNeverSeeMarks`; `TestMarksAccess`: another org, another professor of the same org and their class (a mark through it, its member), the admin, an impersonation, an archived class); `internal/db/rls_test.go` (`participation_marks` in the cross-tenant harness); `web/src/pages/Participation.test.tsx`.
