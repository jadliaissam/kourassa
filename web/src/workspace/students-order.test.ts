import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { StudentList } from './class-members-api'
import { neighbour, positionOf, readStudentsOrder, rememberStudentsOrder, type StudentsOrder } from './students-order'

const ORDER: StudentsOrder = { params: { sort: 'name', limit: 3 }, cursors: ['', 'c2'], page: 2, ids: ['d', 'e', 'f'], from: 4, total: 9, next: 'c3' }
const page = (ids: string[], from: number, next = ''): StudentList => ({ students: ids.map((id) => ({ id })), next, total: 9, from }) as unknown as StudentList

let qc: QueryClient
let fetchQuery: ReturnType<typeof vi.spyOn>
beforeEach(() => {
  sessionStorage.clear()
  qc = new QueryClient()
  fetchQuery = vi.spyOn(qc, 'fetchQuery')
})
afterEach(() => vi.restoreAllMocks())

test('the order is kept per class and read back; a damaged record reads as none', () => {
  expect(readStudentsOrder('k')).toBeNull()
  rememberStudentsOrder('k', ORDER)
  expect(readStudentsOrder('k')).toEqual(ORDER)
  expect(readStudentsOrder('other')).toBeNull()
  sessionStorage.setItem('kourassa.students-order.k', '{bad')
  expect(readStudentsOrder('k')).toBeNull()
  sessionStorage.setItem('kourassa.students-order.k', JSON.stringify({ ids: 1 }))
  expect(readStudentsOrder('k')).toBeNull()
})

test('the position is the page offset plus the index; null outside the page', () => {
  expect(positionOf(ORDER, 'e')).toEqual({ position: 5, total: 9 })
  expect(positionOf(ORDER, 'zz')).toBeNull()
  expect(positionOf(null, 'e')).toBeNull()
})

test('inside the page the neighbour is read without a request', async () => {
  rememberStudentsOrder('k', ORDER)
  expect(await neighbour(qc, 'k', 'e', 1)).toBe('f')
  expect(await neighbour(qc, 'k', 'e', -1)).toBe('d')
  expect(fetchQuery).not.toHaveBeenCalled()
})

test('a student not in the kept page, or no record, has no neighbour', async () => {
  expect(await neighbour(qc, 'k', 'e', 1)).toBeNull()
  rememberStudentsOrder('k', ORDER)
  expect(await neighbour(qc, 'k', 'zz', 1)).toBeNull()
})

test('at the end of a page the next page is read with the kept cursor and becomes the page on record', async () => {
  rememberStudentsOrder('k', ORDER)
  fetchQuery.mockResolvedValue(page(['g', 'h', 'i'], 7))
  expect(await neighbour(qc, 'k', 'f', 1)).toBe('g')
  expect(readStudentsOrder('k')).toEqual({ params: ORDER.params, cursors: ['', 'c2', 'c3'], page: 3, ids: ['g', 'h', 'i'], from: 7, total: 9, next: '' })
  // The request carried the cursor of the next page.
  expect(fetchQuery.mock.calls[0]![0].queryKey).toEqual(expect.arrayContaining([expect.objectContaining({ cursor: 'c3', sort: 'name' })]))
})

test('at the start of a page the previous one is read with its cursor: its last student, the stack kept', async () => {
  rememberStudentsOrder('k', ORDER)
  fetchQuery.mockResolvedValue(page(['a', 'b', 'c'], 1, 'c2'))
  expect(await neighbour(qc, 'k', 'd', -1)).toBe('c')
  expect(readStudentsOrder('k')).toMatchObject({ page: 1, cursors: ['', 'c2'], ids: ['a', 'b', 'c'], from: 1, next: 'c2' })
  // The request had no cursor (the first page).
  expect(fetchQuery.mock.calls[0]![0].queryKey).toEqual(expect.arrayContaining([expect.not.objectContaining({ cursor: expect.anything() })]))
})

test('no next page (last page) and no page before the first: nothing is fetched', async () => {
  rememberStudentsOrder('k', { ...ORDER, next: '' })
  expect(await neighbour(qc, 'k', 'f', 1)).toBeNull()
  rememberStudentsOrder('k', { ...ORDER, page: 1, cursors: [''] })
  expect(await neighbour(qc, 'k', 'd', -1)).toBeNull()
  expect(fetchQuery).not.toHaveBeenCalled()
})

test('an empty neighbouring page gives no neighbour and leaves the record as it was', async () => {
  rememberStudentsOrder('k', ORDER)
  fetchQuery.mockResolvedValue(page([], 0))
  expect(await neighbour(qc, 'k', 'f', 1)).toBeNull()
  expect(readStudentsOrder('k')).toEqual(ORDER)
})
