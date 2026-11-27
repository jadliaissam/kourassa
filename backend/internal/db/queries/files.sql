-- Files (RLS: org_isolation, owner_isolation, admin_read). Org files carry
-- org_id; professor files have org_id NULL and are scoped by owner_id.

-- name: CreateFile :one
INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
VALUES (@id, @owner_kind, sqlc.narg(org_id), @owner_id, @purpose, @object_key, @name, @mime, @size)
RETURNING *;

-- GetFile loads a file by id for the download route, which then calls
-- authz.Authorize with the row's own org or owner.
-- name: GetFile :one
-- scope-exempt: access is decided by authz.Authorize on the row's org_id/owner_id; RLS backs it
SELECT * FROM files WHERE id = @id;

-- name: GetOrgFile :one
SELECT * FROM files WHERE id = @id AND org_id = @org_id;

-- MarkFileUploaded records that the object was found in the bucket with the
-- signed size and type (the first time only). Never for a chat_attachment:
-- there uploaded_at means "sent" and only TakeChatFile (chat.sql) sets it
-- (M8-T03a).
-- name: MarkFileUploaded :exec
UPDATE files SET uploaded_at = coalesce(uploaded_at, now())
WHERE id = @id AND org_id = @org_id;

-- AddOrgFileRef moves the reference count of an uploaded org file by delta
-- (+1 or -1); it never goes below zero (CHECK).
-- name: AddOrgFileRef :execrows
UPDATE files SET ref_count = ref_count + @delta::integer
WHERE id = @id AND org_id = @org_id AND uploaded_at IS NOT NULL;

-- Usage counts uploaded files only: a signed upload that never arrived
-- takes no space.
-- name: OrgUsage :many
SELECT org_id::uuid AS org_id, count(*) AS files, sum(size)::bigint AS bytes
FROM files
WHERE org_id IS NOT NULL AND uploaded_at IS NOT NULL
GROUP BY org_id
ORDER BY bytes DESC, org_id
LIMIT 1000;

-- name: ProfessorUsage :many
SELECT owner_id AS account_id, count(*) AS files, sum(size)::bigint AS bytes
FROM files
WHERE org_id IS NULL AND uploaded_at IS NOT NULL
GROUP BY owner_id
ORDER BY bytes DESC, owner_id
LIMIT 1000;

-- A professor file's upload check (M2-T04): the first time only.
-- name: MarkProfessorFileUploaded :exec
UPDATE files SET uploaded_at = coalesce(uploaded_at, now())
WHERE id = @id AND org_id IS NULL AND owner_id = @owner_id;

-- name: AddProfessorFileRef :execrows
UPDATE files SET ref_count = ref_count + @delta::integer
WHERE id = @id AND org_id IS NULL AND owner_id = @owner_id AND uploaded_at IS NOT NULL;

-- An uploaded course file as a student may read it (SECURITY DEFINER,
-- migration 00037: the function checks the membership).
-- name: CourseFileForStudent :one
SELECT d.object_key::text AS object_key, d.name::text AS name, d.mime::text AS mime
FROM app_course_file_for_student(@file_id::uuid, @account_id::uuid, @org_id::uuid) AS d (object_key, name, mime, uploaded_at)
WHERE d.uploaded_at IS NOT NULL;

-- Unreferenced org files (M3-T19e).
-- name: UnreferencedOrgFiles :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id FROM app_unreferenced_org_files(@before::timestamptz, @lim::integer) AS d (id, org_id);

-- name: DeleteUnreferencedFile :one
SELECT coalesce(app_delete_unreferenced_file(@id::uuid, @org_id::uuid, @before::timestamptz), '')::text AS object_key;

-- A chat attachment's channel (M8-T03a): the live message that carries
-- it (one at most: chat_messages_file_key). The download then checks the
-- caller's read of that channel (ChatChannel). No row: not attached, or
-- its message deleted.
-- name: ChatFileChannel :one
SELECT channel_id FROM chat_messages WHERE file_id = @file_id AND org_id = @org_id AND deleted_at IS NULL;

-- A logo's or banner's row moves to its checked copy (MD-T01s; SECURITY
-- DEFINER, migration 00153): the upload key it left, empty when none.
-- name: AdoptMediaFile :one
SELECT coalesce(app_adopt_media_file(@id::uuid), '')::text AS from_key;
