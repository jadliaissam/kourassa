import { QueryClient } from '@tanstack/react-query'
import { mockSockets } from '../test/mockSocket'
import { EventRegistry, type SocketEvent } from './registry'
import { backoffDelay, CLOSE_RESYNC, CLOSE_SESSION_ENDED, isSocketError, SocketClient, type SocketClientOptions } from './socket'

const USER = 'user:1'
const CLASS = 'class:7'
const SESSION = 'session:3'

function setup(opts: Partial<SocketClientOptions> = {}) {
  const sockets = mockSockets()
  const queryClient = new QueryClient()
  const registry = new EventRegistry()
  const applied: SocketEvent[] = []
  const refetched: string[][] = []
  registry.on('thing.changed', (e) => applied.push(e))
  registry.on('session.tick', (e) => applied.push(e))
  registry.onRefetch('', (topics) => refetched.push(topics))
  let n = 0
  const onSessionEnded = vi.fn()
  const client = new SocketClient({
    queryClient,
    registry,
    createSocket: sockets.create,
    url: () => 'ws://test/app/ws?v=1',
    newId: () => `m${++n}`,
    random: () => 1,
    backoff: { baseMs: 100, maxMs: 1000 },
    onSessionEnded,
    ...opts,
  })
  const seqs = () => applied.filter((e) => e.seq !== undefined).map((e) => `${e.topic}#${e.seq}`)
  return { client, sockets, queryClient, applied, refetched, seqs, onSessionEnded }
}

const event = (topic: string, seq: number) => ({ type: 'thing.changed', topic, seq, id: `e${seq}`, data: { thing_id: 'x' } })

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
})

test('connects to /app/ws?v=1 and is online once subscribed', () => {
  const { client, sockets } = setup({ url: undefined })
  expect(client.getState().status).toBe('idle')
  client.start()
  expect(sockets.last.url).toBe('ws://localhost:3000/app/ws?v=1')
  expect(client.getState().status).toBe('connecting')
  sockets.last.accept([USER])
  expect(client.getState()).toEqual({ status: 'online', pending: 0 })
  // A second start is a no-op.
  client.start()
  expect(sockets.sockets).toHaveLength(1)
})

test('stored events are applied once and in seq order; ephemeral ones are applied as they come', () => {
  const { client, sockets, applied, seqs } = setup()
  client.start()
  const ws = sockets.last
  ws.accept([USER, SESSION])
  ws.receive(event(USER, 4))
  ws.receive(event(USER, 5))
  ws.receive(event(USER, 5)) // repeated
  ws.receive(event(USER, 3)) // older
  ws.receive({ type: 'session.tick', topic: SESSION, data: { count: 2 } })
  ws.receive({ type: 'nobody.listens', topic: USER, seq: 6 })
  expect(seqs()).toEqual([`${USER}#4`, `${USER}#5`])
  expect(applied.at(-1)).toMatchObject({ type: 'session.tick', topic: SESSION, data: { count: 2 } })
  expect(applied.at(-1)).not.toHaveProperty('seq')
  // The unregistered type still moved the seq on.
  ws.drop()
  vi.runOnlyPendingTimers()
  sockets.last.accept([USER, SESSION])
  expect(sockets.last.lastSent('resume')).toEqual({ id: 'm1', type: 'resume', data: { topics: { [USER]: 6 } } })
})

test('a dropped connection goes offline, reconnects with backoff and resumes from the last seqs', () => {
  const { client, sockets, seqs, refetched } = setup({ random: () => 0 })
  client.start()
  sockets.last.accept([USER, CLASS, SESSION])
  sockets.last.receive(event(USER, 10))
  // Nothing to resume on the first connect: everything is refetched, in
  // case it changed between the page's REST load and the subscribe.
  expect(refetched).toEqual([[USER, CLASS, SESSION]])
  refetched.length = 0

  sockets.last.drop()
  expect(client.getState().status).toBe('offline')
  // Attempt 0 waits base * [0.5, 1]: 50 ms with random() = 0.
  vi.advanceTimersByTime(49)
  expect(sockets.sockets).toHaveLength(1)
  vi.advanceTimersByTime(1)
  expect(sockets.sockets).toHaveLength(2)

  const ws = sockets.last
  ws.accept([USER, CLASS, SESSION])
  expect(client.getState().status).toBe('online')
  // Only the stored topic with a known seq is resumed; the rest is refetched.
  expect(ws.lastSent('resume')).toEqual({ id: 'm1', type: 'resume', data: { topics: { [USER]: 10 } } })
  expect(refetched).toEqual([[CLASS, SESSION]])

  // A live event overtakes the replay: ignored until the ack, then replayed in order.
  ws.receive(event(USER, 13))
  ws.receive(event(CLASS, 2)) // not being resumed: applied
  ws.receive({ type: 'ack', id: 'm1', ok: true, data: { resync: [], ignored: [] } })
  ws.receive(event(USER, 11))
  ws.receive(event(USER, 12))
  ws.receive(event(USER, 13))
  ws.receive(event(USER, 12)) // already applied
  expect(seqs()).toEqual([`${USER}#10`, `${CLASS}#2`, `${USER}#11`, `${USER}#12`, `${USER}#13`])
})

