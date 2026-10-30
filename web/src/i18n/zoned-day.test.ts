import { zonedDayStart } from './format'

test('a day starts at its zone midnight, across DST changes', () => {
  expect(zonedDayStart('2026-10-01', 'Africa/Casablanca')?.toISOString()).toBe('2026-09-30T23:00:00.000Z')
  expect(zonedDayStart('2026-03-29', 'Europe/Paris')?.toISOString()).toBe('2026-03-28T23:00:00.000Z')
  expect(zonedDayStart('2026-03-29', 'Europe/Paris', 1)?.toISOString()).toBe('2026-03-29T22:00:00.000Z')
  expect(zonedDayStart('2026-12-31', 'UTC', 1)?.toISOString()).toBe('2027-01-01T00:00:00.000Z')
  expect(zonedDayStart('31/12/2026', 'UTC')).toBeUndefined()
})
