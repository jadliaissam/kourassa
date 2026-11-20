-- Copying sections between a professor's courses (M2-T09). Both courses are
-- the caller's (owner RLS backs the owner_id filter every query carries),
-- and the caller holds both courses' row locks. Since M10-T04b the source
-- may also be a course shared with the caller (copy or edit): its queries
-- filter by the source's owner (the collaborator policies back it), the
-- copies are the caller's (owner_id), and the caller holds the target's
-- lock only.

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
JOIN course_sections s ON s.id = m.src AND s.course_id = @source_id AND s.owner_id = @source_owner_id;

-- Creates the copies of the source items: dst[k] copies item src[k] into
-- section[k] at pos[k] (kind, title, body, URL, file). A copy from a shared
-- course maps the source's files to the caller's (file_src[j] ->
-- file_dst[j]): a file item's file and the pages' images; empty arrays keep
-- them (the same owner's files).
-- name: CopyItems :execrows
INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, url, file_id, position)
SELECT (@dst::uuid[])[m.k], @target_id, @owner_id, (@section::uuid[])[m.k], i.kind, i.title,
       CASE WHEN cardinality(@file_src::uuid[]) = 0 THEN i.body_md ELSE app_rewrite_file_refs(i.body_md, @file_src::uuid[], @file_dst::uuid[]) END,
       i.url, coalesce((@file_dst::uuid[])[array_position(@file_src::uuid[], i.file_id)], i.file_id), (@pos::integer[])[m.k]
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN course_items i ON i.id = m.src AND i.course_id = @source_id AND i.owner_id = @source_owner_id;

-- Files of a copy from a shared course (M10-T04b, migration 00111): the
-- caller gets their own files row for each source file, naming the same
-- object (docs/specs/files.md).

-- The source's files by id (its owner's, uploaded), with their objects.
-- name: SourceFileObjects :many
SELECT id, object_key FROM files
WHERE id = ANY(@ids::uuid[]) AND org_id IS NULL AND owner_id = @owner_id AND purpose = 'course_file' AND uploaded_at IS NOT NULL
ORDER BY id;

-- Transaction locks on the objects, in key order: the delete job takes the
-- same lock before it checks that no row names the object any more, so a
-- copy that adds a row for it after this lock either sees the source row
-- (and the job then sees the copy's) or sees it gone.
-- name: LockFileObjects :exec
SELECT pg_advisory_xact_lock(x.h) FROM (
  SELECT DISTINCT hashtextextended('files.object:' || k, 0) AS h FROM unnest(@keys::text[]) AS k
) x ORDER BY x.h;

-- Whether a files row still names the object (any owner): the delete job's
-- check (SECURITY DEFINER, migration 00111).
-- name: FileObjectInUse :one
-- scope-exempt: a definer answering yes or no about one object key
SELECT app_file_object_in_use(@key::text)::boolean AS used;

-- The caller's rows for the source files src[k] (new ids dst[k]): the same
-- object, name, type, size and checksum, uploaded. A row the caller already
-- holds for the object (an earlier copy) is kept, not doubled.
-- name: AdoptSourceFiles :exec
INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, sha256, uploaded_at)
SELECT (@dst::uuid[])[m.k], 'professor', NULL, @owner_id, 'course_file', f.object_key, f.name, f.mime, f.size, f.sha256, now()
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN files f ON f.id = m.src AND f.org_id IS NULL AND f.owner_id = @source_owner_id AND f.purpose = 'course_file' AND f.uploaded_at IS NOT NULL
ON CONFLICT (object_key, owner_id) DO NOTHING;

-- The caller's rows for those objects, locked in id order (as the release
-- takes them).
-- name: OwnFilesByObject :many
SELECT id, object_key FROM files
WHERE object_key = ANY(@keys::text[]) AND org_id IS NULL AND owner_id = @owner_id AND purpose = 'course_file' AND uploaded_at IS NOT NULL
ORDER BY id
FOR NO KEY UPDATE;

