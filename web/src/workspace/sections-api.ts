// A course's outline (M2-T02): sections and one level of chapters (backend:
// internal/courses/sections.go, docs/specs/courses.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export interface Section {
  id: string
  parent_id: string | null
  title: string
  position: number
  updated_at: string
  /** How many items it holds (M2-T03). */
  items: number
  /** A section's chapters, in order (absent on a chapter). */
  chapters?: Section[]
}

export const sectionsKey = (courseId: string) => ['courses', 'sections', courseId] as const

export const sectionsQuery = (courseId: string) =>
  queryOptions({
    queryKey: sectionsKey(courseId),
    queryFn: async ({ signal }) => (await api.get<{ sections: Section[] }>(`/app/courses/${encodeURIComponent(courseId)}/sections`, { signal })).sections,
  })

const base = (courseId: string) => `/app/courses/${encodeURIComponent(courseId)}/sections`

export async function createSection(qc: QueryClient, courseId: string, title: string, parentId: string | null) {
  await api.post(base(courseId), { title, parent_id: parentId ?? undefined })
  await qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
}

export async function renameSection(qc: QueryClient, courseId: string, id: string, title: string) {
  await api.put(`${base(courseId)}/${encodeURIComponent(id)}`, { title })
  await qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
}

/** Moves one sibling up or down: the whole order is sent, as the server wants exactly the siblings. */
export async function moveSection(qc: QueryClient, courseId: string, siblings: Section[], id: string, by: -1 | 1) {
  const ids = siblings.map((s) => s.id)
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  const { sections } = await api.put<{ sections: Section[] }>(`${base(courseId)}/order`, { parent_id: siblings[0]!.parent_id, ids })
  qc.setQueryData(sectionsKey(courseId), sections)
}

export async function deleteSection(qc: QueryClient, courseId: string, id: string) {
  await api.delete(`${base(courseId)}/${encodeURIComponent(id)}`)
  await qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
}

/** A class that released a section (or one of its chapters), in any of the professor's orgs (M2-T06). */
export interface ReleasingClass {
  class_id: string
  title: string
  org_name: string
}

export const sectionReleasesQuery = (courseId: string, sectionId: string) =>
  queryOptions({
    queryKey: ['courses', 'sections', courseId, sectionId, 'releases'] as const,
    queryFn: async ({ signal }) =>
      (await api.get<{ classes: ReleasingClass[] }>(`${base(courseId)}/${encodeURIComponent(sectionId)}/releases`, { signal })).classes,
  })

/** What a copy created (M2-T09); files are shared with the source, not duplicated. */
export interface Copied {
  sections: number
  chapters: number
  items: number
  files: number
}

/**
 * Copies sections and chapters of another of the professor's courses to the end of this one (M2-T09).
 * A section comes with its chapters; a chapter picked alone becomes a section.
 */
export async function copySections(qc: QueryClient, courseId: string, sourceId: string, ids: string[]): Promise<Copied> {
  const { sections, copied } = await api.post<{ sections: Section[]; copied: Copied }>(`${base(courseId)}/copy`, { source_id: sourceId, section_ids: ids })
  qc.setQueryData(sectionsKey(courseId), sections)
  return copied
}
