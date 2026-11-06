-- Copying sections between a professor's courses (M2-T09). Both courses are
-- the caller's (owner RLS backs the owner_id filter every query carries),
-- and the caller holds both courses' row locks.

-- The items of the copied sections and chapters, in their order, with the
-- size of each page's body (the caller asks for one more than its cap, to
-- refuse a copy too large, and caps the bytes it copies).
-- name: CopySourceItems :many
SELECT id, section_id, octet_length(body_md)::integer AS bytes FROM course_items
WHERE course_id = @course_id AND owner_id = @owner_id AND section_id = ANY(@sections::uuid[])
ORDER BY section_id, position, id
LIMIT @lim;

-- The source course's files the copied items use: a file item's file, or an
-- image a page shows (/app/files/{id}). The candidates come from the copied
-- items alone (one pass over their text), then must be the source's files.
-- name: CopySourceFiles :many
WITH used AS (
  SELECT i.file_id AS id FROM course_items i
  WHERE i.course_id = @course_id AND i.owner_id = @owner_id AND i.section_id = ANY(@sections::uuid[]) AND i.file_id IS NOT NULL
  UNION
  SELECT m[1]::uuid FROM course_items i,
    regexp_matches(i.body_md, '/app/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})', 'g') AS m
  WHERE i.course_id = @course_id AND i.owner_id = @owner_id AND i.section_id = ANY(@sections::uuid[]) AND i.kind = 'page'
)
SELECT cf.file_id FROM course_files cf JOIN used u ON u.id = cf.file_id
WHERE cf.course_id = @course_id AND cf.owner_id = @owner_id
ORDER BY cf.file_id;

-- Locks the files in id order before their counts change, as the release
-- does (UnusedCourseFiles is in id order): no two transactions wait on each
-- other's files.
-- name: LockProfessorFiles :many
SELECT id FROM files
WHERE id = ANY(@ids::uuid[]) AND org_id IS NULL AND owner_id = @owner_id
ORDER BY id
FOR NO KEY UPDATE;

-- Links the files to the target course; the rows back are the new links
-- (a file the target already uses is not counted twice).
-- name: LinkCourseFiles :many
INSERT INTO course_files (course_id, owner_id, file_id)
SELECT @course_id, @owner_id, f FROM unnest(@ids::uuid[]) AS f
ON CONFLICT (course_id, file_id) DO NOTHING
RETURNING file_id;

-- One more course uses each file (the new links).
-- name: AddProfessorFileRefs :execrows
UPDATE files SET ref_count = ref_count + 1
WHERE id = ANY(@ids::uuid[]) AND org_id IS NULL AND owner_id = @owner_id AND uploaded_at IS NOT NULL;

-- Creates the copies of the source sections: dst[k] copies src[k]'s title at
-- pos[k], under parent[k] (the nil UUID: a section). Chapters may name a
-- parent created by the same statement (the checks run at its end).
-- name: CopySections :execrows
INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position)
SELECT (@dst::uuid[])[m.k], @target_id, @owner_id, NULLIF((@parent::uuid[])[m.k], '00000000-0000-0000-0000-000000000000'::uuid),
       s.title, (@pos::integer[])[m.k]
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN course_sections s ON s.id = m.src AND s.course_id = @source_id AND s.owner_id = @owner_id;

-- Creates the copies of the source items: dst[k] copies item src[k] into
-- section[k] at pos[k] (kind, title, body, URL, file).
-- name: CopyItems :execrows
INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, url, file_id, position)
SELECT (@dst::uuid[])[m.k], @target_id, @owner_id, (@section::uuid[])[m.k], i.kind, i.title, i.body_md, i.url, i.file_id, (@pos::integer[])[m.k]
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN course_items i ON i.id = m.src AND i.course_id = @source_id AND i.owner_id = @owner_id;
