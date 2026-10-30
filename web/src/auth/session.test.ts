import { QueryClient } from '@tanstack/react-query'
import { ADMIN, PROFESSOR } from '../test/fakeApi'
import { homePath, meQuery, safeReturnTo, switchIdentity } from './session'

test('switching identity keeps only the exact /me query', () => {
  const qc = new QueryClient()
  qc.setQueryData(meQuery.queryKey, PROFESSOR)
  qc.setQueryData(['me', 'orgs'], [{ id: 'org-a' }])
  qc.setQueryData(['me', 'sessions'], [])
  qc.setQueryData(['admin', 'professors'], [])
  const me = qc.getQueryCache().find({ queryKey: meQuery.queryKey, exact: true })
  switchIdentity(qc, ADMIN)
  expect(qc.getQueryData(['me', 'orgs'])).toBeUndefined()
  expect(qc.getQueryData(['me', 'sessions'])).toBeUndefined()
  expect(qc.getQueryData(['admin', 'professors'])).toBeUndefined()
  expect(qc.getQueryData(meQuery.queryKey)).toEqual(ADMIN)
  // Updated in place: observers of /me keep following it.
  expect(qc.getQueryCache().find({ queryKey: meQuery.queryKey, exact: true })).toBe(me)
})

test.each(['/admin', '/admin/orgs?tab=2#x', '/home', '/'])('keeps the same-origin path %s', (v) => {
  expect(safeReturnTo(v)).toBe(v)
})

test.each([
  'https://evil.example/',
  '//evil.example/',
  '/\\evil.example',
  'admin',
  '',
  '/login',
  '/login?returnTo=/admin',
  '/adm\nin',
  42,
  undefined,
])('rejects %j', (v) => {
  expect(safeReturnTo(v)).toBeUndefined()
})

test('each role lands on its own home', () => {
  expect(homePath('platform_admin')).toBe('/admin')
  expect(homePath('professor')).toBe('/workspace')
  expect(homePath('student')).toBe('/home')
})