-- Copying bank questions into one of the caller's courses (M10-T04b): from
-- another of their courses or one shared with them (copy, edit).

-- The picked questions of the source, in creation order, with their origin
-- (the question a copy was first made from) and their size.
-- name: CopySourceQuestions :many
SELECT id, (retired_at IS NOT NULL)::boolean AS retired, coalesce(copied_from, id)::uuid AS origin,
       (octet_length(prompt_md) + octet_length(data::text) + octet_length(answer_key::text))::integer AS bytes
FROM questions
WHERE id = ANY(@ids::uuid[]) AND course_id = @course_id AND owner_id = @owner_id
ORDER BY id;

-- The origins among these that the target bank already holds (the origin
-- itself, or a copy of it), retired ones included.
-- name: TargetQuestionOrigins :many
SELECT DISTINCT coalesce(copied_from, id)::uuid AS origin FROM questions
WHERE course_id = @course_id AND owner_id = @owner_id AND coalesce(copied_from, id) = ANY(@origins::uuid[]);

-- Copies source questions into the target bank: dst[k] copies src[k] (kind,
-- prompt, data, key, points, tags), copied_from its origin. The prompts'
-- images map to the caller's files (file_src -> file_dst; empty: kept). A
-- rubric's snapshot is kept only between the caller's own courses
-- (keep_rubric); a share never carries the owner's rubric.
-- name: CopyBankQuestions :execrows
INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags, copied_from, rubric)
SELECT (@dst::uuid[])[m.k], @target_id, @owner_id, q.kind,
       CASE WHEN cardinality(@file_src::uuid[]) = 0 THEN q.prompt_md ELSE app_rewrite_file_refs(q.prompt_md, @file_src::uuid[], @file_dst::uuid[]) END,
       q.data, q.answer_key, q.default_points, q.tags, coalesce(q.copied_from, q.id),
       CASE WHEN @keep_rubric::boolean THEN q.rubric END
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN questions q ON q.id = m.src AND q.course_id = @source_id AND q.owner_id = @source_owner_id AND q.retired_at IS NULL;

-- After a copy's inserts (M10-T04b): the copied texts' images
-- (/app/files/{id}) that name a file of the source course the target does not
-- link, counted over the rows just inserted (ids). The file mapping is read
-- before the inserts and a copy from a shared course holds no lock on the
-- source, so a page or prompt edited in between can show a source file the
-- copy did not map: the caller refuses (409) rather than keep a link the
-- copier's students cannot open. A reference that is no file of the source
-- course (already broken there) is not counted. Between the caller's own
-- courses the source is locked and its files are linked to the target, so
-- this counts none.
-- name: CopiedItemsUnmappedFiles :one
SELECT count(*)::integer FROM (
  SELECT DISTINCT m[1]::uuid AS id FROM course_items i,
    regexp_matches(i.body_md, '/app/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})', 'g') AS m
  WHERE i.id = ANY(@ids::uuid[]) AND i.course_id = @target_id AND i.owner_id = @owner_id AND i.kind = 'page'
) u
WHERE EXISTS (SELECT 1 FROM course_files s WHERE s.course_id = @source_id AND s.owner_id = @source_owner_id AND s.file_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM course_files t WHERE t.course_id = @target_id AND t.owner_id = @owner_id AND t.file_id = u.id);

-- CopiedItemsUnmappedFiles for the copied questions' prompts.
-- name: CopiedQuestionsUnmappedFiles :one
SELECT count(*)::integer FROM (
  SELECT DISTINCT m[1]::uuid AS id FROM questions q,
    regexp_matches(q.prompt_md, '/app/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})', 'g') AS m
  WHERE q.id = ANY(@ids::uuid[]) AND q.course_id = @target_id AND q.owner_id = @owner_id
) u
WHERE EXISTS (SELECT 1 FROM course_files s WHERE s.course_id = @source_id AND s.owner_id = @source_owner_id AND s.file_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM course_files t WHERE t.course_id = @target_id AND t.owner_id = @owner_id AND t.file_id = u.id);
