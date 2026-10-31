// A class's official list (roster) imported from CSV or XLSX (backend:
// internal/roster, docs/specs/roster.md): upload, map columns, preview, commit.
import { infiniteQueryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import type { GroupKind } from './class-members-api'
import { memberKeys } from './class-members-api'

/** The server's roster file rules (files.RosterTypes, RosterMaxBytes). */
export const ROSTER_TYPES = ['csv', 'xlsx']
export const ROSTER_MAX_BYTES = 2 << 20

/** Which columns (zero-based) hold each field; the name may join up to 3 columns. */
export interface RosterMapping {
  institutional_id: number | null
  name: number[]
  email: number | null
  cours: number | null
  td: number | null
  tp: number | null
}

export interface RosterImport {
  id: string
  file_name: string
  headers: string[]
  row_count: number
  sample: string[][]
  /** Suggested from the headers. */
  mapping: RosterMapping
}

export type RowError =
  | 'missing_name'
  | 'name_too_long'
  | 'missing_key'
  | 'invalid_id'
  | 'invalid_email'
  | 'group_too_long'
  | 'duplicate_id'
  | 'duplicate_email'
  | 'conflicting_entry'

export interface PreviewRow {
  line: number
  institutional_id: string
  name: string
  email: string
  groups: Partial<Record<GroupKind, string>>
  status: 'new' | 'update' | 'error'
  errors: RowError[]
}

export interface RosterPreview {
  rows: PreviewRow[]
  counts: { new: number; update: number; error: number }
  unknown_groups: { kind: GroupKind; name: string }[]
}

export interface RosterSummary {
  created: number
  updated: number
  skipped: number
  groups_created: number
}

export interface RosterEntry {
  id: string
  institutional_id: string | null
  name: string
  email: string | null
  claimed: boolean
  groups: { id: string; kind: GroupKind; name: string }[]
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

export const rosterKeys = { list: (classId: string) => ['classes', 'roster', classId] as const }

export const rosterQuery = (classId: string) =>
  infiniteQueryOptions({
    queryKey: rosterKeys.list(classId),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ entries: RosterEntry[]; next: string; total: number; claimed: number }>(
        `${base(classId)}/roster${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

/** Uploads the file to the bucket, then has the API parse it into a draft import. */
export async function startImport(classId: string, file: File): Promise<RosterImport> {
  const f = await uploadFile({ purpose: 'roster', file })
  return (await api.post<{ import: RosterImport }>(`${base(classId)}/roster-imports`, { file_id: f.id })).import
}

const importPath = (classId: string, importId: string) => `${base(classId)}/roster-imports/${encodeURIComponent(importId)}`

export const previewImport = async (classId: string, importId: string, mapping: RosterMapping) =>
  (await api.post<{ preview: RosterPreview }>(`${importPath(classId, importId)}/preview`, { mapping })).preview

export async function commitImport(qc: QueryClient, classId: string, importId: string, mapping: RosterMapping, createGroups: boolean) {
  const { summary } = await api.post<{ summary: RosterSummary }>(`${importPath(classId, importId)}/commit`, { mapping, create_groups: createGroups })
  await Promise.all([qc.invalidateQueries({ queryKey: rosterKeys.list(classId) }), qc.invalidateQueries({ queryKey: memberKeys.groups(classId) })])
  return summary
}

export const discardImport = (classId: string, importId: string) => api.post(`${importPath(classId, importId)}/discard`)
