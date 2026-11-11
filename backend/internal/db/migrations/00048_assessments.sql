-- Quizzes (M3-T05): a class's assessments, the questions each one takes from
-- the bank of the class's course, and per-student extensions. Org-scoped
-- like the class (org RLS). Attempts come with M3-T06; manual columns
-- (kind 'manual') with M3-T14.
--
-- state is what the professor did: draft (being built), scheduled (published
-- with a window), closed (closed by hand). 'open' is written by the sweeper
-- once the window opens (M3-T10); until then, and always for reads, the
-- state that counts is derived from state, the window and the time
-- (quizzes.Effective): a published quiz is scheduled before opens_at, open
-- until closes_at, closed after.

-- +goose Up
CREATE TABLE assessments (
  id                uuid PRIMARY KEY,
  org_id            uuid NOT NULL,
  class_id          uuid NOT NULL,
  category_id       uuid,
  kind              text NOT NULL DEFAULT 'quiz' CHECK (kind IN ('quiz', 'manual')),
  title             text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  -- The sum of the questions' points (kept with the items).
  max_points        numeric(7,2) NOT NULL DEFAULT 0 CHECK (max_points >= 0),
  opens_at          timestamptz,
  closes_at         timestamptz,
  time_limit_s      integer CHECK (time_limit_s BETWEEN 60 AND 28800),
  max_attempts      integer NOT NULL DEFAULT 1 CHECK (max_attempts BETWEEN 1 AND 10),
  scoring_policy    text NOT NULL DEFAULT 'best' CHECK (scoring_policy IN ('best', 'last', 'average')),
  navigation        text NOT NULL DEFAULT 'free' CHECK (navigation IN ('free', 'sequential')),
  shuffle_questions boolean NOT NULL DEFAULT true,
  shuffle_choices   boolean NOT NULL DEFAULT true,
  state             text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'scheduled', 'open', 'closed')),
  published_at      timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  -- Out of draft, a quiz has its window.
  CHECK (state = 'draft' OR (opens_at IS NOT NULL AND closes_at IS NOT NULL)),
  CHECK (opens_at IS NULL OR closes_at IS NULL OR closes_at > opens_at),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  -- Its category is one of the same class; deleting a category in use is refused.
  FOREIGN KEY (category_id, class_id, org_id) REFERENCES grade_categories (id, class_id, org_id),
  UNIQUE (id, class_id, org_id)
);
CREATE INDEX assessments_class_idx ON assessments (class_id, created_at DESC, id DESC);
CREATE INDEX assessments_category_idx ON assessments (category_id) WHERE category_id IS NOT NULL;
SELECT app_enable_org_rls('assessments');
-- No org, class or kind change.
GRANT SELECT, INSERT, DELETE ON assessments TO kourassa_app;
GRANT UPDATE (category_id, title, max_points, opens_at, closes_at, time_limit_s, max_attempts, scoring_policy, navigation,
              shuffle_questions, shuffle_choices, state, published_at, updated_at) ON assessments TO kourassa_app;

-- A quiz's questions, in order, each with its points in this quiz. The
-- question is the professor's (owner RLS): the API checks it is of the
-- class's course. A question a quiz uses cannot be deleted (no CASCADE).
CREATE TABLE assessment_items (
  assessment_id uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  question_id   uuid NOT NULL REFERENCES questions (id),
  points        numeric(6,2) NOT NULL CHECK (points > 0 AND points <= 100),
  position      integer NOT NULL CHECK (position >= 0),
  PRIMARY KEY (assessment_id, question_id),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX assessment_items_question_idx ON assessment_items (question_id);
SELECT app_enable_org_rls('assessment_items');
GRANT SELECT, INSERT, DELETE ON assessment_items TO kourassa_app;

-- Extra time for one student on one quiz (ROADMAP issue 9): added to the
-- deadline and to the latest start (M3-T06).
CREATE TABLE assessment_extensions (
  assessment_id uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  member_id     uuid NOT NULL,
  extension_s   integer NOT NULL CHECK (extension_s BETWEEN 60 AND 28800),
  updated_by    uuid NOT NULL REFERENCES accounts (id),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (assessment_id, member_id),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('assessment_extensions');
GRANT SELECT, INSERT, DELETE ON assessment_extensions TO kourassa_app;
GRANT UPDATE (extension_s, updated_by, updated_at) ON assessment_extensions TO kourassa_app;

-- +goose Down
DROP TABLE assessment_extensions;
DROP TABLE assessment_items;
DROP TABLE assessments;
