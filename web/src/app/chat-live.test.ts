import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import {
  clearTyping,
  Debouncer,
  nextTypingExpiry,
  noteTyping,
  ReadMarker,
  subscribeTyping,
  TYPING_SHOWN_MS,
  typersOf,
  TypingThrottle,
  typingNow,
  unreadText,
} from './chat-live'

// The chat's live helpers (M8-T05b): the badge's number, the read mark's
// sender (debounced, forward only), the typing throttle and store.

beforeEach(() => vi.useFakeTimers())
afterEach(() => {
  vi.useRealTimers()
  clearTyping()
})

test('a badge shows the count up to 99, then 99+', () => {
  expect(unreadText(1)).toBe('1')
  expect(unreadText(99)).toBe('99')
  expect(unreadText(100)).toBe('99+')
  expect(unreadText(250)).toBe('99+')
})

test('the read mark waits a second, sends the newest id of the window once, and only forward', async () => {
  const put = vi.fn<(ch: string, id: string) => Promise<void>>(() => Promise.resolve())
  const m = new ReadMarker(put, 1000)
  m.want('ch1', 'm03')
  m.want('ch1', 'm05')
  m.want('ch1', 'm04')
  expect(put).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(999)
  expect(put).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(put.mock.calls).toEqual([['ch1', 'm05']])
  // The same or a lower id never goes again.
  m.want('ch1', 'm05')
  m.want('ch1', 'm02')
  await vi.advanceTimersByTimeAsync(2000)
  expect(put).toHaveBeenCalledTimes(1)
  // A higher one does, but no sooner than 3 s after the channel's last mark.
  m.want('ch1', 'm06')
  await vi.advanceTimersByTimeAsync(999)
  expect(put).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(put.mock.calls.at(-1)).toEqual(['ch1', 'm06'])
  // Long after the last one: a second again.
  await vi.advanceTimersByTimeAsync(10_000)
  m.want('ch1', 'm07')
  await vi.advanceTimersByTimeAsync(1000)
  expect(put.mock.calls.at(-1)).toEqual(['ch1', 'm07'])
  expect(m.sentFor('ch1')).toBe('m07')
  // Channels apart.
  m.want('ch2', 'm01')
  await vi.advanceTimersByTimeAsync(1000)
  expect(put.mock.calls.at(-1)).toEqual(['ch2', 'm01'])
})

test('a cancelled mark is not sent; a failed one gives its id back for the next want, never retried by itself', async () => {
  const put = vi.fn<(ch: string, id: string) => Promise<void>>(() => Promise.reject(new Error('404')))
  const m = new ReadMarker(put, 1000)
  m.want('ch1', 'm01')
  m.cancel('ch1')
  await vi.advanceTimersByTimeAsync(5000)
  expect(put).not.toHaveBeenCalled()
  m.want('ch1', 'm01')
  await vi.advanceTimersByTimeAsync(1000)
  expect(put).toHaveBeenCalledTimes(1)
  expect(m.sentFor('ch1')).toBe('')
  await vi.advanceTimersByTimeAsync(5000)
  expect(put).toHaveBeenCalledTimes(1)
  m.want('ch1', 'm01')
  await vi.advanceTimersByTimeAsync(1000)
  expect(put).toHaveBeenCalledTimes(2)
})

test('later marks of a channel wait 3 s after its last one; cancelAll drops every waiting mark', async () => {
  const put = vi.fn<(ch: string, id: string) => Promise<void>>(() => Promise.resolve())
  const m = new ReadMarker(put, 1000, 3000)
  m.want('ch1', 'm01')
  await vi.advanceTimersByTimeAsync(1000)
  m.want('ch1', 'm02')
  await vi.advanceTimersByTimeAsync(2999)
  expect(put).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(put.mock.calls.at(-1)).toEqual(['ch1', 'm02'])
  m.want('ch1', 'm03')
  m.want('ch2', 'x01')
  m.cancelAll()
  await vi.advanceTimersByTimeAsync(10_000)
  expect(put).toHaveBeenCalledTimes(2)
})

test('the totals debounce: once after the last call, never later than the max wait after the first', async () => {
  const run = vi.fn()
  const d = new Debouncer(run, 1000, 3000)
  d.call()
  await vi.advanceTimersByTimeAsync(500)
  d.call()
  await vi.advanceTimersByTimeAsync(999)
  expect(run).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(run).toHaveBeenCalledTimes(1)
  // A steady stream (a call every 500 ms for 6 s): at 3 s and 6 s, never more.
  run.mockClear()
  for (let i = 0; i < 12; i++) {
    d.call()
    await vi.advanceTimersByTimeAsync(500)
  }
  expect(run).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(5000)
  expect(run).toHaveBeenCalledTimes(2)
  // flush runs a waiting call now, and nothing when none waits.
  d.call()
  d.flush()
  expect(run).toHaveBeenCalledTimes(3)
  d.flush()
  await vi.advanceTimersByTimeAsync(5000)
  expect(run).toHaveBeenCalledTimes(3)
})

test('typing frames: at most one per channel every 3 s', () => {
  const th = new TypingThrottle(3000)
  expect(th.take('ch1', 0)).toBe(true)
  expect(th.take('ch1', 1000)).toBe(false)
  expect(th.take('ch2', 1000)).toBe(true)
  expect(th.take('ch1', 2999)).toBe(false)
  expect(th.take('ch1', 3000)).toBe(true)
})

test('who is typing: 5 s after the last frame, never the viewer, oldest first; the store tells its listeners on expiry', async () => {
  const seen = vi.fn()
  const off = subscribeTyping(seen)
  const t0 = Date.now()
  noteTyping('ch1', 'me', 'Moi', t0)
  noteTyping('ch1', 'a', 'Amina', t0 + 100)
  noteTyping('ch1', 'b', 'Youssef', t0 + 200)
  noteTyping('ch2', 'c', 'Autre', t0)
  expect(seen).toHaveBeenCalledTimes(4)
  const shown = typingNow(typersOf('ch1'), 'me', t0 + 300)
  expect(shown.map((x) => x.name)).toEqual(['Amina', 'Youssef'])
  // A new frame of Amina keeps one entry for her, now the newest.
  noteTyping('ch1', 'a', 'Amina', t0 + 1000)
  expect(typingNow(typersOf('ch1'), 'me', t0 + 1100).map((x) => x.name)).toEqual(['Youssef', 'Amina'])
  expect(nextTypingExpiry(typingNow(typersOf('ch1'), 'me', t0 + 1100), t0 + 1100)).toBe(TYPING_SHOWN_MS - 900)
  expect(typingNow(typersOf('ch1'), 'me', t0 + 200 + TYPING_SHOWN_MS).map((x) => x.name)).toEqual(['Amina'])
  expect(typingNow(typersOf('ch1'), 'me', t0 + 1000 + TYPING_SHOWN_MS)).toEqual([])
  seen.mockClear()
  await vi.advanceTimersByTimeAsync(TYPING_SHOWN_MS + 100)
  expect(seen).toHaveBeenCalled()
  off()
})
