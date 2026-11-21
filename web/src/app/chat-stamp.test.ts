import { expect, test } from 'vitest'
import { createFormatters } from '../i18n/format'
import { conversationStamp } from './chat-stamp'

// Thursday 19 Nov 2026, 10:00 in Casablanca (UTC+0).
const NOW = Date.parse('2026-11-19T10:00:00Z')
const fr = createFormatters('fr', 'Africa/Casablanca')
const ar = createFormatters('ar', 'Africa/Casablanca')

test('today shows the clock; yesterday "Hier" even under 24 hours; a few days the weekday; older a date', () => {
  expect(conversationStamp(fr, 'fr', 'Africa/Casablanca', '2026-11-19T08:24:00Z', NOW)).toBe('08:24')
  // 23:00 yesterday is 11 hours ago, still yesterday's calendar day.
  expect(conversationStamp(fr, 'fr', 'Africa/Casablanca', '2026-11-18T23:00:00Z', NOW)).toBe('Hier')
  expect(conversationStamp(fr, 'fr', 'Africa/Casablanca', '2026-11-17T09:00:00Z', NOW)).toBe('Mar.')
  expect(conversationStamp(fr, 'fr', 'Africa/Casablanca', '2026-10-01T09:00:00Z', NOW)).toMatch(/2026/)
  expect(conversationStamp(fr, 'fr', 'Africa/Casablanca', null, NOW)).toBe('')
})

test('the same in Arabic, and the day is the org zone’s', () => {
  expect(conversationStamp(ar, 'ar', 'Africa/Casablanca', '2026-11-18T23:00:00Z', NOW)).toBe('أمس')
  expect(conversationStamp(ar, 'ar', 'Africa/Casablanca', '2026-11-19T08:24:00Z', NOW)).toBe('08:24')
  // 23:30 UTC on the 18th is 13:30 on the 18th in Honolulu, but 10:00 UTC is 00:00 on the 19th there: yesterday.
  const hnl = createFormatters('fr', 'Pacific/Honolulu')
  expect(conversationStamp(hnl, 'fr', 'Pacific/Honolulu', '2026-11-18T23:30:00Z', NOW)).toBe('Hier')
})
