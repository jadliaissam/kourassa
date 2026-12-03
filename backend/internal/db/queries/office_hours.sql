-- Office hours (UX12-T02s, docs/specs/calendar.md "Office hours"): a
-- professor's own, in the active org. The calendar reads are in
-- calendar.sql. The classes listed are the owner's, not archived.

-- name: ListOfficeHours :many
SELECT h.id, h.room, h.first_on, h.start_minute, h.end_minute, h.weekly, h.until_on, h.created_at, h.updated_at, x.class_ids
FROM office_hours h
CROSS JOIN LATERAL (
  SELECT coalesce(array_agg(c.id ORDER BY c.title, c.id), '{}')::uuid[] AS class_ids
  FROM office_hour_classes hc
  JOIN classes c ON c.id = hc.class_id AND c.org_id = hc.org_id AND c.owner_id = h.owner_id AND c.archived_at IS NULL
  WHERE hc.office_hour_id = h.id AND hc.org_id = h.org_id
) x
WHERE h.org_id = @org_id AND h.owner_id = @owner_id AND (sqlc.narg(id)::uuid IS NULL OR h.id = sqlc.narg(id)::uuid)
ORDER BY h.first_on, h.start_minute, h.id
LIMIT 500;

-- Serializes one professor's office hour creation (the count bound), until
-- the end of the transaction.
-- name: LockOfficeHoursOfOwner :exec
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: CountOfficeHours :one
SELECT count(*) FROM office_hours WHERE org_id = @org_id AND owner_id = @owner_id;

-- name: CreateOfficeHour :exec
INSERT INTO office_hours (id, org_id, owner_id, room, first_on, start_minute, end_minute, weekly, until_on)
VALUES (@id, @org_id, @owner_id, @room, @first_on, @start_minute, @end_minute, @weekly, sqlc.narg(until_on));

-- name: UpdateOfficeHour :execrows
UPDATE office_hours
SET room = @room, first_on = @first_on, start_minute = @start_minute, end_minute = @end_minute, weekly = @weekly,
    until_on = sqlc.narg(until_on), updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- name: DeleteOfficeHour :execrows
DELETE FROM office_hours WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- name: ClearOfficeHourClasses :exec
DELETE FROM office_hour_classes WHERE office_hour_id = @office_hour_id AND org_id = @org_id;

-- Links the owner's classes among class_ids (not archived, in the org);
-- the caller compares the count with the ids it asked for.
-- name: AddOfficeHourClasses :execrows
INSERT INTO office_hour_classes (office_hour_id, class_id, org_id)
SELECT @office_hour_id, c.id, c.org_id
FROM classes c
WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL AND c.id = ANY (@class_ids::uuid[]);
