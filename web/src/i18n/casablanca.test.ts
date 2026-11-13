import { wallClock } from '../workspace/attendance-api'
import { createFormatters, zonedDayStart } from './format'

// Morocco's permanent UTC+0 (Round 105): right on an engine with older time zone data too.

describe('Morocco at UTC+0 for good from 2026-09-20 (tz 2026c), on any engine data', () => {
  const fr = createFormatters('fr', 'Africa/Casablanca')
  test('from the switch on, Casablanca reads UTC, also through Ramadan', () => {
    expect(fr.time('2026-11-13T12:00:00Z')).toBe('12:00')
    expect(fr.time('2027-02-20T08:30:00Z')).toBe('08:30')
    expect(fr.time('2026-09-20T01:00:00Z')).toBe('01:00')
    expect(wallClock('2026-12-01T08:00:00Z', 'Africa/Casablanca')).toBe('2026-12-01T08:00')
    expect(zonedDayStart('2026-12-01', 'Africa/Casablanca')?.toISOString()).toBe('2026-12-01T00:00:00.000Z')
  })
  test('before it, the old UTC+1', () => {
    expect(fr.time('2026-07-01T12:00:00Z')).toBe('13:00')
    expect(fr.time('2026-09-20T00:59:00Z')).toBe('01:59')
  })
  test('another zone is untouched', () => {
    expect(createFormatters('fr', 'Europe/Paris').time('2026-11-13T12:00:00Z')).toBe('13:00')
  })
})
