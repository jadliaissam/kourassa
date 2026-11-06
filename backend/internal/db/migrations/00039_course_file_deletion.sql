-- Deleting course files (owner, Round 102: "deleting a file should delete the
-- real file in the bucket"). When a course no longer uses a file (its file
-- item deleted, its image removed from a page's or the syllabus' saved text,
-- its section deleted), the course's link goes; when no course links it any
-- more (ref_count 0), the file row goes too and a job removes the object
-- from the bucket. Requests may delete only the professor's own professor
-- files (a restrictive policy on top of the org and owner ones).

-- +goose Up
GRANT DELETE ON course_files TO kourassa_app;
GRANT DELETE ON files TO kourassa_app;
CREATE POLICY delete_own_professor_files ON files AS RESTRICTIVE FOR DELETE TO kourassa_app
  USING (org_id IS NULL AND owner_id = app_account_id() AND ref_count = 0);

-- +goose Down
DROP POLICY delete_own_professor_files ON files;
REVOKE DELETE ON files FROM kourassa_app;
REVOKE DELETE ON course_files FROM kourassa_app;