test('the backoff grows to its cap with jitter, and a successful connect resets it', () => {
  expect(backoffDelay(0, () => 1)).toBe(500)
  expect(backoffDelay(3, () => 1)).toBe(4000)
  expect(backoffDelay(10, () => 1)).toBe(30_000)
  expect(backoffDelay(10, () => 0)).toBe(15_000)
  expect(backoffDelay(1000, () => 0.5)).toBe(22_500)

  const { client, sockets } = setup() // base 100, cap 1000, random() = 1
  client.start()
  const waits: number[] = []
  for (let i = 0; i < 6; i++) {
    sockets.last.drop()
    const before = sockets.sockets.length
    let waited = 0
    while (sockets.sockets.length === before) {
      vi.advanceTimersByTime(10)
      waited += 10
    }
    waits.push(waited)
  }
  expect(waits).toEqual([100, 200, 400, 800, 1000, 1000])
  sockets.last.accept([USER])
  sockets.last.drop()
  vi.advanceTimersByTime(100)
  expect(sockets.sockets).toHaveLength(8)
})

test('a resync message refetches the topic and continues from its seq', () => {
  const { client, sockets, refetched, seqs } = setup()
  client.start()
  const ws = sockets.last
  ws.accept([USER])
  refetched.length = 0
  ws.receive(event(USER, 2))
  ws.receive({ type: 'resync', topic: USER, seq: 40 })
  expect(refetched).toEqual([[USER]])
  ws.receive(event(USER, 40))
  ws.receive(event(USER, 41))
  expect(seqs()).toEqual([`${USER}#2`, `${USER}#41`])
})

test('a resume beyond the window: the resync that follows the ack sets the seq', () => {
  const { client, sockets, refetched, seqs } = setup()
  client.start()
  sockets.last.accept([USER])
  sockets.last.receive(event(USER, 2))
  refetched.length = 0
  sockets.last.drop()
  vi.runOnlyPendingTimers()
  const ws = sockets.last
  ws.accept([USER])
  // Before the ack, the resume decides: a resync seen now is ignored.
  ws.receive({ type: 'resync', topic: USER, seq: 99 })
  expect(refetched).toEqual([])
  ws.receive({ type: 'ack', id: 'm1', ok: true, data: { resync: [USER], ignored: [] } })
  ws.receive({ type: 'resync', topic: USER, seq: 500 })
  ws.receive(event(USER, 500))
  ws.receive(event(USER, 501))
  expect(refetched).toEqual([[USER]])
  expect(seqs()).toEqual([`${USER}#2`, `${USER}#501`])
})

test('topics the server ignored or refused to resume are refetched and no longer resumed', () => {
  const { client, sockets, refetched } = setup()
  client.start()
  sockets.last.accept([USER, CLASS])
  sockets.last.receive(event(USER, 1))
  sockets.last.receive(event(CLASS, 1))
  refetched.length = 0

  sockets.last.drop()
  vi.runOnlyPendingTimers()
  sockets.last.accept([USER, CLASS])
  expect(refetched).toEqual([])
  sockets.last.receive({ type: 'ack', id: 'm1', ok: true, data: { resync: [], ignored: [CLASS, 'class:99'] } })
  // Ignored and still subscribed: refetched (class:99 is not ours).
  expect(refetched).toEqual([[CLASS]])

  sockets.last.drop()
  vi.runOnlyPendingTimers()
  sockets.last.accept([USER, CLASS])
  expect(sockets.last.lastSent('resume')?.data).toEqual({ topics: { [USER]: 1 } })
  expect(refetched).toEqual([[CLASS], [CLASS]])
  sockets.last.receive({ type: 'ack', id: 'm2', ok: false, error: { code: 'internal', message: 'boom' } })
  expect(refetched).toEqual([[CLASS], [CLASS], [USER]])

  sockets.last.drop()
  vi.runOnlyPendingTimers()
  sockets.last.accept([USER, CLASS])
  expect(sockets.last.lastSent('resume')).toBeUndefined()
})

