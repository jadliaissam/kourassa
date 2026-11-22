// The students list's order, kept for the profile's previous / next arrows
// (UX4-T06; the server returns no neighbour ids). The list records the page it
// shows with the request that made it; the profile walks it and, at an edge,
// reads the neighbouring page with the same request. Per class, in the
// session's storage (a reload of the profile keeps its arrows).
import type { QueryClient } from '@tanstack/react-query'
import { studentsQuery, type StudentListParams } from './class-members-api'

export interface StudentsOrder {
  /** The request without its cursor. */
  params: StudentListParams
  /** The cursor of each page reached, the first being ''. */
  cursors: string[]
  /** 1-based page on show (the last of the block when `firstPage` is set), and the ids of its rows in order. */
  page: number
  /** Set when `ids` span several pages (the phone list's loaded block): the first of them. */
  firstPage?: number
  ids: string[]
  /** 1-based position of the page's first student, and the number matching. */
  from: number
  total: number
  /** The cursor of the next page, '' on the last. */
  next: string
}

const key = (classId: string) => `kourassa.students-order.${classId}`

export function rememberStudentsOrder(classId: string, order: StudentsOrder) {
  try {
    sessionStorage.setItem(key(classId), JSON.stringify(order))
  } catch {
    // Storage may be blocked: the arrows are simply absent.
  }
}

export function readStudentsOrder(classId: string): StudentsOrder | null {
  try {
    const raw = sessionStorage.getItem(key(classId))
    if (!raw) return null
    const o = JSON.parse(raw) as Partial<StudentsOrder>
    if (!o || !Array.isArray(o.ids) || !Array.isArray(o.cursors) || typeof o.page !== 'number' || typeof o.from !== 'number' || typeof o.total !== 'number' || !o.params) return null
    return { params: o.params, cursors: o.cursors, page: o.page, ...(typeof o.firstPage === 'number' ? { firstPage: o.firstPage } : {}), ids: o.ids, from: o.from, total: o.total, next: o.next ?? '' }
  } catch {
    return null
  }
}

/** Where a student stands in the kept order: the 1-based position and the total, or null when not in the page on record. */
export function positionOf(order: StudentsOrder | null, memberId: string): { position: number; total: number } | null {
  if (!order) return null
  const i = order.ids.indexOf(memberId)
  return i < 0 ? null : { position: order.from + i, total: order.total }
}

/**
 * The student before or after `memberId` in the kept order; null at either end
 * or when the student is not in it. At a page's edge the neighbouring page is
 * read (with the cursor kept for it) and becomes the page on record.
 */
export async function neighbour(qc: QueryClient, classId: string, memberId: string, dir: -1 | 1): Promise<string | null> {
  const order = readStudentsOrder(classId)
  const i = order ? order.ids.indexOf(memberId) : -1
  if (!order || i < 0) return null
  const j = i + dir
  if (j >= 0 && j < order.ids.length) return order.ids[j]!
  const page = dir === 1 ? order.page + 1 : (order.firstPage ?? order.page) - 1
  const cursor = dir === 1 ? order.next : order.cursors[page - 1]
  if (page < 1 || (dir === 1 && !order.next) || (dir === -1 && cursor === undefined)) return null
  const data = await qc.fetchQuery({ ...studentsQuery(classId, { ...order.params, cursor: cursor || undefined }), staleTime: 0 })
  if (data.students.length === 0) return null
  const cursors = dir === 1 ? [...order.cursors.slice(0, order.page), order.next] : order.cursors
  rememberStudentsOrder(classId, { params: order.params, cursors, page, ids: data.students.map((s) => s.id), from: data.from, total: data.total, next: data.next })
  return data.students[dir === 1 ? 0 : data.students.length - 1]!.id
}
