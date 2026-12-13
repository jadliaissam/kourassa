-- Course items (M2-T03). Owner RLS backs the owner_id filter every query
-- carries.

-- A section's items in order, without the page bodies; a file item with its
-- file's name, type and size.
-- name: ListItems :many
SELECT i.id, i.section_id, i.kind, i.title, i.url, i.file_id, i.position, i.updated_at,
       f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM course_items i
LEFT JOIN files f ON f.id = i.file_id AND f.org_id IS NULL AND f.owner_id = i.owner_id
WHERE i.section_id = @section_id AND i.course_id = @course_id AND i.owner_id = @owner_id
ORDER BY i.position, i.id
LIMIT 200;

-- The number of items per section of a course (the outline's counts).
-- name: CountItemsBySection :many
SELECT section_id, count(*)::integer AS items FROM course_items
WHERE course_id = @course_id AND owner_id = @owner_id
GROUP BY section_id;

-- name: GetItem :one
SELECT * FROM course_items WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- name: GetItemForUpdate :one
SELECT * FROM course_items WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id FOR UPDATE;

-- name: CountSectionItems :one
SELECT count(*)::integer FROM course_items WHERE section_id = @section_id AND course_id = @course_id AND owner_id = @owner_id;

-- name: CreateItem :one
INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, url, file_id, position)
VALUES (@id, @course_id, @owner_id, @section_id, @kind, @title, @body_md, sqlc.narg(url), sqlc.narg(file_id), @position)
RETURNING *;

-- name: UpdateItem :one
UPDATE course_items SET title = @title, body_md = @body_md, url = sqlc.narg(url), updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING *;

-- name: SectionItemIDs :many
SELECT id FROM course_items WHERE section_id = @section_id AND course_id = @course_id AND owner_id = @owner_id ORDER BY position, id;

-- name: ReorderItems :execrows
UPDATE course_items i SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE i.id = o.id AND i.course_id = @course_id AND i.owner_id = @owner_id AND i.position <> o.ord - 1;

-- name: DeleteItem :one
DELETE FROM course_items WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING section_id, position;

-- name: CloseItemGap :exec
UPDATE course_items SET position = position - 1
WHERE section_id = @section_id AND course_id = @course_id AND owner_id = @owner_id AND position > @position;

-- Moves an item to the end of another section of its course (MCP-T09):
-- the caller closes the gap it leaves and places it.
-- name: MoveItem :one
UPDATE course_items SET section_id = @section_id, position = @position, updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING *;