test('topics changed on an open connection: new ones are refetched, dropped ones forgotten', () => {
  const { client, sockets, refetched } = setup()
  client.start()
  sockets.last.accept([USER, CLASS])
  refetched.length = 0
  sockets.last.receive(event(CLASS, 3))
  sockets.last.receive({ type: 'subscribed', data: { topics: [USER, 'class:8'] } })
  expect(refetched).toEqual([['class:8']])
  sockets.last.drop()
  vi.runOnlyPendingTimers()
  sockets.last.accept([USER, CLASS])
  expect(sockets.last.lastSent('resume')).toBeUndefined()
})

test('close 4401 ends the session: no reconnect, pending messages fail', async () => {
  const { client, sockets, onSessionEnded } = setup()
  client.start()
  sockets.last.accept([USER])
  const write = client.send('thing.save', { a: 1 }).catch((e: unknown) => e)
  sockets.last.drop(CLOSE_SESSION_ENDED)
  expect(client.getState()).toEqual({ status: 'ended', pending: 0 })
  expect(onSessionEnded).toHaveBeenCalledOnce()
  expect(await write).toMatchObject({ code: 'session_ended' })
  vi.advanceTimersByTime(60_000)
  expect(sockets.sockets).toHaveLength(1)
})

test('close 4000 reconnects at the first backoff step, resumes and refetches the rest', () => {
  const { client, sockets, refetched } = setup()
  client.start()
  sockets.last.accept([USER, SESSION])
  sockets.last.receive(event(USER, 1))
  refetched.length = 0
  sockets.last.drop(CLOSE_RESYNC)
  expect(client.getState().status).toBe('offline')
  vi.advanceTimersByTime(100)
  expect(sockets.sockets).toHaveLength(2)
  sockets.last.accept([USER, SESSION])
  expect(sockets.last.lastSent('resume')?.data).toEqual({ topics: { [USER]: 1 } })
  expect(refetched).toEqual([[SESSION]])
})

test('a handshake that never opens ends the session when the API says it is gone', async () => {
  let valid = true
  const { client, sockets, onSessionEnded } = setup({ checkSession: async () => valid })
  client.start()
  sockets.last.drop()
  await vi.advanceTimersByTimeAsync(0)
  expect(client.getState().status).toBe('offline')
  vi.runOnlyPendingTimers()
  valid = false
  sockets.last.drop()
  await vi.advanceTimersByTimeAsync(0)
  expect(client.getState().status).toBe('ended')
  expect(onSessionEnded).toHaveBeenCalledOnce()
})

test('the browser coming back online retries at once', () => {
  const { client, sockets } = setup({ backoff: { baseMs: 60_000, maxMs: 60_000 } })
  client.start()
  sockets.last.drop()
  window.dispatchEvent(new Event('online'))
  expect(sockets.sockets).toHaveLength(2)
  // Not while a socket is already trying.
  window.dispatchEvent(new Event('online'))
  expect(sockets.sockets).toHaveLength(2)
})

test('send resolves with the ack data, or rejects with its error code', async () => {
  const { client, sockets } = setup()
  await expect(client.send('x', {})).rejects.toMatchObject({ code: 'not_started' })
  client.start()
  sockets.last.accept([USER])
  const ok = client.send<{ rev: number }>('answer.save', { rev: 3 })
  const bad = client.send('answer.save', { rev: 4 }).catch((e: unknown) => e)
  expect(client.getState().pending).toBe(2)
  expect(sockets.last.sent).toEqual([
    { id: 'm1', type: 'answer.save', data: { rev: 3 } },
    { id: 'm2', type: 'answer.save', data: { rev: 4 } },
  ])
  sockets.last.receive({ type: 'ack', id: 'm1', ok: true, data: { rev: 3 } })
  sockets.last.receive({ type: 'ack', id: 'm2', ok: false, error: { code: 'forbidden', message: 'no' } })
  await expect(ok).resolves.toEqual({ rev: 3 })
  const err = await bad
  expect(isSocketError(err)).toBe(true)
  expect(err).toMatchObject({ code: 'forbidden', message: 'no' })
  expect(client.getState().pending).toBe(0)
})

