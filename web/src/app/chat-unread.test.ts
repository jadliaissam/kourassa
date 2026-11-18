import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { meQuery, switchIdentity, type Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { chatUnreadQuery, readMarker, scheduleChatCounts } from './chat-api'
import { noteTyping, typersOf } from './chat-live'

// The read marks follow the account (M8-T05b review): another identity in
// the same tab gets a fresh marker, a waiting mark of the previous one is
// never sent, and the typing store is forgotten. The navigation's totals
// are read again with a trailing debounce while the lists on screen follow
// within 300 ms.

const A: Account = { ...PROFESSOR, id: 's1', kind: 'student', active_org_id: 'org-a' }
const B: Account = { ...PROFESSOR, id: 's2', kind: 'student', active_org_id: 'org-a' }

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

test('a switch of identity drops the waiting marks, starts a fresh marker and forgets who was typing', async () => {
  const { calls } = fakeApi({
    account: A,
    routes: { 'PUT /app/chat/channels/*/read': (init) => json(200, { read: JSON.parse(String(init!.body)) as unknown }) },
  })
  const qc = new QueryClient()
  qc.setQueryData(meQuery.queryKey, A)
  const first = readMarker(qc)
  first.want('ch1', 'm05')
  await vi.advanceTimersByTimeAsync(1000)
  expect(calls('PUT /app/chat/channels/ch1/read')).toHaveLength(1)
  expect(first.sentFor('ch1')).toBe('m05')
  // A mark waits when another account signs in here.
  first.want('ch1', 'm09')
  noteTyping('ch1', 's3', 'Youssef')
  switchIdentity(qc, B)
  expect(typersOf('ch1')).toEqual([])
  await vi.advanceTimersByTimeAsync(5000)
  expect(calls('PUT /app/chat/channels/ch1/read')).toHaveLength(1)
  // The new account's marker knows nothing of the previous one's ids.
  const second = readMarker(qc)
  expect(second).not.toBe(first)
  expect(second.sentFor('ch1')).toBe('')
  second.want('ch1', 'm02')
  await vi.advanceTimersByTimeAsync(1000)
  expect(calls('PUT /app/chat/channels/ch1/read').map((c) => JSON.parse(String(c[1]!.body)) as unknown)).toEqual([{ last_read_id: 'm05' }, { last_read_id: 'm02' }])
})

test('the navigation totals refetch after a trailing debounce (at most every 3 s in a stream); the lists within 300 ms', async () => {
  fakeApi({ account: A })
  const qc = new QueryClient()
  qc.setQueryData(meQuery.queryKey, A)
  const totals = vi.fn(async () => ({ classes: [], total: 0 }))
  const list = vi.fn(async () => ({ class_enabled: true, dm_enabled: false, read_only: '', channels: [] }))
  // Observed, so an invalidation refetches them (each read once on subscribe).
  const unsub = [
    new QueryObserver(qc, { ...chatUnreadQuery('org-a'), queryFn: totals }).subscribe(() => undefined),
    new QueryObserver(qc, { queryKey: ['me', 'classes', 'k1', 'chat'], queryFn: list }).subscribe(() => undefined),
  ]
  await vi.advanceTimersByTimeAsync(0)
  totals.mockClear()
  list.mockClear()
  for (let i = 0; i < 12; i++) {
    scheduleChatCounts(qc)
    await vi.advanceTimersByTimeAsync(500)
  }
  // 6 s of events: the totals twice (3 s, 6 s); the lists once per 300 ms window.
  expect(totals).toHaveBeenCalledTimes(2)
  expect(list.mock.calls.length).toBeGreaterThanOrEqual(10)
  unsub.forEach((u) => u())
})
