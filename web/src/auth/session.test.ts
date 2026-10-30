import { homePath, safeReturnTo } from './session'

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
