import { afterEach, expect, test, vi } from 'vitest'
import { DEVICE_KEYS } from '../device-storage'
import { readRecents, recentsKey, RECENTS_MAX, withRecent } from './search-recents'

afterEach(() => {
  localStorage.clear()
  vi.restoreAllMocks()
})

test('the newest first, a repeated text moves up, never twice', () => {
  expect(withRecent(['tri', 'graphe'], 'sql')).toEqual(['sql', 'tri', 'graphe'])
  expect(withRecent(['sql', 'tri', 'graphe'], 'graphe')).toEqual(['graphe', 'sql', 'tri'])
  expect(withRecent(['tri'], '  tri  ')).toEqual(['tri'])
})

test(`at most ${RECENTS_MAX} are kept`, () => {
  let list: string[] = []
  for (const q of ['aaa', 'bbb', 'ccc', 'ddd', 'eee', 'fff']) list = withRecent(list, q)
  expect(list).toEqual(['fff', 'eee', 'ddd', 'ccc', 'bbb'])
})

test('a text under three characters is not kept', () => {
  expect(withRecent(['tri'], 'ab')).toEqual(['tri'])
  expect(withRecent([], '  ')).toEqual([])
})

test('read back from the account\'s own key; garbage is an empty list', () => {
  expect(readRecents('a1')).toEqual([])
  localStorage.setItem(recentsKey('a1'), JSON.stringify(['tri', 'ab', 7, 'tri', ' sql ']))
  expect(readRecents('a1')).toEqual(['tri', 'sql'])
  expect(readRecents('a2')).toEqual([])
  localStorage.setItem(recentsKey('a1'), '{not json')
  expect(readRecents('a1')).toEqual([])
  localStorage.setItem(recentsKey('a1'), '{"a":1}')
  expect(readRecents('a1')).toEqual([])
})

test('an unavailable storage is an empty list, not an error', () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new DOMException('blocked', 'SecurityError')
  })
  expect(readRecents('a1')).toEqual([])
})

test('the key is the account\'s: not a device key, so a sign-out drops it', () => {
  expect(DEVICE_KEYS.some((k) => k.includes('search'))).toBe(false)
  expect(recentsKey('a1')).not.toBe(recentsKey('a2'))
})
