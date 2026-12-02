import { QueryClient } from '@tanstack/react-query'
import { apiError, fakeApi, json } from '../test/fakeApi'
import {
  hitHref,
  isInvalidQuery,
  queryLength,
  resultOptions,
  searchable,
  searchPagePath,
  searchQuery,
  type ClassHit,
  type LabHit,
  type MaterialHit,
  type SearchResult,
  type StudentHit,
  type WorkHit,
} from './search-api'
import { ApiError } from '../api/client'

const student: StudentHit = { id: 'm1', name: 'Salma Bennani', email: 's@etu.test', institutional_id: null, class_id: 'k1', class_title: 'L3', class_archived: false, alt_name: null }
const work: WorkHit = { id: 'w1', title: 'Devoir', state: 'open', class_id: 'k1', class_title: 'L3', class_archived: false }
const lab: LabHit = { ...work, id: 'l1', kind: 'normal' }
const page: MaterialHit = { id: 'i1', title: 'Tri', kind: 'page', course_id: 'c1', course_title: 'Algo', section_id: 's1', section_title: 'Tris' }
const klass: ClassHit = { id: 'k9', title: 'L3 Algo', archived: false, course_title: null }

describe('hitHref', () => {
  test('every kind opens its page under /workspace/$orgId', () => {
    expect(hitHref('o1', 'students', student)).toBe('/workspace/o1/classes/k1/students/m1')
    expect(hitHref('o1', 'assignments', work)).toBe('/workspace/o1/classes/k1/assignments/w1')
    expect(hitHref('o1', 'quizzes', { ...work, id: 'q1' })).toBe('/workspace/o1/classes/k1/quizzes/q1')
    expect(hitHref('o1', 'labs', lab)).toBe('/workspace/o1/classes/k1/labs/l1')
    expect(hitHref('o1', 'classes', klass)).toBe('/workspace/o1/classes/k9')
  })

  test('a page or a video opens its item, a link opens its course (links have no item page)', () => {
    expect(hitHref('o1', 'materials', page)).toBe('/workspace/o1/courses/c1/items/i1')
    expect(hitHref('o1', 'materials', { ...page, kind: 'video' })).toBe('/workspace/o1/courses/c1/items/i1')
    expect(hitHref('o1', 'materials', { ...page, kind: 'link' })).toBe('/workspace/o1/courses/c1')
  })

  test('ids are encoded in the path', () => {
    expect(hitHref('o/1', 'classes', { ...klass, id: 'a b?' })).toBe('/workspace/o%2F1/classes/a%20b%3F')
  })

  test('the search page of an org', () => {
    expect(searchPagePath('o1')).toBe('/workspace/o1/search')
  })
})

describe('the minimum length', () => {
  test('counts code points of the trimmed text, as the server does', () => {
    expect(queryLength('  ab ')).toBe(2)
    expect(queryLength('abc')).toBe(3)
    // An astral letter is one character, not two.
    expect(queryLength('𝒜𝒜')).toBe(2)
    expect(searchable('𝒜𝒜')).toBe(false)
    expect(searchable('tri')).toBe(true)
    expect(searchable('  tr  ')).toBe(false)
  })
})

describe('resultOptions', () => {
  const result: SearchResult = { q: 'x', students: [student], assignments: [work], quizzes: [], labs: [lab], materials: [page], classes: [klass] }

  test('flattens the groups in the answer order, each with its link', () => {
    expect(resultOptions('o1', result).map((o) => [o.kind, o.hit.id, o.href])).toEqual([
      ['students', 'm1', '/workspace/o1/classes/k1/students/m1'],
      ['assignments', 'w1', '/workspace/o1/classes/k1/assignments/w1'],
      ['labs', 'l1', '/workspace/o1/classes/k1/labs/l1'],
      ['materials', 'i1', '/workspace/o1/courses/c1/items/i1'],
      ['classes', 'k9', '/workspace/o1/classes/k9'],
    ])
    expect(resultOptions('o1', null)).toEqual([])
  })
})

describe('searchQuery', () => {
  const run = (q: string) => new QueryClient().fetchQuery({ ...searchQuery('o1', q), staleTime: 0 })

  test('asks the org\'s search with the text, encoded', async () => {
    const result: SearchResult = { q: 'a&b', students: [], assignments: [], quizzes: [], labs: [], materials: [], classes: [] }
    const api = fakeApi({ routes: { 'GET /app/orgs/o1/search': () => json(200, result) } })
    expect(await run('a&b')).toEqual(result)
    expect(String(api.fetchMock.mock.calls[0]![0])).toBe('/app/orgs/o1/search?q=a%26b')
  })

  test('the server\'s q_too_short is a state (null), not an error', async () => {
    fakeApi({ routes: { 'GET /app/orgs/o1/search': () => apiError(400, 'q_too_short') } })
    expect(await run('ab​')).toBeNull()
  })

  test('any other refusal is an error; too long and invalid texts are told apart', async () => {
    fakeApi({ routes: { 'GET /app/orgs/o1/search': () => apiError(404, 'not_found') } })
    await expect(run('tri')).rejects.toMatchObject({ status: 404 })
    expect(isInvalidQuery(new ApiError(400, 'q_too_long', ''))).toBe(true)
    expect(isInvalidQuery(new ApiError(400, 'invalid_q', ''))).toBe(true)
    expect(isInvalidQuery(new ApiError(404, 'not_found', ''))).toBe(false)
    expect(isInvalidQuery(new Error('x'))).toBe(false)
  })
})
