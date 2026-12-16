// A class's official list (roster) imported from CSV or XLSX (backend:
// internal/roster, docs/specs/roster.md): upload, map columns, preview, commit.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import type { GroupKind } from './class-members-api'
import { memberKeys } from './class-members-api'
import { overviewKey } from './overview-api'

/** The server's roster file rules (files.RosterTypes, RosterMaxBytes). */
export const ROSTER_TYPES = ['csv', 'xlsx']
export const ROSTER_MAX_BYTES = 2 << 20

/** Which columns (zero-based) hold each field; the name may join up to 3 columns. */
export interface RosterMapping {
  institutional_id: number | null
  name: number[]
  /** The Arabic-script name, 0 to 3 columns joined like `name`; a column is in one name only (else `400 invalid_mapping`). */
  name_ar: number[]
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
  | 'invalid_name_ar'
  | 'name_ar_not_arabic'

export interface PreviewRow {
  line: number
  institutional_id: string
  name: string
  email: string
  groups: Partial<Record<GroupKind, string>>
  status: 'new' | 'update' | 'error'
  errors: RowError[]
  /** Already an active member of the class (UX4-T03s). */
  enrolled?: boolean
  /** A new row that looks like an existing entry (same ID up to punctuation, or same name): to check. */
  near_match?: boolean
}

/** A group the file names; `exists` false: the commit creates it (with create_groups). */
export interface PreviewGroup {
  kind: GroupKind
  name: string
  exists?: boolean
  /** How many rows to import name it. */
  students?: number
}

/** Someone the file leaves out; the preview lists at most 200 of `summary.absent`. */
export interface AbsentPerson {
  entry_id: string | null
  member_id: string | null
  institutional_id: string | null
  name: string
  alt_name?: string | null
}

export interface PreviewSummary {
  already_enrolled: number
  new: number
  to_check: number
  absent: number
  /** The new rows `invite_new` would mail now (caps applied). */
  invitable: number
}

export interface RosterPreview {
  rows: PreviewRow[]
  counts: { new: number; update: number; error: number }
  unknown_groups: PreviewGroup[]
  summary: PreviewSummary
  absent: AbsentPerson[]
}

export interface RosterSummary {
  created: number
  updated: number
  skipped: number
  groups_created: number
  removed?: number
  removed_members?: number
  invited?: number
  not_invited?: number
  invite_cap_reached?: boolean
}

/** What the professor opted into for this import (all off by default). */
export interface CommitOptions {
  createGroups: boolean
  inviteNew: boolean
  removeAbsent: boolean
  /** The preview's `summary.absent`: required by the server with removeAbsent. */
  expectedAbsent: number
}

export interface RosterEntry {
  id: string
  institutional_id: string | null
  name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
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

/** The server's rules for a photo of a printed list (files.RosterPhotoTypes, RosterPhotoMaxBytes). */
export const ROSTER_PHOTO_TYPES = ['png', 'jpg', 'jpeg', 'webp']
export const ROSTER_PHOTO_MAX_BYTES = 10 << 20

/** One student read from a photo of a printed list; every field may be empty. */
export interface PhotoStudent {
  institutional_id: string
  last_name: string
  first_name: string
  name_ar: string
  email: string
  group: string
}

/** The longest side of the photo sent: enough to read a page, well under the size cap. */
const MAX_SIDE = 2400

/** The photo as a JPEG at most MAX_SIDE wide or high; the original when the browser cannot draw it. */
export async function shrinkPhoto(file: File): Promise<File> {
  try {
    const img = await createImageBitmap(file)
    const scale = Math.min(1, MAX_SIDE / Math.max(img.width, img.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(img.width * scale)
    canvas.height = Math.round(img.height * scale)
    const g = canvas.getContext('2d')
    if (!g) return file
    g.drawImage(img, 0, 0, canvas.width, canvas.height)
    img.close()
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, 'image/jpeg', 0.85))
    return blob ? new File([blob], 'liste.jpg', { type: 'image/jpeg' }) : file
  } catch {
    return file
  }
}

/** Uploads the photo and starts the AI reading; resolves to the request to follow. */
export async function startPhotoRead(classId: string, provider: string, photo: File): Promise<{ id: string }> {
  const f = await uploadFile({ purpose: 'roster_photo', file: photo })
  return api.post<{ id: string }>(`${base(classId)}/ai/roster-photo`, { provider, file_id: f.id })
}

/** A cell, quoted when it holds a separator, a quote or a line break. */
const cell = (v: string) => (/[",\r\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v)

/**
 * The checked rows as the CSV the import reads, with headers its column
 * guess knows (Code, Nom, Prénom, the Arabic name, Email, Groupe); a column
 * nobody filled is left out, and so is a row left empty.
 */
export function photoCsv(rows: PhotoStudent[]): string {
  const cols: [keyof PhotoStudent, string][] = [
    ['institutional_id', 'Code'],
    ['last_name', 'Nom'],
    ['first_name', 'Prénom'],
    ['name_ar', 'الاسم الكامل'],
    ['email', 'Email'],
    ['group', 'Groupe'],
  ]
  const kept = rows
    .map((r) => Object.fromEntries(cols.map(([k]) => [k, r[k].replace(/\s+/g, ' ').trim()])) as unknown as PhotoStudent)
    .filter((r) => cols.some(([k]) => r[k] !== ''))
  const used = cols.filter(([k]) => kept.some((r) => r[k] !== ''))
  return [used.map(([, h]) => h), ...kept.map((r) => used.map(([k]) => r[k]))].map((l) => l.map(cell).join(',')).join('\r\n') + '\r\n'
}

/** The same draft as an uploaded file makes, from a CSV built here. */
export const startInlineImport = async (classId: string, csv: string, fileName: string) =>
  (await api.post<{ import: RosterImport }>(`${base(classId)}/roster-imports/inline`, { csv, file_name: fileName })).import

const importPath = (classId: string, importId: string) => `${base(classId)}/roster-imports/${encodeURIComponent(importId)}`

export const previewImport = async (classId: string, importId: string, mapping: RosterMapping) =>
  (await api.post<{ preview: RosterPreview }>(`${importPath(classId, importId)}/preview`, { mapping })).preview

export async function commitImport(qc: QueryClient, classId: string, importId: string, mapping: RosterMapping, o: CommitOptions) {
  const { summary } = await api.post<{ summary: RosterSummary }>(`${importPath(classId, importId)}/commit`, {
    mapping,
    create_groups: o.createGroups,
    invite_new: o.inviteNew,
    remove_absent: o.removeAbsent,
    // Only with the removal: the server compares it with what it recomputes.
    ...(o.removeAbsent ? { expected_absent: o.expectedAbsent } : {}),
  })
  await Promise.all([
    qc.invalidateQueries({ queryKey: rosterKeys.list(classId) }),
    // The students list (a removal), the groups, the matches and the class overview all read this.
    qc.invalidateQueries({ queryKey: memberKeys.members(classId) }),
    qc.invalidateQueries({ queryKey: memberKeys.groups(classId) }),
    qc.invalidateQueries({ queryKey: matchKeys.matches(classId) }),
    qc.invalidateQueries({ queryKey: overviewKey(classId) }),
  ])
  return summary
}

export const discardImport = (classId: string, importId: string) => api.post(`${importPath(classId, importId)}/discard`)

// Roster matching and ID reviews (M1-T09; backend internal/roster/match.go).

export interface MatchMember {
  id: string
  account_id: string
  display_name: string
  alt_name?: string | null
  email: string
  institutional_id: string | null
  institutional_email: string | null
}

export interface Match {
  member: MatchMember
  entry: { id: string; name: string; alt_name?: string | null; institutional_id: string | null; email: string | null; groups: RosterEntry['groups'] }
  by: 'id' | 'email'
}

export interface IdentityReview {
  id: string
  member_id: string
  account_id: string
  display_name: string
  alt_name?: string | null
  email: string
  old_institutional_id: string
  /** null: the student asks to remove the ID. */
  new_institutional_id: string | null
  created_at: string
}

export const matchKeys = {
  matches: (classId: string) => ['classes', 'matches', classId] as const,
  reviews: (classId: string) => ['classes', 'identity-reviews', classId] as const,
}

export const matchesQuery = (classId: string) =>
  queryOptions({
    queryKey: matchKeys.matches(classId),
    queryFn: ({ signal }) => api.get<{ matches: Match[]; unmatched: MatchMember[]; truncated: boolean }>(`${base(classId)}/matches`, { signal }),
  })

export const reviewsQuery = (classId: string) =>
  queryOptions({
    queryKey: matchKeys.reviews(classId),
    queryFn: async ({ signal }) => (await api.get<{ reviews: IdentityReview[] }>(`${base(classId)}/identity-reviews`, { signal })).reviews,
  })

/** Confirms a suggestion: the entry is claimed and its groups become the student's. */
export async function confirmMatch(qc: QueryClient, classId: string, memberId: string, entryId: string) {
  await api.post(`${base(classId)}/matches/confirm`, { member_id: memberId, entry_id: entryId })
  await Promise.all([
    qc.invalidateQueries({ queryKey: matchKeys.matches(classId) }),
    qc.invalidateQueries({ queryKey: rosterKeys.list(classId) }),
    qc.invalidateQueries({ queryKey: memberKeys.groups(classId) }),
    qc.invalidateQueries({ queryKey: memberKeys.members(classId) }),
  ])
}

/** Decides the request as shown (its created_at: 409 review_changed if the student asked again since). */
export async function decideReview(qc: QueryClient, classId: string, review: IdentityReview, decision: 'approve' | 'reject') {
  await api.post(`${base(classId)}/identity-reviews/${encodeURIComponent(review.id)}/${decision}`, { created_at: review.created_at })
  await Promise.all([qc.invalidateQueries({ queryKey: matchKeys.reviews(classId) }), qc.invalidateQueries({ queryKey: matchKeys.matches(classId) })])
}
