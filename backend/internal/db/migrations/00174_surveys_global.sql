-- Global surveys (SG-T01s, docs/plans/SURVEYS-GLOBAL.md §1; spec
-- docs/specs/surveys.md). A survey belongs to a class (scope class, as
-- before) or to no class (scope global): a professor's research survey,
-- answered through its public link only, identity-free by construction.
--
-- surveys: scope (class or global), owner_id (the professor who owns a
-- global survey; a class survey's owner stays its class's), class_id
-- nullable, UNIQUE (id, org_id) for the children's new FK, and the named
-- CHECKs that tie scope, class, owner and the global survey's fixed shape
-- (public, anonymous, no edit, no draft, one response per account, no
-- groups, no reminder) and its validity date (closes_at once opened).
-- The child tables that hold class_id (pages, questions, options, logic,
-- responses, answers, public devices, recipes): class_id nullable and a new
-- FK (survey_id, org_id) to surveys with cascade, since the old composite
-- FK (survey_id, class_id, org_id) is not checked when class_id is NULL
-- (MATCH SIMPLE). The old FK stays: for class rows it still ties the child
-- to its survey's class and cascades from the class. survey_respondents and
-- survey_drafts keep class_id NOT NULL (class surveys only). The queries
-- take a child's class_id from its survey row, never from the request.
-- app_public_survey: the owner is the class's or, without a class, the
-- survey's; the class must not be archived when there is one.
-- app_due_surveys: the closing step already reads every survey (no join);
-- the opening and reminder steps name scope class.
--
-- RLS: unchanged. Forced org RLS stays on every table; ownership (the
-- class's owner, or owner_id for a global survey) is in the queries. The
-- purge and member-delete policies and functions act on class rows by
-- class_id or member_id only, so global rows are never touched by them.
--
-- Additive: two columns with a default or NULL, dropped NOT NULLs, CHECKs
-- true for every existing row, FKs and one index; older binaries write
-- class rows only, which keep satisfying every new constraint.

-- +goose Up
ALTER TABLE surveys
  ADD COLUMN scope text NOT NULL DEFAULT 'class',
  ADD COLUMN owner_id uuid REFERENCES accounts (id),
  ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT surveys_scope_value_check CHECK (scope IN ('class', 'global')),
  ADD CONSTRAINT surveys_scope_class_check CHECK ((scope = 'class') = (class_id IS NOT NULL)),
  ADD CONSTRAINT surveys_scope_owner_check CHECK ((scope = 'global') = (owner_id IS NOT NULL)),
  ADD CONSTRAINT surveys_global_shape_check CHECK (scope = 'class' OR (access = 'public' AND anonymous AND NOT allow_edit
    AND NOT allow_draft AND max_responses = 1 AND group_ids = '{}' AND reminder_hours IS NULL)),
  ADD CONSTRAINT surveys_global_validity_check CHECK (scope = 'class' OR status = 'draft' OR closes_at IS NOT NULL),
  ADD CONSTRAINT surveys_id_org_key UNIQUE (id, org_id);
-- scope and owner_id are set once (INSERT, already granted), never updated.
-- An owner's global surveys (list, bounds).
CREATE INDEX surveys_owner_global_idx ON surveys (org_id, owner_id, created_at) WHERE scope = 'global';

-- Every index the new FKs need exists already (a leading survey_id).
ALTER TABLE survey_pages ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_pages_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_questions ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_questions_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_options ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_options_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_logic ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_logic_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_responses ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_responses_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_answers ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_answers_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_public_devices ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_public_devices_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;
ALTER TABLE survey_recipes ALTER COLUMN class_id DROP NOT NULL,
  ADD CONSTRAINT survey_recipes_survey_org_fkey FOREIGN KEY (survey_id, org_id) REFERENCES surveys (id, org_id) ON DELETE CASCADE;

-- The survey a public link opens (00171), its owner the class's or the
-- survey's own: an active account with an active membership in the org; the
-- class, when there is one, not archived.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_public_survey(p_token text)
RETURNS TABLE (survey_id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id, s.class_id
  FROM surveys s
  JOIN orgs o ON o.id = s.org_id
  LEFT JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  JOIN accounts acc ON acc.id = coalesce(c.owner_id, s.owner_id) AND acc.status = 'active'
  JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = acc.id AND om.status = 'active'
  WHERE s.public_token = p_token AND s.access IN ('public', 'both') AND NOT s.public_paused
    AND s.status = 'open' AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
    AND o.public_surveys_enabled AND o.archived_at IS NULL
    AND CASE WHEN s.class_id IS NULL THEN s.scope = 'global' ELSE c.id IS NOT NULL AND c.archived_at IS NULL END
$$;
-- +goose StatementEnd

-- The sweeper's look-up (00172): 'close' for every open survey whose
-- closes_at passed (a global survey's validity end too); 'open' and
-- 'remind' for class surveys only (a global survey has no students).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_due_surveys(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid, kind text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  WITH t AS (SELECT least(p_now, now() + interval '1 minute') AS now)
  (SELECT s.id, s.org_id, s.class_id, 'close'::text FROM surveys s, t
   WHERE s.status = 'open' AND s.closes_at <= t.now
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'open'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.scope = 'class' AND s.status = 'open' AND s.open_notified_at IS NULL AND s.access IN ('signin', 'both')
     AND (s.opens_at IS NULL OR s.opens_at <= t.now) AND (s.closes_at IS NULL OR s.closes_at > t.now)
   ORDER BY s.opens_at NULLS FIRST
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'remind'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.scope = 'class' AND s.status = 'open' AND s.reminded_at IS NULL AND s.reminder_hours IS NOT NULL AND s.access IN ('signin', 'both')
     AND s.closes_at > t.now AND s.closes_at - make_interval(hours => s.reminder_hours) <= t.now
     AND (s.opens_at IS NULL OR s.opens_at <= t.now)
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_due_surveys(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid, kind text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  WITH t AS (SELECT least(p_now, now() + interval '1 minute') AS now)
  (SELECT s.id, s.org_id, s.class_id, 'close'::text FROM surveys s, t
   WHERE s.status = 'open' AND s.closes_at <= t.now
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'open'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.status = 'open' AND s.open_notified_at IS NULL AND s.access IN ('signin', 'both')
     AND (s.opens_at IS NULL OR s.opens_at <= t.now) AND (s.closes_at IS NULL OR s.closes_at > t.now)
   ORDER BY s.opens_at NULLS FIRST
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'remind'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.status = 'open' AND s.reminded_at IS NULL AND s.reminder_hours IS NOT NULL AND s.access IN ('signin', 'both')
     AND s.closes_at > t.now AND s.closes_at - make_interval(hours => s.reminder_hours) <= t.now
     AND (s.opens_at IS NULL OR s.opens_at <= t.now)
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_public_survey(p_token text)
RETURNS TABLE (survey_id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id, s.class_id
  FROM surveys s
  JOIN orgs o ON o.id = s.org_id
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  JOIN accounts acc ON acc.id = c.owner_id AND acc.status = 'active'
  JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id AND om.status = 'active'
  WHERE s.public_token = p_token AND s.access IN ('public', 'both') AND NOT s.public_paused
    AND s.status = 'open' AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
    AND o.public_surveys_enabled AND o.archived_at IS NULL AND c.archived_at IS NULL
$$;
-- +goose StatementEnd

-- The global surveys go (their children with them, by the new FKs) before
-- class_id is NOT NULL again.
DELETE FROM surveys WHERE scope = 'global';

ALTER TABLE survey_recipes DROP CONSTRAINT survey_recipes_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_public_devices DROP CONSTRAINT survey_public_devices_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_answers DROP CONSTRAINT survey_answers_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_responses DROP CONSTRAINT survey_responses_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_logic DROP CONSTRAINT survey_logic_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_options DROP CONSTRAINT survey_options_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_questions DROP CONSTRAINT survey_questions_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;
ALTER TABLE survey_pages DROP CONSTRAINT survey_pages_survey_org_fkey, ALTER COLUMN class_id SET NOT NULL;

DROP INDEX surveys_owner_global_idx;
ALTER TABLE surveys
  DROP CONSTRAINT surveys_id_org_key,
  DROP CONSTRAINT surveys_global_validity_check,
  DROP CONSTRAINT surveys_global_shape_check,
  DROP CONSTRAINT surveys_scope_owner_check,
  DROP CONSTRAINT surveys_scope_class_check,
  DROP CONSTRAINT surveys_scope_value_check,
  ALTER COLUMN class_id SET NOT NULL,
  DROP COLUMN owner_id,
  DROP COLUMN scope;
