-- A student's profile and institutional identity (M1-T07a, ROADMAP 2.4):
-- an optional Apogee/CNE ID and an optional institutional email, verified by
-- a 6-digit code and never a login identifier (Round 40). Roster matching
-- (M1-T09) confirms the ID; changing a confirmed ID opens a review for the
-- professor instead of overwriting it. Name, phone and photo stay on accounts.
-- Spec: docs/specs/profiles.md.

-- +goose Up
CREATE TABLE student_profiles (
  account_id                      uuid PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
  org_id                          uuid NOT NULL REFERENCES orgs (id),
  institutional_id                text CHECK (institutional_id ~ '^[A-Z0-9]{1,32}$'),
  -- Set by roster matching (M1-T09) or an approved review.
  institutional_id_confirmed_at   timestamptz,
  institutional_email             text CHECK (length(institutional_email) BETWEEN 3 AND 254),
  institutional_email_verified_at timestamptz,
  updated_at                      timestamptz NOT NULL DEFAULT now(),
  CHECK (institutional_id_confirmed_at IS NULL OR institutional_id IS NOT NULL),
  CHECK (institutional_email_verified_at IS NOT NULL OR institutional_email IS NULL)
);
-- Unique per org among verified values (Round 40). The index holds even
-- where RLS hides the other student's row: a duplicate fails the write.
CREATE UNIQUE INDEX student_profiles_institutional_email ON student_profiles (org_id, lower(institutional_email))
  WHERE institutional_email_verified_at IS NOT NULL;
CREATE INDEX student_profiles_institutional_id ON student_profiles (org_id, institutional_id) WHERE institutional_id IS NOT NULL;

-- A code sent to the institutional address being added: 30 minutes, 5 wrong
-- tries; a new one spends the old ones.
CREATE TABLE institutional_email_codes (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL REFERENCES orgs (id),
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  email      text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
  code_hash  bytea NOT NULL,
  attempts   integer NOT NULL DEFAULT 0,
  expires_at timestamptz NOT NULL,
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX institutional_email_codes_account ON institutional_email_codes (account_id, created_at DESC);

-- A change of a confirmed ID, for the professor to review (M1-T09 shows
-- them). One open request per student: asking again replaces its value.
CREATE TABLE identity_reviews (
  id                   uuid PRIMARY KEY,
  org_id               uuid NOT NULL REFERENCES orgs (id),
  account_id           uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  old_institutional_id text NOT NULL,
  -- NULL: the student asks to remove the ID.
  new_institutional_id text CHECK (new_institutional_id ~ '^[A-Z0-9]{1,32}$'),
  status               text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn')),
  decided_by           uuid REFERENCES accounts (id),
  decided_at           timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX identity_reviews_open ON identity_reviews (account_id) WHERE status = 'pending';
CREATE INDEX identity_reviews_org_pending ON identity_reviews (org_id, created_at) WHERE status = 'pending';

SELECT app_enable_org_rls('student_profiles');
SELECT app_enable_org_rls('institutional_email_codes');
SELECT app_enable_org_rls('identity_reviews');
-- A student's scope reaches only its own rows (the org policy alone would
-- let it read a classmate's profile).
CREATE POLICY student_profiles_own ON student_profiles AS RESTRICTIVE TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id())
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id());
CREATE POLICY institutional_email_codes_own ON institutional_email_codes AS RESTRICTIVE TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id())
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id());
CREATE POLICY identity_reviews_own ON identity_reviews AS RESTRICTIVE TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id())
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id());

GRANT SELECT, INSERT ON student_profiles TO kourassa_app;
GRANT UPDATE (institutional_id, institutional_id_confirmed_at, institutional_email, institutional_email_verified_at, updated_at)
  ON student_profiles TO kourassa_app;
GRANT SELECT, INSERT ON institutional_email_codes TO kourassa_app;
GRANT UPDATE (attempts, used_at) ON institutional_email_codes TO kourassa_app;
GRANT SELECT, INSERT ON identity_reviews TO kourassa_app;
GRANT UPDATE (new_institutional_id, status, decided_by, decided_at, created_at) ON identity_reviews TO kourassa_app;

-- +goose Down
DROP TABLE identity_reviews;
DROP TABLE institutional_email_codes;
DROP TABLE student_profiles;
