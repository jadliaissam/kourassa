// A class's release settings (M2-T06; backend: internal/materials,
// docs/specs/materials.md): for each section and chapter of its course,
// hidden, visible now, or opening on a date in the org's time zone.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export type ReleaseMode = 'hidden' | 'visible' | 'scheduled'

export interface Release {
  mode: ReleaseMode
  opens_at: string | null
  released_at: string | null
}

export interface MaterialNode {
  id: string
  title: string
  items: number
  release: Release
  /** Whether the students see it now (a chapter needs its section). */
  visible: boolean
  chapters?: MaterialNode[]
}

export const materialsKey = (classId: string) => ['classes', 'materials', classId] as const

export const materialsQuery = (classId: string) =>
  queryOptions({
    queryKey: materialsKey(classId),
    queryFn: async ({ signal }) =>
      await api.get<{ course_id: string; sections: MaterialNode[] }>(`/app/classes/${encodeURIComponent(classId)}/materials`, { signal }),
  })

/** Sets a section's release; opensAt is a local "YYYY-MM-DDTHH:MM" in the org's zone. */
export async function setRelease(qc: QueryClient, classId: string, sectionId: string, mode: ReleaseMode, opensAt?: string) {
  await api.put(`/app/classes/${encodeURIComponent(classId)}/materials/${encodeURIComponent(sectionId)}`, {
    mode,
    opens_at: mode === 'scheduled' ? opensAt : undefined,
  })
  await qc.invalidateQueries({ queryKey: materialsKey(classId) })
}

// Progress for the professor (M2-T08): item_progress counted over the
// class's current students, and one student's done items among the released
// ones.

export type ItemKind = 'page' | 'file' | 'video' | 'link'

export interface ItemCount {
  id: string
  section_id: string
  kind: ItemKind
  title: string
  /** How many of the class's active students marked it done. */
  done: number
}

export interface ClassProgress {
  students: number
  items: ItemCount[]
}

/** The prefix of a class's progress queries (the counts and each student's). */
export const progressKey = (classId: string) => ['classes', 'progress', classId] as const

export const classProgressQuery = (classId: string) =>
  queryOptions({
    queryKey: progressKey(classId),
    queryFn: async ({ signal }) => await api.get<ClassProgress>(`/app/classes/${encodeURIComponent(classId)}/progress`, { signal }),
  })

export interface MemberItem {
  id: string
  section_id: string
  section_title: string
  kind: ItemKind
  title: string
  done_at: string | null
}

export interface MemberProgress {
  /** Released items (what the students see now). */
  released: number
  done: number
  items: MemberItem[]
}

export const memberProgressQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: [...progressKey(classId), 'members', memberId] as const,
    queryFn: async ({ signal }) =>
      await api.get<MemberProgress>(`/app/classes/${encodeURIComponent(classId)}/members/${encodeURIComponent(memberId)}/progress`, { signal }),
  })
