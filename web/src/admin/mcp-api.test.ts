import { addDays, mcpToday, parseLimit, quotaTone, rangeDays, rangeError, unreadFirst, type McpAlert } from './mcp-api'

// The AI connector's admin helpers (MCP-T04).

test('the quota colour: amber from 80 %, red from 100 %', () => {
  expect(quotaTone(null)).toBe('ok')
  expect(quotaTone(0)).toBe('ok')
  expect(quotaTone(79.9)).toBe('ok')
  expect(quotaTone(80)).toBe('warning')
  expect(quotaTone(99.9)).toBe('warning')
  expect(quotaTone(100)).toBe('danger')
  expect(quotaTone(250)).toBe('danger')
})

test('days: today in Casablanca, moves, lengths and the 31-day limit', () => {
  expect(mcpToday(new Date('2026-12-13T12:00:00Z'))).toBe('2026-12-13')
  expect(addDays('2026-12-01', -1)).toBe('2026-11-30')
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
  expect(rangeDays('2026-12-07', '2026-12-13')).toBe(7)
  expect(rangeError('2026-12-07', '2026-12-13')).toBeNull()
  expect(rangeError('2026-11-13', '2026-12-13')).toBeNull() // 31 days
  expect(rangeError('2026-11-12', '2026-12-13')).toBe('tooLong')
  expect(rangeError('2026-12-14', '2026-12-13')).toBe('invalid')
  expect(rangeError('', '2026-12-13')).toBe('invalid')
})

test('a limit field: empty inherits, whole numbers up to 1 000 000', () => {
  expect(parseLimit('')).toBeNull()
  expect(parseLimit(' 60 ')).toBe(60)
  expect(parseLimit('0')).toBe(0)
  expect(parseLimit('1000000')).toBe(1_000_000)
  expect(parseLimit('1000001')).toBeUndefined()
  expect(parseLimit('-1')).toBeUndefined()
  expect(parseLimit('1.5')).toBeUndefined()
})

test('alerts: unread first, each group in its order', () => {
  const a = (id: string, read: boolean) => ({ id, read_at: read ? '2026-12-13T10:00:00Z' : null }) as McpAlert
  expect(unreadFirst([a('1', true), a('2', false), a('3', true), a('4', false)]).map((x) => x.id)).toEqual(['2', '4', '1', '3'])
})

test('the hourly chart only when the hourly rows cover the whole range', async () => {
  const { hourlyCoversFrom } = await import('./mcp-format')
  expect(hourlyCoversFrom(null, '2026-12-01')).toBe(false)
  expect(hourlyCoversFrom('2026-11-30T00:00:00Z', '2026-12-01')).toBe(true)
  expect(hourlyCoversFrom('2026-12-05T00:00:00Z', '2026-12-01')).toBe(false)
})
