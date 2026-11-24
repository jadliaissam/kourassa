-- PDF annotations (UX9-T04s, decision D11). Spec: docs/specs/assignments.md
-- "PDF annotations (UX9-T04s)".
--
-- assignment_annotations: the class's professor's comments anchored on a page
-- of a submitted PDF, bound to the submission's version (a revision's file,
-- assignment_revision_files): a resubmission makes a new revision and leaves
-- them on the one they were written on. The anchor is in fractions of the
-- page (0 to 1, four decimals, top-left origin): a rectangle (w and h above
-- 0) or a point (both 0). The student reads them once the assignment's
-- grades are published, as the feedback.
--
-- They go with their revision's file (ON DELETE CASCADE), so with the
-- revision, the submission, the assignment, its column and the class's purge;
-- a member's deletion takes them with the submissions; a student's purge with
-- the files she sent (the comments written about her work go); a merge moves
-- the memberships they hang from, nothing here. The index serves the cascade,
-- the per-revision list and the per-revision count.
--
-- author_id: the class's owner who wrote it (an account id, as
-- assignment_feedback.updated_by; the audit log has the rest).
--
-- RLS: the org policy. Additive: a new table; older binaries never read it.

-- +goose Up
CREATE TABLE assignment_annotations (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  revision_id uuid NOT NULL,
  file_id     uuid NOT NULL,
  page        integer NOT NULL CHECK (page BETWEEN 1 AND 2000),
  x           numeric(5,4) NOT NULL CHECK (x >= 0 AND x <= 1),
  y           numeric(5,4) NOT NULL CHECK (y >= 0 AND y <= 1),
  w           numeric(5,4) NOT NULL CHECK (w >= 0),
  h           numeric(5,4) NOT NULL CHECK (h >= 0),
  body        text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
  author_id   uuid NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  -- Inside the page; a point or a rectangle, never a line.
  CHECK (x + w <= 1 AND y + h <= 1 AND (w = 0) = (h = 0)),
  FOREIGN KEY (revision_id, file_id) REFERENCES assignment_revision_files (revision_id, file_id) ON DELETE CASCADE
);
CREATE INDEX assignment_annotations_revision_idx ON assignment_annotations (revision_id, file_id, page);
SELECT app_enable_org_rls('assignment_annotations');
-- No org, class, revision, file or author change.
GRANT SELECT, INSERT, DELETE ON assignment_annotations TO kourassa_app;
GRANT UPDATE (page, x, y, w, h, body, updated_at) ON assignment_annotations TO kourassa_app;

-- +goose Down
DROP TABLE assignment_annotations;
