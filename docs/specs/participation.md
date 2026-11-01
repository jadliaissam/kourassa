# Participation marks (M1-T16)

Code: `backend/internal/participation`, migration `00025_participation.sql`, queries `internal/db/queries/participation.sql`; web `web/src/workspace/participation-api.ts`, `web/src/pages/ParticipationModal.tsx` (opened from the live roster, `LiveRosterPage.tsx`).

## Data
`participation_marks(id, org_id, class_id, member_id, session_id?, value, tag?, note?, created_by, created_at)`: `value` +1 or −1; `tag` one of the quick tags (`answer`, `question`, `help`, `board` for a +1; `chatter`, `phone`, `unprepared`, `disruption` for a −1); `note` 1–200 characters. Composite FKs keep the member and the session (when set) in the same class and org. Org RLS; `kourassa_app` has `SELECT, INSERT, DELETE` (a mark never changes).

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `POST /app/classes/{id}/participation` `{member_id, value, tag?, note?, session_id?}` | `201 {mark}`. The member is an active student of the class (`400 invalid_member`); the tag is one of the value's (`invalid_tag`); the note is trimmed, an empty one dropped, at most 200 characters (`invalid_note`); the session, when given, is one of the class's (`invalid_session`); `invalid_value`. The class's read-only predicate applies (`409 class_read_only`). Audit `participation.mark_added` (mark, member, value, tag, session). |
| `GET /app/classes/{id}/participation?member_id=&before=` | `{marks, next}`: one student's marks, newest first, 50 a page (`next` is the cursor `<unix µs>_<id>`, or empty). |
| `GET /app/classes/{id}/participation/totals` | `{totals}`: `{member_id, plus, minus}` for each member with a mark. |
| `DELETE /app/classes/{id}/participation/{markId}` | `204`: the toast's undo and the history's delete remove the row. Audit `participation.mark_deleted`. `404` for another class's mark. |

Another professor's class or another org's is `404`; the admin and students `403`; an impersonation reads and is refused writes. **No student route reads the table** (test: the routes refuse a student, and the student's class, classes and attendance answers carry no mark).

## Web
On the live roster each name is a button: it opens "Participation — <name>" with "+1" and "−1" (bare) and the quick tags as one-tap buttons, an optional note (sent with the next mark), and the student's history in the class (value, tag, date, note) with a delete per mark. A mark closes the dialog and toasts "+1 pour <name> · <tag>" with "Annuler" (the toast's action, `ui/ToastProvider.tsx`), which deletes it. The row shows the totals ("+2 −1"). The admin audit filter has a "Participation" family. From the student's class details page (no session) the same dialog comes with M1-T20.

## Tests
`internal/participation/participation_test.go` (`TestMarksJourney`: with a session, tag and note; bare; list and totals; undo removes the row, audited; validation; `TestStudentsNeverSeeMarks`; `TestMarksAccess`: another org, the admin, an impersonation, an archived class); `internal/db/rls_test.go` (`participation_marks` in the cross-tenant harness); `web/src/pages/Participation.test.tsx`.
