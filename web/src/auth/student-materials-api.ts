// The student materials reader (M2-T07; backend: internal/materials/student.go,
// docs/specs/materials.md): the released sections and chapters of a class's
// course, one item, and "done" per item. Live: content.released,
// content.hidden and content.updated (M2-T10a: the professor edited the
// course) on the class: topic refetch what the student reads.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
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
  } catch (err) {
    qc.setQueryData(key, before)
    qc.setQueryData(itemKey, beforeItem)
    throw err
  }
}

// A section appeared or disappeared for the class's students: refetch the
// outline and any open item (a hidden one becomes not found).
const refetch = (event: { topic: string }, queryClient: QueryClient) => {
  if (!event.topic.startsWith('class:')) return
  void queryClient.invalidateQueries({ queryKey: myMaterialsKey(event.topic.slice('class:'.length)) })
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
