// A class's release settings (M2-T06; backend: internal/materials,
// docs/specs/materials.md): for each section and chapter of its course,
// hidden, visible now, or opening on a date in the org's time zone.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export type ReleaseMode = 'hidden' | 'visible' | 'scheduled' | 'after_item'

export interface Release {
  mode: ReleaseMode
  opens_at: string | null
  released_at: string | null
  /** `after_item` (M10-T06b): the item whose done mark opens it, and its title. */
  prerequisite_item_id?: string | null
  prerequisite_title?: string | null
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

/** What a release save sends besides the mode (a local "YYYY-MM-DDTHH:MM" in the org's zone). */
export interface ReleaseInput {
  mode: ReleaseMode
  date?: string
  prerequisite?: string
}

/** Sets a section's release; `date` is a local "YYYY-MM-DDTHH:MM" in the org's zone (optional on `after_item`). */
export async function setRelease(qc: QueryClient, classId: string, sectionId: string, input: ReleaseInput) {
  await api.put(`/app/classes/${encodeURIComponent(classId)}/materials/${encodeURIComponent(sectionId)}`, {
    mode: input.mode,
    opens_at: input.mode === 'scheduled' || input.mode === 'after_item' ? input.date || undefined : undefined,
    prerequisite_item_id: input.mode === 'after_item' ? input.prerequisite : undefined,
  })
  await qc.invalidateQueries({ queryKey: materialsKey(classId) })
}

/** An item a section's release can wait for, under the section (or chapter) holding it. */
export interface Prerequisite {
  id: string
  title: string
  group: string
}

/**
 * The items a node can wait for (M10-T06b): those of the sections before it in
 * reading order (a section, then its chapters), and only where the class's
 * students will see them, as the server checks at save (a hidden one is
 * refused). `items` are the class's items by section id.
 */
export function prerequisitesFor(sections: MaterialNode[], items: Map<string, ItemCount[]>, nodeId: string): Prerequisite[] {
  const out: Prerequisite[] = []
  const open = (n: MaterialNode) => n.release.mode === 'visible' || n.release.mode === 'scheduled'
  for (const s of sections) {
    for (const n of [s, ...(s.chapters ?? [])]) {
      if (n.id === nodeId) return out
      if (!open(n) || (n !== s && !open(s))) continue
      for (const it of items.get(n.id) ?? []) out.push({ id: it.id, title: it.title, group: n.title })
    }
  }
  return out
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
