import { expect, test } from 'vitest'
import { DEFAULT_PINNED, resolvePinned, sectionSummary } from './class-sections'

test('resolvePinned keeps four distinct known sections and falls back to the default otherwise', () => {
  expect(resolvePinned(['grades', 'labs', 'quizzes', 'materials'])).toEqual(['grades', 'labs', 'quizzes', 'materials'])
  for (const bad of [null, undefined, [], ['overview'], ['overview', 'overview', 'labs', 'grades'], ['overview', 'labs', 'grades', 'settings'], ['a', 'b', 'c', 'd']]) {
    expect(resolvePinned(bad)).toEqual([...DEFAULT_PINNED])
  }
})

test('sectionSummary has a figure only where the overview counts have one', () => {
  const counts = { unread: 0, students: 0, pending_requests: 0, to_grade: 0, materials: 0, quizzes: 0, assignments: 3, labs: 0, drafts: 0 }
  expect(sectionSummary('discussion', counts)).toBeNull()
  expect(sectionSummary('assignments', counts)).toEqual({ key: 'class.sections.sum.assignments', count: 3 })
  expect(sectionSummary('assignments', { ...counts, to_grade: 2 })).toEqual({ key: 'class.sections.sum.toGrade', count: 2 })
  for (const id of ['announcements', 'attendance', 'grades'] as const) expect(sectionSummary(id, counts)).toBeNull()
})
