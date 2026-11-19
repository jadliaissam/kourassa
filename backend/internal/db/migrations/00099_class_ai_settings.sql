-- A class's AI settings (M9-T07, M9 decision 10). Spec: docs/specs/ai.md
-- ("Class AI settings").
--
-- ai_language: the language of the AI's grading comments for the class
-- (fr, ar or en; French by default). Question generation picks its language
-- per request (M9-T04).
-- ai_notice_enabled: the students of the class see a notice that their
-- professor may use an AI assistant (owner, 2026-11-18: on by default, the
-- owner professor's switch).
--
-- Both are set by PUT /app/classes/{id}/ai-settings only (the owner; audited
-- class.ai_settings_changed). No student data.
-- Additive: defaulted columns; older binaries never read them.

-- +goose Up
ALTER TABLE classes
  ADD COLUMN ai_language text NOT NULL DEFAULT 'fr' CHECK (ai_language IN ('fr', 'ar', 'en')),
  ADD COLUMN ai_notice_enabled boolean NOT NULL DEFAULT true;
GRANT UPDATE (ai_language, ai_notice_enabled) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (ai_language, ai_notice_enabled) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN ai_notice_enabled, DROP COLUMN ai_language;
