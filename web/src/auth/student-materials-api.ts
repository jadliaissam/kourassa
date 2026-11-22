// The student materials reader (M2-T07; backend: internal/materials/student.go,
// docs/specs/materials.md): the released sections and chapters of a class's
// course, one item, and "done" per item. Live: content.released,
// content.hidden and content.updated (M2-T10a: the professor edited the
// course) on the class: topic refetch what the student reads.
import { engagementKeys } from '../engagement/engagement-event'
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { materialsKey } from '../workspace/materials-api'
import { events } from '../realtime/registry'
import { myClassesKey, mySyllabusQuery } from './student-classes-api'

export type StudentItemKind = 'page' | 'link' | 'file' | 'video'

export interface StudentFile {
  id: string
  name: string
  mime: string
  size: number
  url: string
}

export interface StudentItem {
  id: string
  kind: StudentItemKind
  title: string
  url: string | null
  file: StudentFile | null
  done: boolean
  /** Marking it done opens more of the course (M10-T06b); what it opens is not said. */
  unlocks?: boolean
  /** One item's answer only (a page). */
  body_md?: string
  section?: string
}

export interface StudentSection {
  id: string
  title: string
  items: StudentItem[]
  chapters?: StudentSection[]
}

const enc = encodeURIComponent

/** Under the student's classes: membership.changed refetches them too. */
export const myMaterialsKey = (classId: string) => [...myClassesKey, classId, 'materials'] as const

export const myMaterialsQuery = (classId: string) =>
  queryOptions({
    queryKey: myMaterialsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ sections: StudentSection[] }>(`/app/me/classes/${enc(classId)}/materials`, { signal })).sections,
  })

export const myItemQuery = (classId: string, itemId: string) =>
  queryOptions({
    queryKey: [...myMaterialsKey(classId), 'item', itemId],
    queryFn: async ({ signal }) => (await api.get<{ item: StudentItem }>(`/app/me/classes/${enc(classId)}/items/${enc(itemId)}`, { signal })).item,
  })

function patchDone(sections: StudentSection[] | undefined, itemId: string, done: boolean): StudentSection[] | undefined {
  if (!sections) return sections
  const walk = (s: StudentSection): StudentSection => ({
    ...s,
    items: s.items.map((i) => (i.id === itemId ? { ...i, done } : i)),
    chapters: s.chapters?.map(walk),
  })
  return sections.map(walk)
}

function findItem(sections: StudentSection[] | undefined, itemId: string): StudentItem | undefined {
  for (const s of sections ?? []) {
    const hit = s.items.find((i) => i.id === itemId) ?? findItem(s.chapters, itemId)
    if (hit) return hit
  }
  return undefined
}

/** Marks an item done (or not); the cache follows at once, and back on an error. */
export async function setItemDone(qc: QueryClient, classId: string, itemId: string, done: boolean): Promise<void> {
  const key = myMaterialsKey(classId)
  const itemKey = myItemQuery(classId, itemId).queryKey
  const before = qc.getQueryData<StudentSection[]>(key)
  const beforeItem = qc.getQueryData<StudentItem>(itemKey)
  qc.setQueryData<StudentSection[]>(key, (s) => patchDone(s, itemId, done))
  qc.setQueryData<StudentItem>(itemKey, (i) => (i ? { ...i, done } : i))
  try {
    await api.put(`/app/me/classes/${enc(classId)}/items/${enc(itemId)}/done`, { done })
    // The class's points count the items done (M11): the strip on this page follows.
    void qc.invalidateQueries({ queryKey: engagementKeys.mine(classId) })
    // A prerequisite opens (or closes) sections for this student: read the outline again, never patch it.
    if (findItem(before, itemId)?.unlocks) void qc.invalidateQueries({ queryKey: key })
  } catch (err) {
    qc.setQueryData(key, before)
    qc.setQueryData(itemKey, beforeItem)
    throw err
  }
}

// A section appeared or disappeared for the class's students: refetch the
// whole outline and any open item (a hidden one becomes not found), never a
// patch from the payload (M10-T06a: a prerequisite moved to a later date
// closes its dependents without an event of their own). The event comes on
// the class topic, or (an after_item section opening for this student alone)
// on the student's user topic with the class id in its payload.
const classOf = (event: { topic: string; data?: unknown }): string | undefined => {
  if (event.topic.startsWith('class:')) return event.topic.slice('class:'.length)
  if (event.topic.startsWith('user:')) {
    const c = (event.data as { class?: unknown } | undefined)?.class
    return typeof c === 'string' && c !== '' ? c : undefined
  }
  return undefined
}
const refetch = (event: { topic: string; data?: unknown }, queryClient: QueryClient) => {
  const classId = classOf(event)
  if (classId) {
    void queryClient.invalidateQueries({ queryKey: myMaterialsKey(classId) })
    // The professor's Supports screen of the class (the overview, the not-finished list): one handler per
    // event type, so it refetches here too.
    void queryClient.invalidateQueries({ queryKey: materialsKey(classId) })
  }
}
// The professor edited the course (content.updated, empty payload): the
// outline, any open item and the syllabus refetch.
const refetchAll = (event: { topic: string }, queryClient: QueryClient) => {
  if (!event.topic.startsWith('class:')) return
  const classId = event.topic.slice('class:'.length)
  void queryClient.invalidateQueries({ queryKey: myMaterialsKey(classId) })
  void queryClient.invalidateQueries({ queryKey: mySyllabusQuery(classId).queryKey })
}
const offReleased = events.on('content.released', refetch)
const offHidden = events.on('content.hidden', refetch)
const offUpdated = events.on('content.updated', refetchAll)
import.meta.hot?.dispose(() => {
  offReleased()
  offHidden()
  offUpdated()
})
