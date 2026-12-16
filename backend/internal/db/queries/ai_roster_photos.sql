-- A class list read from a photo (RP-T01; docs/specs/ai.md "Class list from
-- a photo"). Every query runs in the professor's scope (owner RLS).

-- name: InsertAIRosterPhoto :exec
INSERT INTO ai_roster_photos (request_id, owner_id, class_id, file_id)
VALUES (@request_id, @owner_id, @class_id, @file_id);

-- name: GetAIRosterPhoto :one
SELECT * FROM ai_roster_photos WHERE request_id = @request_id AND owner_id = @owner_id;

-- The rows read; no row: the class or the request went.
-- name: SetAIRosterPhotoResult :execrows
UPDATE ai_roster_photos SET students = @students WHERE request_id = @request_id AND owner_id = @owner_id;

-- A done roster request's rows, while they are kept.
-- name: GetAIRosterPhotoResult :one
SELECT students FROM ai_roster_photos
WHERE request_id = @request_id AND owner_id = @owner_id AND expires_at > now() AND students IS NOT NULL;

-- name: PurgeAIRosterPhotos :one
SELECT app_purge_ai_roster_photos(@now::timestamptz)::integer AS purged;
