# Audit coverage (M3-T19d)

The checklist ROADMAP §2.9 rule 7 asks for: each sensitive category, the actions that record it, and the test that asserts them. Rows are written by `internal/audit` (`Org`, `Platform`, `System`, `OrgSystem`), by `auth` (sign-in, sessions, impersonation) and by `app_purge_student` (`student.deleted`). Meta holds ids, numbers and codes only: never a name, a grade, a reason or a note. The admin reads them at `/admin/audit` (`docs/specs/professors.md`), filtered by org, actor, date and family.

Reviewed on 2026-11-13 against every write route (131 `POST`/`PUT`/`DELETE` registrations outside the tests) and every background task that changes data.

## The §2.9 list

| Category | Actions | Tests |
|---|---|---|
| Invites | `invite.created`, `invite.resent`, `invite.revoked`, `invite.accepted` | `internal/invites/invites_test.go` |
| Role and membership changes | `student.signed_up` (a membership through the public signup; the student's org), `class.join_requested`, `class.joined`, `class.join_approved`, `class.join_rejected`, `class.member_removed`, `class.members_moved`, `class.identity_review_approved`/`_rejected`, `class.roster_imported`, `class.roster_matched`, `professor.deactivated`/`reactivated`, `org.archived`/`unarchived`, `class.archived`/`unarchived` | `internal/auth/students_test.go`, `internal/classes/join_test.go`, `members_test.go`, `internal/roster/match_test.go`, `roster_test.go`, `internal/professors/professors_test.go`, `internal/classes/classes_test.go` |
| Grade overrides (and grades) | `gradebook.override_set`, `gradebook.override_removed`, `gradebook.grade_set`, `gradebook.grade_cleared`, `gradebook.column_*` | `internal/grading/gradebook_write_test.go` |
| Publishes | `gradebook.published`, `gradebook.unpublished`, `gradebook.auto_published` (no actor), `quiz.publish`, `quiz.unpublish`, `quiz.close` (also by the sweeper for an inactive owner, no actor), `class.material_release` (the professor's choice, scheduled or now), `class.material_released` (a scheduled release when it happens, no actor) | `internal/grading/publish_test.go`, `internal/quizzes/quizzes_test.go`, `internal/attempts/inactive_owner_test.go`, `internal/materials/materials_test.go` |
| Exports | `attendance.exported`, `student.data_exported`, `gradebook.exported` | `internal/attendance/stats_test.go`, `export_data_test.go`, `internal/grading/export_test.go` |
| Impersonation | `impersonation.started`, `impersonation.stopped` (also when ended by a deactivation) | `internal/server/impersonation_test.go`, `internal/server/impersonation_end_test.go` |
| Deletions | `student.deletion_requested`, `student.deletion_cancelled`, `student.deleted` (no actor), `class.purge_notice`, `class.purged` (no actor), `file.removed` (no actor), `course.file_removed`, `course.upload_abandoned`, `quiz.deleted`, `quiz.item_removed`, `attendance.session_deleted`, `timetable.slot_deleted`, `class.grade_category_deleted`, `class.group_deleted`, `participation.mark_deleted`, `course.item_deleted`, `course.section_deleted`, `course.question_deleted`/`retired`, `academic_year.deleted`, `semester.deleted`, `org.logo_removed`, `student.photo_removed`, `student.institutional_email_removed` | `internal/attendance/deletion_test.go` (requested, cancelled, deleted), `purge_test.go`, `internal/files/cleanup_test.go`, `course_files_test.go`, `internal/quizzes/quizzes_test.go` (deleted, item_removed), `internal/attendance/attendance_test.go`, `internal/attendance/timetable_test.go` (slot_deleted), `internal/academic/academic_test.go` (semester), `internal/courses/courses_test.go`, `internal/participation/participation_test.go`, `internal/profiles/profiles_test.go`, `internal/files/files_test.go` (logo) |
| Attendance corrections | `attendance.record_corrected`, `attendance.marked_present`, `attendance.justification_approved`/`_rejected` | `internal/attendance/corrections_test.go`, `internal/attendance/roster_test.go`, `internal/attendance/justifications_test.go` (approved, rejected) |
| Chat moderation (M8-T04a) | `chat.message_deleted` (the owner deletes another's message; meta class, channel, sender, never the body), `chat.member_muted`/`chat.member_unmuted` (meta member), `chat.report_handled` (meta report); `class.chat_settings_changed` (the switches) | `internal/chat/moderation_test.go`, `internal/chat/chat_test.go` |

Also audited: sign-in and passwords (`auth.*`, failures included), sessions revoked, profile and identity changes (`student.*`), class, course, quiz and gradebook settings, a class's weekly timetable (`timetable.slot_created`, `timetable.slot_updated`: ids, field names and session counts, never the room; `internal/attendance/timetable_test.go`, `docs/specs/attendance.md`), extensions (`quiz.extension_set`, `lab.extension_granted`/`_removed`, `assignment.extension_granted`/`_removed`), the professor's rubric library (`rubric.created` (`{}`, a duplicate `{copied_from}`), `rubric.updated` (`{rev}`), `rubric.deleted`; `internal/rubrics/rubrics_test.go`, `docs/specs/rubrics.md`), rubrics attached to an assignment or a question (`assignment.rubric_attached` (`{rubric}`, a replace `{rubric, previous}`), `assignment.rubric_detached` (`{rubric}`), `question.rubric_attached` / `question.rubric_detached` (the same plus `{course}`); `internal/assignments/rubric_test.go`, `internal/attempts/rubric_test.go`, `docs/specs/rubrics.md`), whether an assignment's students see their rubric's detail (`assignment.show_rubric_set`, `{show_rubric}`; `internal/assignments/feedback_test.go`), an assignment's grade and feedback (`assignment.graded`, `{member}`: never the points, the comment or the scores; `internal/assignments/grade_test.go`, `docs/specs/rubrics.md`), a class's absence alert limit (`class.absence_limit_set`, `{from, to}`, numbers or null for off; `internal/attendance/absence_test.go`, `docs/specs/attendance.md` "Absence alerts (M7-T07)"), feedback handling, org settings and logo.

## Added by this review
- `class.member_note_set`, `class.member_note_cleared`: the professor's private note about a student is free text about them (`PUT /app/classes/{id}/members/{memberId}/note`); meta `{member}`, never the text (`internal/classes/details_test.go`).
- Test assertions for actions written but not asserted: `class.material_release`, `class.joined`, `attendance.justification_rejected`, `quiz.item_removed`, `semester.deleted`.
- `class.material_released`: a scheduled release is audited when it happens (the professor's scheduling already was).
- Written in their org, so the admin's org filter finds them (they had no org): `gradebook.auto_published`, `student.deletion_cancelled`, `student.signed_up`.
- The admin's family filter gains `quiz.`, `student.` and `file.` (it could not select them); later `timetable.` ("Emploi du temps", M7-T06b).

## Not audited, on purpose
- A student's own work and presence: check-in, attempt start, autosave and submit, item progress, justification submit; and the absent records written when a session closes at its end (records, not corrections). Each is a record in its own table with its time, which is the trace; auditing them would multiply rows without adding who-did-what.
- Marking one's own notifications read (`docs/specs/notifications.md`).
- Preferences, the active org switch, and drafts (a roster import's preview or discard: the commit is audited).
- Reads. A professor opening a student's justification file (health data) or a profile is not audited; the files are readable only by their uploader and the class's owner (`docs/specs/files.md`). An admin reads student data only through impersonation, which is audited.

## Accepted
- `participation.mark_added`/`_deleted` carry the mark's value (+1 or −1) and its tag code, not its note (`docs/specs/participation.md`).

## Rule for later tasks
A new write route that changes another person's data, a grade, a membership or a publication adds its action here and asserts it in a test.
