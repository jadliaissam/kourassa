-- Course sections and chapters (M2-T02). Owner RLS backs the owner_id filter
-- every query carries.

-- The course's outline: the sections in order, then the chapters in order
-- (the caller groups them under their section).
-- name: ListSections :many
SELECT * FROM course_sections
WHERE course_id = @course_id AND owner_id = @owner_id
ORDER BY depth, position, id
LIMIT 5100; -- MaxSections * (1 + MaxChapters): a full outline

-- name: GetSectionForUpdate :one
SELECT * FROM course_sections WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id FOR UPDATE;

-- The number of siblings (the new one's position), under the course lock.
-- name: CountSiblings :one
SELECT count(*)::integer FROM course_sections
WHERE course_id = @course_id AND owner_id = @owner_id AND parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)::uuid;

-- name: CreateSection :one
INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position)
VALUES (@id, @course_id, @owner_id, sqlc.narg(parent_id), @title, @position)
RETURNING *;

-- name: RenameSection :one
UPDATE course_sections SET title = @title, updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING *;

-- The siblings' ids in their order.
-- name: SiblingIDs :many
SELECT id FROM course_sections
WHERE course_id = @course_id AND owner_id = @owner_id AND parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)::uuid
ORDER BY position, id;

-- Sets each sibling's position to its index in ids (the caller checked ids
-- is exactly the siblings).
-- name: ReorderSections :execrows
UPDATE course_sections s SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE s.id = o.id AND s.course_id = @course_id AND s.owner_id = @owner_id AND s.position <> o.ord - 1;

-- Deletes a section (its chapters cascade) and closes the gap it leaves.
-- name: DeleteSection :one
DELETE FROM course_sections WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING parent_id, position;

-- name: CloseSectionGap :exec
UPDATE course_sections SET position = position - 1
WHERE course_id = @course_id AND owner_id = @owner_id AND parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)::uuid AND position > @position;

-- name: GetSection :one
SELECT * FROM course_sections WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- Import from pasted text (UX6-T06s): creates the sections and chapters
-- ids[k] under parent_ids[k] (the nil uuid: a section) at positions[k]. A
-- chapter's section may be created by the same statement (the foreign keys
-- are checked at its end).
-- name: ImportSections :execrows
INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position)
SELECT m.id, @course_id, @owner_id, NULLIF((@parent_ids::uuid[])[m.k], '00000000-0000-0000-0000-000000000000'::uuid),
       (@titles::text[])[m.k], (@positions::integer[])[m.k]
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS m (id, k);

-- The imported pages: ids[k] is the only item (position 0) of the new
-- section_ids[k].
-- name: ImportPages :execrows
INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, position)
SELECT m.id, @course_id, @owner_id, (@section_ids::uuid[])[m.k], 'page', (@titles::text[])[m.k], (@bodies::text[])[m.k], 0
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS m (id, k);
