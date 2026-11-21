import { countStudents, inGroup, matchesFilters, NO_FILTERS, sortStudents, type StudentRow } from './students-api'

// FIXTURES FOR UX4-T01s FIELDS: attendance_pct, average and institutional_id
// are not served yet (the adapter leaves them null); these rows stand in for
// the roster read once it lands. Re-check against its real shape then.
const row = (id: string, name: string, over: Partial<StudentRow> = {}): StudentRow => ({
  id,
  display_name: name,
  email: `${id}@uh2.ma`,
  institutional_id: null,
  groups: [],
  muted: false,
  matched: null,
  attendance_pct: null,
  average: null,
  participation: null,
  ...over,
})

const td1 = { id: 'td1', kind: 'td' as const, name: 'TD1' }
const tp1 = { id: 'tp1', kind: 'tp' as const, name: 'TP1' }
const rows = [
  row('a', 'Achraf Naciri', { attendance_pct: 44, average: 6.8, institutional_id: 'R13001026', matched: false, groups: [td1] }),
  row('b', 'Éloïse Benali', { attendance_pct: 94, average: 14.1, groups: [td1, tp1], muted: true, participation: 5 }),
  row('c', 'Anas Zniber', { attendance_pct: 69.9, average: 10, groups: [tp1], matched: true, participation: -1 }),
  row('d', 'Douae Idrissi'),
]

test('the group filter: one group, or the students without a group of a kind', () => {
  expect(rows.filter((r) => inGroup(r, 'td1')).map((r) => r.id)).toEqual(['a', 'b'])
  expect(rows.filter((r) => inGroup(r, 'no-kind:tp')).map((r) => r.id)).toEqual(['a', 'd'])
  expect(rows.filter((r) => inGroup(r, 'all'))).toHaveLength(4)
})

test('the chips: under 70 % and under 10 never match a missing figure; unmatched needs an official list', () => {
  const ids = (f: Partial<typeof NO_FILTERS>) => rows.filter((r) => matchesFilters(r, { ...NO_FILTERS, ...f }, new Set())).map((r) => r.id)
  expect(ids({ attendanceLow: true })).toEqual(['a', 'c'])
  expect(ids({ averageLow: true })).toEqual(['a'])
  expect(ids({ muted: true })).toEqual(['b'])
  expect(ids({ unmatched: true })).toEqual(['a'])
  expect(ids({ muted: true, attendanceLow: true })).toEqual([])
  expect(rows.filter((r) => matchesFilters(r, { ...NO_FILTERS, atRisk: true }, new Set(['d']))).map((r) => r.id)).toEqual(['d'])
})

test('the search ignores case and accents and reads the name, e-mail and institutional id', () => {
  const ids = (q: string) => rows.filter((r) => matchesFilters(r, { ...NO_FILTERS, q }, new Set())).map((r) => r.id)
  expect(ids('eloise')).toEqual(['b'])
  expect(ids('R13001026')).toEqual(['a'])
  expect(ids('c@uh2')).toEqual(['c'])
  expect(ids('  zniber ')).toEqual(['c'])
})

test('sorting: by name both ways; a figure puts the missing ones last whichever the direction', () => {
  expect(sortStudents(rows, { key: 'name', direction: 'asc' }).map((r) => r.id)).toEqual(['a', 'c', 'd', 'b'])
  expect(sortStudents(rows, { key: 'name', direction: 'desc' }).map((r) => r.id)).toEqual(['b', 'd', 'c', 'a'])
  expect(sortStudents(rows, { key: 'attendance', direction: 'asc' }).map((r) => r.id)).toEqual(['a', 'c', 'b', 'd'])
  expect(sortStudents(rows, { key: 'attendance', direction: 'desc' }).map((r) => r.id)).toEqual(['b', 'c', 'a', 'd'])
  expect(sortStudents(rows, { key: 'points', direction: 'desc' }).map((r) => r.id)).toEqual(['b', 'c', 'a', 'd'])
})

test('the counts cover the whole class', () => {
  expect(countStudents(rows, new Set(['a']))).toEqual({
    all: 4,
    noKind: { cours: 4, td: 2, tp: 2 },
    muted: 1,
    attendanceLow: 2,
    averageLow: 1,
    unmatched: 1,
    atRisk: 1,
  })
})
