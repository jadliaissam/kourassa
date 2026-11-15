-- Announcements (M7-T02a, docs/specs/announcements.md).

-- name: CreateAnnouncement :exec
INSERT INTO announcements (id, org_id, class_id, group_id, author_id, title, body_md, publish_at)
VALUES (@id, @org_id, @class_id, sqlc.narg(group_id), @author_id, @title, @body_md, @publish_at);

-- The professor's list of a class: scheduled and published, not deleted,
-- newest publish_at first; keyset on (publish_at, id).
-- name: ListAnnouncements :many
SELECT a.id, a.group_id, g.kind AS group_kind, g.name AS group_name, a.title, a.body_md, a.publish_at, a.published_at, a.edited_at, a.created_at
FROM announcements a
LEFT JOIN class_groups g ON g.id = a.group_id AND g.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.deleted_at IS NULL
  AND (sqlc.narg(before_id)::uuid IS NULL OR (a.publish_at, a.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY a.publish_at DESC, a.id DESC
LIMIT @lim;

-- One of the class's announcements, not deleted.
-- name: GetAnnouncement :one
SELECT a.id, a.group_id, g.kind AS group_kind, g.name AS group_name, a.title, a.body_md, a.publish_at, a.published_at, a.edited_at, a.created_at
FROM announcements a
LEFT JOIN class_groups g ON g.id = a.group_id AND g.org_id = a.org_id
WHERE a.id = @id AND a.class_id = @class_id AND a.org_id = @org_id AND a.deleted_at IS NULL;

-- The announcement's row, locked for a change (the sweeper's claim waits).
-- name: LockAnnouncement :one
SELECT id, group_id, title, body_md, publish_at, published_at FROM announcements
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND deleted_at IS NULL
FOR UPDATE;

-- name: UpdateAnnouncement :exec
UPDATE announcements SET group_id = sqlc.narg(group_id), title = @title, body_md = @body_md, publish_at = @publish_at,
  edited_at = coalesce(sqlc.narg(edited_at)::timestamptz, edited_at)
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND deleted_at IS NULL;

-- name: DeleteAnnouncement :execrows
UPDATE announcements SET deleted_at = @now::timestamptz
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND deleted_at IS NULL;

-- The publication's claim: published_at is set once, when publish_at has
-- come, never for a deleted one nor in an archived class (the sweeper's
-- look-up and an archive may race). Returns what the notification needs.
-- name: ClaimAnnouncement :one
UPDATE announcements a SET published_at = @now::timestamptz
FROM classes c
WHERE a.id = @id AND a.org_id = @org_id AND a.published_at IS NULL AND a.deleted_at IS NULL AND a.publish_at <= @now
  AND c.id = a.class_id AND c.org_id = @org_id AND c.archived_at IS NULL
RETURNING a.class_id, a.group_id, a.title, a.publish_at, c.title AS class_title;

-- The sweeper's batch of announcements whose time came (SECURITY DEFINER,
-- migration 00087).
-- name: DueAnnouncements :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.class_id::uuid AS class_id
FROM app_due_announcements(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id);

-- The student's list of a class (member: their active membership):
-- published, not deleted, publish_at come, to the whole class or one of
-- the member's groups; newest first, keyset on (publish_at, id).
-- name: MyAnnouncements :many
SELECT a.id, a.group_id, g.kind AS group_kind, g.name AS group_name, a.title, a.body_md, a.publish_at, a.edited_at
FROM announcements a
LEFT JOIN class_groups g ON g.id = a.group_id AND g.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.deleted_at IS NULL
  AND a.published_at IS NOT NULL AND a.publish_at <= @now
  AND (a.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = @member_id AND mg.group_id = a.group_id AND mg.org_id = a.org_id))
  AND (sqlc.narg(before_id)::uuid IS NULL OR (a.publish_at, a.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY a.publish_at DESC, a.id DESC
LIMIT @lim;

-- Whether a group has an announcement not deleted (its deletion is refused).
-- name: GroupHasAnnouncements :one
SELECT EXISTS (SELECT 1 FROM announcements WHERE group_id = @group_id AND class_id = @class_id AND org_id = @org_id AND deleted_at IS NULL);
