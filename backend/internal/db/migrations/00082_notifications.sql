-- The notification center (M7-T01a). A notification is a durable row per
-- recipient, written in the transaction of the action that causes it (like
-- stored events), and kept 90 days (sweeper task notifications.prune, through
-- app_prune_notifications). The payload holds ids and short labels taken at
-- write time (a class title, an item title): never a grade, a score or free
-- text. Spec: docs/specs/notifications.md.
--
-- RLS (explicit policies, not app_enable_org_rls):
--   select, update  one's own rows in the scoped org (account_id =
--                   app_account_id() and org_id = app_org_id()); only
--                   read_at can change.
--   insert          the services write for other accounts (the students of
--                   a class, a class's owner) inside the scoped org; the
--                   columns created_at and read_at keep their defaults.
--   delete          none for the request role: the prune is a definer, and
--                   a purged class or account takes its rows with it (ON
--                   DELETE CASCADE, run by the purge definers).
-- Additive.

-- +goose Up
CREATE TABLE notifications (
  id         uuid PRIMARY KEY,
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id     uuid NOT NULL REFERENCES orgs (id),
  class_id   uuid,
  kind       text NOT NULL CHECK (kind ~ '^[a-z_]+(\.[a-z_]+)+$' AND length(kind) <= 64),
  payload    jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(payload) = 'object' AND octet_length(payload::text) <= 2048),
  created_at timestamptz NOT NULL DEFAULT now(),
  read_at    timestamptz,
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- The bell's list: keyset, newest first, per account in its org.
CREATE INDEX notifications_list_idx ON notifications (account_id, org_id, created_at DESC, id DESC);
-- The unread count and "mark all read".
CREATE INDEX notifications_unread_idx ON notifications (account_id, org_id) WHERE read_at IS NULL;
-- The prune, and a class purge's cascade.
CREATE INDEX notifications_created_idx ON notifications (created_at);
CREATE INDEX notifications_class_idx ON notifications (class_id) WHERE class_id IS NOT NULL;

ALTER TABLE notifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE notifications FORCE ROW LEVEL SECURITY;
CREATE POLICY notifications_read ON notifications FOR SELECT TO kourassa_app
  USING (org_id = app_org_id() AND account_id = app_account_id());
CREATE POLICY notifications_mark ON notifications FOR UPDATE TO kourassa_app
  USING (org_id = app_org_id() AND account_id = app_account_id())
  WITH CHECK (org_id = app_org_id() AND account_id = app_account_id());
CREATE POLICY notifications_write ON notifications FOR INSERT TO kourassa_app
  WITH CHECK (org_id = app_org_id());
-- Only server code writes rows (the producers in internal/notify): never
-- created_at or read_at, which take their defaults.
GRANT SELECT ON notifications TO kourassa_app;
GRANT INSERT (id, account_id, org_id, class_id, kind, payload) ON notifications TO kourassa_app;
GRANT UPDATE (read_at) ON notifications TO kourassa_app;

-- A UUIDv7 made in the database (Postgres 17 has no uuidv7()), for rows a
-- set-based fan-out inserts (one per student of a class): the 48-bit Unix
-- time in milliseconds, then random bits, with the version set to 7 (the
-- version bits of gen_random_uuid()'s 4 become 7). Same layout as the app's
-- db.NewID, so ids still sort by creation.
-- +goose StatementBegin
CREATE FUNCTION app_uuid_v7() RETURNS uuid
LANGUAGE sql VOLATILE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
    PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3) FROM 1 FOR 6),
    52, 1), 53, 1), 'hex')::uuid
$$;
-- +goose StatementEnd

-- The prune (sweeper task notifications.prune): one bounded batch of rows
-- older than p_before, never younger than the 90 days kept, whatever the
-- caller asks. Returns how many went.
-- +goose StatementBegin
CREATE FUNCTION app_prune_notifications(p_before timestamptz, p_limit integer)
RETURNS integer
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  WITH d AS (
    DELETE FROM notifications WHERE id IN (
      SELECT id FROM notifications
      WHERE created_at < least(p_before, now() - interval '90 days')
      ORDER BY created_at
      LIMIT least(greatest(p_limit, 0), 10000))
    RETURNING 1)
  SELECT count(*)::integer FROM d
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_prune_notifications(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_prune_notifications(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_prune_notifications(timestamptz, integer);
DROP FUNCTION app_uuid_v7();
DROP TABLE notifications;