test('a message waits while offline and is resent with the same id after a drop', async () => {
  const { client, sockets } = setup()
  client.start()
  const early = client.send('a', 1) // before subscribed: queued
  expect(sockets.last.sent).toEqual([])
  sockets.last.accept([USER])
  expect(sockets.last.sent).toEqual([{ id: 'm1', type: 'a', data: 1 }])

  sockets.last.drop() // the ack was lost
  const offline = client.send('b', 2)
  vi.advanceTimersByTime(100)
  sockets.last.accept([USER])
  expect(sockets.last.sent).toEqual([
    { id: 'm1', type: 'a', data: 1 },
    { id: 'm2', type: 'b', data: 2 },
  ])
  sockets.last.receive({ type: 'ack', id: 'm1', ok: true })
  sockets.last.receive({ type: 'ack', id: 'm2', ok: true, data: 'two' })
  await expect(early).resolves.toBeUndefined()
  await expect(offline).resolves.toBe('two')
})

test('in_progress is asked again; a message without an answer times out', async () => {
  const { client, sockets } = setup()
  client.start()
  sockets.last.accept([USER])
  const write = client.send('a', 1, { id: 'fixed' })
  sockets.last.receive({ type: 'ack', id: 'fixed', ok: false, error: { code: 'in_progress' } })
  expect(sockets.last.sent).toHaveLength(1)
  vi.advanceTimersByTime(1000)
  expect(sockets.last.sent).toEqual([
    { id: 'fixed', type: 'a', data: 1 },
    { id: 'fixed', type: 'a', data: 1 },
  ])
  sockets.last.receive({ type: 'ack', id: 'fixed', ok: true, data: 1 })
  await expect(write).resolves.toBe(1)

  const lost = client.send('b', 2, { timeoutMs: 5000 }).catch((e: unknown) => e)
  vi.advanceTimersByTime(5000)
  expect(await lost).toMatchObject({ code: 'timeout' })
  expect(client.getState().pending).toBe(0)
  // A late ack is ignored.
  sockets.last.receive({ type: 'ack', id: 'm1', ok: true })
})

test('stop closes the socket, fails pending messages and forgets the seqs', async () => {
  const { client, sockets } = setup()
  client.start()
  const ws = sockets.last
  ws.accept([USER])
  ws.receive(event(USER, 9))
  const write = client.send('a', 1).catch((e: unknown) => e)
  client.stop()
  expect(ws.closed).toEqual({ code: 1000, reason: 'stopped' })
  expect(client.getState()).toEqual({ status: 'idle', pending: 0 })
  expect(await write).toMatchObject({ code: 'stopped' })
  vi.advanceTimersByTime(60_000)
  expect(sockets.sockets).toHaveLength(1)

  client.start()
  sockets.last.accept([USER])
  expect(sockets.last.lastSent('resume')).toBeUndefined()
})

test('junk frames are ignored', () => {
  const { client, sockets, applied } = setup()
  client.start()
  const ws = sockets.last
  ws.accept([USER])
  ws.onmessage?.(new MessageEvent('message', { data: 'not json' }))
  ws.onmessage?.(new MessageEvent('message', { data: 'null' }))
  ws.receive({ type: 'thing.changed' }) // no topic
  ws.receive({ type: 'ack' }) // no id
  expect(applied).toEqual([])
  expect(client.getState().status).toBe('online')
})

