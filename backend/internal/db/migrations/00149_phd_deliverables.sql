-- Publications and conferences for PhD supervision (M13-T04a).
-- Spec: docs/specs/phd.md "Publications and conferences (M13-T04a)".
--
-- phd_deliverables: journal articles, conference papers, book chapters and
-- patents of a PhD record, added and edited by the supervisor or the linked
-- student. Org-scoped (org RLS), cascading on PhD record deletion.
--
-- created_by_role records which party added the entry ('supervisor' or
-- 'student'), not an account ID: the supervisor never changes and the
-- record's student_id is already moved by student merge/purge, so the table
-- holds no account reference for those functions to cover.
--
-- Additive: new table, index and RLS policies only.

-- +goose Up
CREATE TABLE phd_deliverables (
  id              uuid PRIMARY KEY,
  org_id          uuid NOT NULL,
  phd_id          uuid NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('journal', 'conference', 'book_chapter', 'patent')),
  title           text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
  venue           text NOT NULL DEFAULT '' CHECK (length(venue) <= 300),
  year            smallint CHECK (year BETWEEN 1990 AND 2100),
  status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted', 'accepted', 'published')),
  -- Defence in depth for the API rule: a DOI (10.x/...) or an http(s) URL only.
  doi_or_url      text NOT NULL DEFAULT '' CHECK (length(doi_or_url) <= 500
                    AND (doi_or_url = '' OR doi_or_url ~* '^(https?://[^[:space:]]+|10\.[0-9]{4,9}/[^[:space:]]+)$')),
  authors_text    text NOT NULL DEFAULT '' CHECK (length(authors_text) <= 2000),
  notes_md        text NOT NULL DEFAULT '' CHECK (length(notes_md) <= 10000),
  created_by_role text NOT NULL CHECK (created_by_role IN ('supervisor', 'student')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (phd_id, org_id) REFERENCES phd_records (id, org_id) ON DELETE CASCADE
);
CREATE INDEX phd_deliverables_phd_idx ON phd_deliverables (phd_id, year DESC NULLS FIRST, created_at DESC, id DESC);
SELECT app_enable_org_rls('phd_deliverables');
-- No org_id, phd_id or created_by_role change by kourassa_app.
GRANT SELECT, INSERT, DELETE ON phd_deliverables TO kourassa_app;
GRANT UPDATE (kind, title, venue, year, status, doi_or_url, authors_text, notes_md, updated_at)
  ON phd_deliverables TO kourassa_app;

-- +goose Down
DROP TABLE phd_deliverables;
