-- Supports aggregates and bulk release (UX6-T01s). Spec: docs/specs/materials.md
-- ("Supports aggregates and bulk release (UX6-T01s)").
--
-- classes.notify_on_release: the owner's switch (default ON, the existing
-- behaviour: the release bell has always gone out, M7-T01c; the owner's "all
-- off by default" rule is about notification emails, which stay behind
-- email_activity, unchanged): releasing a section or chapter (by hand, in
-- bulk, or by the sweeper) tells the class's students (the content.released
-- notification) unless the professor turned it off. Set by PUT /app/classes/{id}/materials/settings only (the
-- owner; audited class.material_settings).
--
-- Additive and cheap: a nullable-free column with a constant default is a
-- catalog change (no table rewrite, no backfill), and no new table or index:
-- the aggregates read item_progress and class_members through their existing
-- indexes (item_progress_class_idx, the primary key).

-- +goose Up
ALTER TABLE classes ADD COLUMN notify_on_release boolean NOT NULL DEFAULT true;
GRANT UPDATE (notify_on_release) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (notify_on_release) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN notify_on_release;