test('a resend after a reconnect is paced under the server limit, and rate_limited is asked again', async () => {
  const { client, sockets } = setup()
  client.start()
  sockets.last.accept([USER])
  sockets.last.receive(event(USER, 1))
  sockets.last.drop()
  const writes = Array.from({ length: 20 }, (_, i) => client.send('a', i, { timeoutMs: 10_000 }).catch((e: unknown) => e))
  vi.advanceTimersByTime(100)
  const ws = sockets.last
  ws.accept([USER])
  // The resume first, then the burst: 15 messages in all.
  expect(ws.sent).toHaveLength(15)
  expect(ws.sent[0]!.type).toBe('resume')
  vi.advanceTimersByTime(100)
  expect(ws.sent).toHaveLength(16)
  vi.advanceTimersByTime(500)
  expect(ws.sent).toHaveLength(21)
  vi.advanceTimersByTime(1000)
  expect(ws.sent).toHaveLength(21)

  // The server refused two for its rate: they go again after a pause.
  const [first, second] = [ws.sent[1]!, ws.sent[2]!]
  ws.receive({ type: 'ack', id: first.id, ok: false, error: { code: 'rate_limited' } })
  ws.receive({ type: 'ack', id: second.id, ok: false, error: { code: 'rate_limited' } })
  vi.advanceTimersByTime(999)
  expect(ws.sent).toHaveLength(21)
  vi.advanceTimersByTime(1)
  expect(ws.sent.slice(21)).toEqual([first, second])
  ws.receive({ type: 'ack', id: first.id, ok: true, data: 'ok' })
  await expect(writes[0]).resolves.toBe('ok')

  // Refused until its timeout: then it fails with timeout and is not sent again.
  for (let i = 0; i < 8; i++) {
    ws.receive({ type: 'ack', id: second.id, ok: false, error: { code: 'rate_limited' } })
    vi.advanceTimersByTime(1000)
  }
  expect(await writes[1]).toMatchObject({ code: 'timeout' })
  const sent = ws.sent.length
  vi.advanceTimersByTime(5000)
  expect(ws.sent.slice(sent)).toEqual([])
})

test("failOnWait: a feature's rate_limited with a wait rejects with it; the hub's (no number) is still asked again", async () => {
  const { client, sockets } = setup()
  client.start()
  const ws = sockets.last
  ws.accept([USER])
  const own = client.send('chat.send', 1, { failOnWait: true }).catch((e: unknown) => e)
  const hub = client.send('chat.send', 2, { failOnWait: true })
  const [a, b] = [ws.sent[0]!, ws.sent[1]!]
  ws.receive({ type: 'ack', id: a.id, ok: false, error: { code: 'rate_limited', message: '7' } })
  ws.receive({ type: 'ack', id: b.id, ok: false, error: { code: 'rate_limited', message: 'too many messages' } })
  const err = await own
  expect(isSocketError(err) && err.code).toBe('rate_limited')
  expect((err as Error).message).toBe('7')
  vi.advanceTimersByTime(1000)
  expect(ws.sent.slice(2)).toEqual([b])
  ws.receive({ type: 'ack', id: b.id, ok: true, data: 'ok' })
  await expect(hub).resolves.toBe('ok')
  expect(client.getState().pending).toBe(0)
})

test('a lost session found while a retry socket is in flight closes it and never reconnects', async () => {
  let answer!: (valid: boolean) => void
  const { client, sockets, onSessionEnded } = setup({ checkSession: () => new Promise((r) => (answer = r)) })
  client.start()
  sockets.last.drop() // never opened: the session is checked
  vi.advanceTimersByTime(100)
  expect(sockets.sockets).toHaveLength(2)
  answer(false)
  await vi.advanceTimersByTimeAsync(0)
  expect(client.getState().status).toBe('ended')
  expect(onSessionEnded).toHaveBeenCalledOnce()
  expect(sockets.last.closed).toEqual({ code: 1000, reason: 'session ended' })
  sockets.last.drop() // its close arrives late: ignored
  window.dispatchEvent(new Event('online'))
  vi.advanceTimersByTime(60_000)
  expect(sockets.sockets).toHaveLength(2)
})

test('a session check from before a restart cannot end the new run', async () => {
  let answer!: (valid: boolean) => void
  const { client, sockets, onSessionEnded } = setup({ checkSession: () => new Promise((r) => (answer = r)) })
  client.start()
  sockets.last.drop()
  const stale = answer
  client.stop()
  client.start() // another account
  sockets.last.drop()
  stale(false)
  await vi.advanceTimersByTimeAsync(0)
  expect(client.getState().status).toBe('offline')
  expect(onSessionEnded).not.toHaveBeenCalled()
})

