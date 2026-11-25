-- Project messaging reusing internal/chat (M12-T06a).
-- Extends chat_channels to support kind = 'project' with project_id, makes
-- class_id nullable on chat_channels, chat_messages, and chat_reads, and adds
-- (channel_id, org_id) FKs so project deletion cascades cleanly through
-- chat_channels -> chat_messages / chat_reads.
-- Spec: docs/specs/projects.md ("Project messaging (M12-T06a)").

-- +goose Up
ALTER TABLE chat_channels ALTER COLUMN class_id DROP NOT NULL;
ALTER TABLE chat_channels ADD COLUMN project_id uuid;
ALTER TABLE chat_channels
  ADD CONSTRAINT chat_channels_project_id_org_id_fkey
  FOREIGN KEY (project_id, org_id) REFERENCES projects (id, org_id) ON DELETE CASCADE;
ALTER TABLE chat_channels
  ADD CONSTRAINT chat_channels_id_org_id_key UNIQUE (id, org_id);

ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_kind_check;
ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_check;
ALTER TABLE chat_channels
  ADD CONSTRAINT chat_channels_kind_check CHECK (kind IN ('class', 'dm', 'project'));
ALTER TABLE chat_channels
  ADD CONSTRAINT chat_channels_check CHECK (
    (kind = 'dm') = (member_id IS NOT NULL)
    AND (kind = 'project') = (project_id IS NOT NULL)
    AND (kind = 'project') = (class_id IS NULL)
  );

CREATE UNIQUE INDEX chat_channels_project_key ON chat_channels (project_id) WHERE kind = 'project';
GRANT INSERT (project_id) ON chat_channels TO kourassa_app;

ALTER TABLE chat_messages ALTER COLUMN class_id DROP NOT NULL;
ALTER TABLE chat_messages
  ADD CONSTRAINT chat_messages_channel_org_fkey
  FOREIGN KEY (channel_id, org_id) REFERENCES chat_channels (id, org_id) ON DELETE CASCADE;

ALTER TABLE chat_reads ALTER COLUMN class_id DROP NOT NULL;
ALTER TABLE chat_reads
  ADD CONSTRAINT chat_reads_channel_org_fkey
  FOREIGN KEY (channel_id, org_id) REFERENCES chat_channels (id, org_id) ON DELETE CASCADE;

INSERT INTO chat_channels (id, org_id, project_id, kind)
SELECT gen_random_uuid(), p.org_id, p.id, 'project'
FROM projects p
ON CONFLICT (project_id) WHERE kind = 'project' DO NOTHING;

-- +goose Down
DELETE FROM chat_channels WHERE kind = 'project';
REVOKE INSERT (project_id) ON chat_channels FROM kourassa_app;

ALTER TABLE chat_reads DROP CONSTRAINT chat_reads_channel_org_fkey;
ALTER TABLE chat_reads ALTER COLUMN class_id SET NOT NULL;

ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_channel_org_fkey;
ALTER TABLE chat_messages ALTER COLUMN class_id SET NOT NULL;

DROP INDEX chat_channels_project_key;
ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_check;
ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_kind_check;
ALTER TABLE chat_channels ADD CONSTRAINT chat_channels_kind_check CHECK (kind IN ('class', 'dm'));
ALTER TABLE chat_channels ADD CONSTRAINT chat_channels_check CHECK ((kind = 'class') = (member_id IS NULL));

ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_id_org_id_key;
ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_project_id_org_id_fkey;
ALTER TABLE chat_channels DROP COLUMN project_id;
ALTER TABLE chat_channels ALTER COLUMN class_id SET NOT NULL;
