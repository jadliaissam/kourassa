import { NO_FILTERS, listParams, STUDENTS_PAGE_SIZE } from './students-api'

test('the default request is the name order, one page', () => {
  expect(listParams({ filters: NO_FILTERS, sort: { key: 'name', direction: 'asc' } })).toEqual({
    sort: 'name',
    dir: 'asc',
    limit: STUDENTS_PAGE_SIZE,
    low_attendance: false,
    low_average: false,
    muted: false,
    unmatched: false,
    flagged: false,
  })
})

test('each filter maps to the contract parameter; a group and a kind without a group are exclusive', () => {
  const sort = { key: 'attendance', direction: 'desc' } as const
  expect(listParams({ filters: { ...NO_FILTERS, group: 'g1', q: ' sal ', attendanceLow: true, averageLow: true, muted: true, unmatched: true, atRisk: true }, sort })).toEqual({
    sort: 'attendance',
    dir: 'desc',
    limit: STUDENTS_PAGE_SIZE,
    group: 'g1',
    q: 'sal',
    low_attendance: true,
    low_average: true,
    muted: true,
    unmatched: true,
    flagged: true,
  })
  const kind = listParams({ filters: { ...NO_FILTERS, group: 'no-kind:tp' }, sort })
  expect(kind.no_group).toBe('tp')
  expect(kind.group).toBeUndefined()
})