test('a throwing handler is logged; the socket goes on, online before the refetch handlers run', () => {
  const error = vi.spyOn(console, 'error').mockImplementation(() => {})
  const sockets = mockSockets()
  const registry = new EventRegistry()
  const applied: number[] = []
  registry.on('bad', () => {
    throw new Error('bad patch')
  })
  registry.on('good', (e) => applied.push(e.seq!))
  let seenOnRefetch: { status: string; sent: number } | undefined
  registry.onRefetch('user:', () => {
    seenOnRefetch = { status: client.getState().status, sent: sockets.last.sent.length }
    throw new Error('bad refetch')
  })
  const client = new SocketClient({ queryClient: new QueryClient(), registry, createSocket: sockets.create, newId: () => 'm1' })
  client.start()
  void client.send('a', 1).catch(() => {})
  sockets.last.accept([USER])
  expect(seenOnRefetch).toEqual({ status: 'online', sent: 1 })
  sockets.last.receive({ type: 'bad', topic: USER, seq: 1 })
  sockets.last.receive({ type: 'good', topic: USER, seq: 2 })
  expect(applied).toEqual([2])
  expect(error).toHaveBeenCalledTimes(2)
  expect(client.getState().status).toBe('online')
})

test('reconnect drops the connection and connects again at once: resumes, resends unacked messages once', async () => {
  const { client, sockets, refetched } = setup()
  client.start()
  const old = sockets.last
  old.accept([USER, SESSION])
  old.receive(event(USER, 4))
  const asked = client.send('a', 1) // m1, sent on the old connection, not acked yet
  expect(old.sent).toEqual([{ id: 'm1', type: 'a', data: 1 }])
  refetched.length = 0

  client.reconnect()
  expect(old.closed).toEqual({ code: 1000, reason: 'reconnect' })
  expect(sockets.sockets).toHaveLength(2) // at once, no backoff
  // Not offline: no banner, no fallback.
  expect(client.getState()).toEqual({ status: 'connecting', pending: 1 })
  const during = client.send('b', 2) // m2: waits for the new connection
  // The old socket's late ack is not taken for an answer.
  old.receive({ type: 'ack', id: 'm1', ok: true, data: 'old' })
  expect(client.getState().pending).toBe(2)

  const ws = sockets.last
  ws.accept([USER, SESSION])
  expect(client.getState().status).toBe('online')
  expect(ws.sent).toEqual([
    { id: 'm3', type: 'resume', data: { topics: { [USER]: 4 } } },
    { id: 'm1', type: 'a', data: 1 },
    { id: 'm2', type: 'b', data: 2 },
  ])
  expect(refetched).toEqual([[SESSION]])
  ws.receive({ type: 'ack', id: 'm1', ok: true, data: 'new' })
  ws.receive({ type: 'ack', id: 'm2', ok: true, data: 'two' })
  await expect(asked).resolves.toBe('new')
  await expect(during).resolves.toBe('two')
  expect(client.getState().pending).toBe(0)
  vi.advanceTimersByTime(60_000)
  expect(sockets.sockets).toHaveLength(2)
  expect(ws.sent).toHaveLength(3)
})

test('reconnect while offline connects at once, without a second socket from the backoff', () => {
  const { client, sockets } = setup({ backoff: { baseMs: 1000, maxMs: 1000 } })
  client.start()
  sockets.last.accept([USER])
  sockets.last.drop()
  expect(client.getState().status).toBe('offline')
  client.reconnect()
  expect(sockets.sockets).toHaveLength(2)
  vi.advanceTimersByTime(5_000)
  expect(sockets.sockets).toHaveLength(2)
  sockets.last.accept([USER])
  expect(client.getState().status).toBe('online')
})

test('reconnect does nothing when idle or ended', () => {
  const { client, sockets } = setup()
  client.reconnect()
  expect(sockets.sockets).toHaveLength(0)
  expect(client.getState().status).toBe('idle')

  client.start()
  sockets.last.accept([USER])
  sockets.last.drop(CLOSE_SESSION_ENDED)
  expect(client.getState().status).toBe('ended')
  client.reconnect()
  vi.advanceTimersByTime(60_000)
  expect(sockets.sockets).toHaveLength(1)
  expect(client.getState().status).toBe('ended')
})
