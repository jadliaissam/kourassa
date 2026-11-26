-- Teaching hours allocated per activity type (H-T02s). Spec:
-- docs/specs/classes.md (Data, "Allocated hours"), docs/specs/class-overview.md
-- ("hours"); plan docs/plans/HOURS.md.
--
-- One optional allocation per type for the whole class, in whole minutes
-- (0 to 60000, i.e. 1000 h); NULL is none. Set by the class's owner on create
-- and in the class settings. Additive: three nullable columns with no default
-- (no table rewrite); older binaries neither read nor write them.

-- +goose Up
ALTER TABLE classes
  ADD COLUMN allocated_cours_minutes integer CHECK (allocated_cours_minutes BETWEEN 0 AND 60000),
  ADD COLUMN allocated_td_minutes    integer CHECK (allocated_td_minutes BETWEEN 0 AND 60000),
  ADD COLUMN allocated_tp_minutes    integer CHECK (allocated_tp_minutes BETWEEN 0 AND 60000);
GRANT UPDATE (allocated_cours_minutes, allocated_td_minutes, allocated_tp_minutes) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (allocated_cours_minutes, allocated_td_minutes, allocated_tp_minutes) ON classes FROM kourassa_app;
ALTER TABLE classes
  DROP COLUMN allocated_cours_minutes,
  DROP COLUMN allocated_td_minutes,
  DROP COLUMN allocated_tp_minutes;
