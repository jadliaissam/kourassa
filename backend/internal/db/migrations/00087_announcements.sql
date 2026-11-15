-- Announcements (M7-T02a): a class's owner posts Markdown messages to the
-- whole class or one of its groups, now or at a scheduled time. Publishing
-- (at once, or the sweeper announcements.publish_due when publish_at comes)
-- sets published_at once and, in the same transaction, notifies the
-- students (announcement.published). An edit after publication sets
-- edited_at and notifies nothing; a delete is soft (deleted_at) and hides
-- it from the students. Spec: docs/specs/announcements.md.
--
-- RLS: the standard org policy; the owner filter and the student's
-- membership are in the routes' queries. The class's purge takes them
-- (ON DELETE CASCADE from the class, and from the group: app_purge_class
-- deletes the groups first); deleting a group takes that group's
-- announcements (no one is left to read them). The author is the class's
-- professor (professor accounts are never deleted).
--
-- app_due_announcements: the sweeper's look-up across orgs (ids only).
-- Additive.

-- +goose Up
CREATE TABLE announcements (
  id           uuid PRIMARY KEY,
  org_id       uuid NOT NULL,
  class_id     uuid NOT NULL,
  group_id     uuid,
  author_id    uuid NOT NULL REFERENCES accounts (id),
  title        text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  body_md      text NOT NULL DEFAULT '' CHECK (length(body_md) <= 20000),
  publish_at   timestamptz NOT NULL,
  published_at timestamptz,
  edited_at    timestamptz,
  deleted_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (group_id, class_id, org_id) REFERENCES class_groups (id, class_id, org_id) ON DELETE CASCADE
);
-- The lists (the professor's and the student's), newest first per class.
CREATE INDEX announcements_class_idx ON announcements (class_id, publish_at DESC, id DESC) WHERE deleted_at IS NULL;
-- The sweeper's due ones.
CREATE INDEX announcements_due_idx ON announcements (publish_at) WHERE published_at IS NULL AND deleted_at IS NULL;
-- A group's deletion (its cascade).
CREATE INDEX announcements_group_idx ON announcements (group_id) WHERE group_id IS NOT NULL;
SELECT app_enable_org_rls('announcements');
GRANT SELECT ON announcements TO kourassa_app;
GRANT INSERT (id, org_id, class_id, group_id, author_id, title, body_md, publish_at, published_at) ON announcements TO kourassa_app;
GRANT UPDATE (group_id, title, body_md, publish_at, published_at, edited_at, deleted_at) ON announcements TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_due_announcements(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, a.class_id FROM announcements a
  JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
  WHERE a.published_at IS NULL AND a.deleted_at IS NULL
    -- An archived class publishes nothing (it does once unarchived).
    AND c.archived_at IS NULL
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND a.publish_at <= least(p_now, now() + interval '1 minute')
  ORDER BY a.publish_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_announcements(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_announcements(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_announcements(timestamptz, integer);
DROP TABLE announcements;
