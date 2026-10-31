# Groups, members and the Students tab (M1-T03)

Code: `backend/internal/classes/members.go`, migration `00016_class_members.sql`, queries `internal/db/queries/class_members.sql`; realtime `internal/realtime` (`MembershipChanged`); web `web/src/workspace/class-members-api.ts`, `web/src/pages/ClassStudents.tsx`.

## Data
- `class_groups(id, org_id, class_id, kind, name, created_at)`: `kind` is `cours`, `td` or `tp`; name 1–50 characters (trimmed, no control or format characters), unique per class and kind.
- `class_members(id, org_id, class_id, account_id, role, status, professor_note, joined_at, updated_at)`: `role` `student` (TA reserved); `status` `pending`, `active` or `removed`; one row per class and account. The join flow (M1-T05) and the roster import (M1-T08) create them. Removal is a status: a member is never deleted by a request, so attendance and grades keep their member.
- `member_groups(member_id, group_id, class_id, org_id, kind)`, key `(member_id, kind)`: a member is in at most one group of each kind. Composite foreign keys keep the member, the group and the kind in the same class and org; deleting a group drops its rows (the members stay in the class).
- Org RLS on the three tables (`app_enable_org_rls`). `kourassa_app`: groups `SELECT, INSERT, DELETE, UPDATE (name)`; members `SELECT, INSERT, UPDATE (status, professor_note, updated_at)`; member_groups `SELECT, INSERT, DELETE, UPDATE (group_id)`.

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/groups` | `{groups: [{id, kind, name, members}]}` by kind then name; `members` counts active members. |
| `POST /app/classes/{id}/groups` `{kind, name}` | `201 {group}`. |
| `PUT /app/classes/{id}/groups/{groupId}` `{name}` | `200 {group}`; an unchanged name writes nothing. |
| `DELETE /app/classes/{id}/groups/{groupId}` | `204`; its members leave the group, not the class. |
| `GET /app/classes/{id}/members?status=&group=&cursor=&limit=` | `{members: [{id, account_id, display_name, email, status, joined_at, groups}], next}` by name (keyset on Postgres `lower(display_name)`, id; the cursor carries the database's value), 50 per page at most. `status` `active` (default), `pending` or `removed`; `group` a group id or `unassigned`. |
| `POST /app/classes/{id}/members/move` `{member_ids, group_id}` or `{member_ids, kind}` | Up to 500 members in one request and one statement: into `group_id` (leaving their other group of that kind), or out of their `kind` group. All or nothing: an id that is not a live member of the class fails the whole request, checked before the move and again by its row count. `200 {moved}`. |
| `POST /app/classes/{id}/members/{memberId}/remove` | `204`; status `removed`, groups dropped. Removing a removed member changes nothing. |

Errors: `400 invalid_group_kind`, `invalid_group_name`, `invalid_members`, `invalid_group`, `bad_status`, `bad_group`, `bad_cursor`, `bad_limit`; `409 group_exists`, `class_read_only` (writes lock the class like its settings do); `404` for another professor's class, another class's group or member. Admin and students `403`; an impersonation reads and is refused writes.

Audit (org set, target the class): `class.group_created`, `class.group_renamed`, `class.group_deleted`, `class.members_moved` (meta count, group or kind), `class.member_removed` (meta member, account).

## Realtime
- The hub's topics (`classes.Topics`): the account's `user:` topic plus `class:{id}` for each active membership (students) and each own, unarchived class (professors) in the active org.
- A removal emits the stored event `membership.changed` (`{class, status}`) on the member's `user:` topic in the same transaction. A connection that receives it on its own topic recomputes its topics after sending it, so the removed student's socket gets the event, then `subscribed` without the class, and the class's events stop at once, on every instance. M1-T05 emits the same event on join and approval. If the new topics cannot be read (database error), the socket closes for a resync rather than keep the old ones. Accepted: a `class:` event emitted in the milliseconds between the removal's commit and the resubscription can still reach the removed student.

## Web
- Class page, Étudiants tab (`?tab=students`): a groups panel (all students, "Sans groupe", then the groups by kind with their counts; "Nouveau groupe"; "Modifier" renames or deletes after a confirmation) and the member list (checkbox, name and email, group chips, "Retirer" after a confirmation). Selecting members shows a bar with "Déplacer vers TD2" / "Retirer du groupe de TD" and one request for the selection. With no students the tab points to the join code and QR on Aperçu.

## Tests
- `internal/db/rls_test.go`: `class_groups`, `class_members`, `member_groups` in the cross-tenant harness.
- `internal/classes/members_test.go`: groups journey (duplicate, rename, delete keeps members, one group per kind, unassign, audits); bulk move of 50 members in one request with one audit row and none moved when one id is a stranger, pages; access (other org, student, admin through `RunIDOR`; another class's group or member; impersonation read-only); live removal over the WebSocket (`TestRemovalRevokesTopicLive`).
- `web/src/pages/ClassStudents.test.tsx`.
