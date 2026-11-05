# Groups, members, the Students tab (M1-T03) and the join flow (M1-T05)

Code: `backend/internal/classes/members.go` and `join.go`, migrations `00016_class_members.sql` and `00022_join_flow.sql`, queries `internal/db/queries/class_members.sql` and `join.sql`; realtime `internal/realtime` (`MembershipChanged`); web `web/src/workspace/class-members-api.ts`, `web/src/pages/ClassStudents.tsx`.

## Data
- `class_groups(id, org_id, class_id, kind, name, created_at)`: `kind` is `cours`, `td` or `tp`; name 1–50 characters (trimmed, no control or format characters), unique per class and kind.
- `class_members(id, org_id, class_id, account_id, role, status, professor_note, joined_at, updated_at)`: `role` `student` (TA reserved); `status` `pending`, `active`, `removed` or `rejected` (M1-T05); one row per class and account. The join flow (M1-T05) and the roster import (M1-T08) create them. Removal is a status: a member is never deleted by a request, so attendance and grades keep their member.
- `member_groups(member_id, group_id, class_id, org_id, kind)`, key `(member_id, kind)`: a member is in at most one group of each kind. Composite foreign keys keep the member, the group and the kind in the same class and org; deleting a group drops its rows (the members stay in the class).
- Org RLS on the three tables (`app_enable_org_rls`). `kourassa_app`: groups `SELECT, INSERT, DELETE, UPDATE (name)`; members `SELECT, INSERT, UPDATE (status, professor_note, updated_at, joined_at)`, and restrictive policies so a student's scope inserts and updates only its own membership; member_groups `SELECT, INSERT, DELETE, UPDATE (group_id)`.

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/groups` | `{groups: [{id, kind, name, members}]}` by kind then name; `members` counts active members. |
| `POST /app/classes/{id}/groups` `{kind, name}` | `201 {group}`. |
| `PUT /app/classes/{id}/groups/{groupId}` `{name}` | `200 {group}`; an unchanged name writes nothing. |
| `DELETE /app/classes/{id}/groups/{groupId}` | `204`; its members leave the group, not the class. |
| `GET /app/classes/{id}/members?status=&group=&cursor=&limit=` | `{members: [{id, account_id, display_name, email, status, joined_at, groups}], next}` by name (keyset on Postgres `lower(display_name)`, id; the cursor carries the database's value), 50 per page at most. `status` `active` (default), `pending` or `removed`; `group` a group id or `unassigned`. |
| `POST /app/classes/{id}/members/move` `{member_ids, group_id}` or `{member_ids, kind}` | Up to 500 members in one request and one statement: into `group_id` (leaving their other group of that kind), or out of their `kind` group. All or nothing: an id that is not a live member of the class fails the whole request, checked before the move and again by its row count. `200 {moved}`. |
| `POST /app/classes/{id}/members/{memberId}/remove` | `204`; status `removed`, groups dropped, roster claim released (M1-T09). Removing a removed member changes nothing. |

Errors: `400 invalid_group_kind`, `invalid_group_name`, `invalid_members`, `invalid_group`, `bad_status`, `bad_group`, `bad_cursor`, `bad_limit`; `409 group_exists`, `class_read_only` (writes lock the class like its settings do); `404` for another professor's class, another class's group or member. Admin and students `403`; an impersonation reads and is refused writes.

Audit (org set, target the class): `class.group_created`, `class.group_renamed`, `class.group_deleted`, `class.members_moved` (meta count, group or kind), `class.member_removed` (meta member, account).

## Realtime
- The hub's topics (`classes.Topics`): the account's `user:` topic plus `class:{id}` for each active membership (students) and each own, unarchived class (professors) in the active org.
- A removal emits the stored event `membership.changed` (`{class, status}`) on the member's `user:` topic in the same transaction. A connection that receives it on its own topic recomputes its topics after sending it, so the removed student's socket gets the event, then `subscribed` without the class, and the class's events stop at once, on every instance. M1-T05 emits the same event on join and approval. If the new topics cannot be read (database error), the socket closes for a resync rather than keep the old ones. Accepted: a `class:` event emitted in the milliseconds between the removal's commit and the resubscription can still reach the removed student.

## Join flow (M1-T05)
A student joins with the class's code, from the join link `/join?code=<CODE>` (the join QR, Round 82) or typed in.

| Route | Behaviour |
|---|---|
| `POST /app/join` `{code}` (Student, verified address) | `200 {class: {member_id, class_id, title, professor_name, status, joined_at, groups}}` (`groups` empty here): a new request is `pending`, or `active` when the class approves automatically (`join_auto_approve`). An active or pending member gets their membership back unchanged, except a pending one once the class approves automatically (it becomes active); a rejected one asks again (pending, new date). The class row is locked first and the membership read in the next statement, so two joins at once give one row. Errors: `403 email_not_verified`; `404 invalid_code` (unknown code, an old code after a regeneration, or joining turned off).; `409 other_org` (a class of another org: an account there is needed), `class_read_only` (archived class or org, owner deactivated), `member_removed` (a removed student may not come back). No rate limit: the code space (32^8) makes probing impractical. |
| `GET /app/me/classes` (Student) | `{classes: [...]}`: the student's pending and active classes in the active org, newest first, 200 at most; each with `groups: [{id, kind, name}]` (M1-T06). |
| `GET /app/me/classes/{id}` (Student) | `{class}` (with `read_only`, M1-T22): one of them, for the student's class page (M1-T06); `404 not_found` for a class that is not theirs (rejected, removed, unknown, malformed id). |
| `POST /app/classes/{id}/members/approve` and `/reject` `{member_ids}` (Professor, owner) | Up to 500 ids in one transaction; only the class's pending requests change (others are left alone). `200 {decided}`. Each decided student gets an email (`join_approved` / `join_rejected`, fr/ar, link to `/home`). |

Audit (org set, target the class): `class.join_requested` or `class.joined` (auto-approve; meta member), `class.join_approved`, `class.join_rejected` (one row per decision; meta count, members, accounts).

Realtime (stored events, in the same transaction): `join.requested` (`{class}`) on the owner's `user:` topic; `membership.changed` (`{class, status}`) on the student's `user:` topic on every join and on each decision, so the student's other tabs update and an approved student subscribes to `class:{id}` at once.

Web: `/join` shows the class and professor and a "Rejoindre" button for a signed-in student (signup or login otherwise, `returnTo` kept), then the result (pending or joined). The student's home lists their classes with "En attente" / "Inscrit", updated live. The professor's queue sits on the class's Aperçu tab (`JoinQueue`, hidden when empty): the pending requests with select all, "Accepter" and "Refuser"; `join.requested` refetches it.

## Web
- Class page, Étudiants tab (`?tab=students`): a groups panel (all students, "Sans groupe", then the groups by kind with their counts; "Nouveau groupe"; "Modifier" renames or deletes after a confirmation) and the member list (checkbox, name and email, group chips, "Retirer" after a confirmation). Selecting members shows a bar with "Déplacer vers TD2" / "Retirer du groupe de TD" and one request for the selection. With no students the tab points to the join code and QR on Aperçu.

## Tests
- `internal/db/rls_test.go`: `class_groups`, `class_members`, `member_groups` in the cross-tenant harness.
- `internal/classes/members_test.go`: groups journey (duplicate, rename, delete keeps members, one group per kind, unassign, audits); bulk move of 50 members in one request with one audit row and none moved when one id is a stranger, pages; access (other org, student, admin through `RunIDOR`; another class's group or member; impersonation read-only); live removal over the WebSocket (`TestRemovalRevokesTopicLive`).
- `internal/classes/join_test.go`: join journey (unverified refused, pending, idempotent repeat, approve and reject in bulk, ask again after a rejection, emails, audits, events), refusals (auto-approve, regenerated code, joining off, other org, read-only, removed); edges (`TestJoinEdges`: two joins at once, decisions leave other classes' and active members alone, the RLS update policy, a rejected request cannot be moved, auto-approve promotes a pending request, archived org); approval subscribes the student's socket live (`TestApprovalSubscribesLive`); the student's classes with groups and the class page route (`TestMyClassPage`).
- `web/src/pages/ClassStudents.test.tsx`, `JoinQueue.test.tsx`, `StudentPages.test.tsx`.
- e2e `students.spec.ts`: signup from the join link → join → the professor approves → the student's home shows "Inscrit" without a reload.

## The professor's page for one student (M1-T20)
Code: `internal/classes/details.go`, migration `00028_member_notes.sql`, queries `internal/db/queries/member_details.sql`; web `StudentDetailsPage.tsx` at `/workspace/$orgId/classes/$classId/students/$memberId` (a student's name on the Students tab links there), `workspace/member-details-api.ts`.
- **`GET /app/classes/{id}/members/{memberId}`** (Professor, owner; a read): `{member, attendance, participation, note}`. `member`: name, email, status, join date (not the phone: the spec does not list it and the student is not told professors see it), institutional ID (and whether confirmed), the **verified** institutional email only, whether a roster entry is matched (claimed), the groups. `attendance`: every record in the class (500 at most, newest first: session, date, group, status, source, check-in time, correction reason), the rate over closed sessions (as M1-T19: excused left out), and per group (by id) over that group's closed sessions and the whole class's, as M1-T19; both counted in SQL, not capped like the history. `participation`: `{plus, minus, net}` (the history: `GET .../participation?member_id=`, M1-T16). `note`: the private note or null. `404` for a member of another class.
- **`PUT /app/classes/{id}/members/{memberId}/note` `{body}`** (Professor, owner; an impersonation is refused): the private note, trimmed, at most 2000 characters (`400 invalid_note`); an empty body deletes it. `200 {note}`. Not audited (a professor's own remark, not a sensitive action in ROADMAP 2.9's list).
- `member_notes(member_id, org_id, class_id, body, updated_by, updated_at)`: one per member (deleted with the member), org RLS, composite FK to `class_members`.
- **Never to the student:** no student route reads `member_notes` or `participation_marks` (test: the student's classes and class answers carry neither; the routes refuse a student).
- **Web:** identity (ID and its confirmation, institutional email, phone, groups, roster match, join date), participation (net, +/−, the latest 5 marks on the page; "Points et historique" opens M1-T16's dialog without a session, with the full history and delete; only for an active member; a mark or an undo refreshes the totals), the private note ("visible to you only"), Grades ("Bientôt disponible", M3), attendance (overall and per-group rates, the history with correction reasons). Justifications come with M1-T21.
- Tests: `internal/classes/details_test.go` (`TestMemberDetails`: identity, rates with two groups named alike, the note, never to the student, access incl. another professor of the org), `internal/db/rls_test.go` (`member_notes`), `web/src/pages/StudentDetails.test.tsx`.
