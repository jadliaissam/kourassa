import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { ApiError } from '../api/client'
import { events } from '../realtime/registry'
import { SocketError, type SocketClient } from '../realtime/socket'
import { fakeApi, json } from '../test/fakeApi'
import { FakeXhr, installFakeXhr, uploadsSent } from '../test/fakeXhr'
import {
  acceptOf,
  canRetry,
  cancelChatUpload,
  catchUp,
  changesChannel,
  chatMessagesKey,
  chatNotice,
  checkChatFile,
  deleteChatMessage,
  isInlineImage,
  chatMessagesQuery,
  dmListKey,
  dmListQuery,
  loadOlderDms,
  loadUntil,
  mergeDmFirstPage,
  mergeNewest,
  myClassChatKey,
  reasonLength,
  reportChatMessage,
  sendChatMessage,
  setChatMute,
  splitLinks,
  type ChannelLog,
  type ChatMessage,
  type ClassChat,
} from './chat-api'

// The chat's data layer (M8-T01b): the newest page merged into what is held
// (overlap, gap by the cursor, a refetch racing a catch-up or an ack), the
// coalesced catch-up and its cap, the off-screen deletion, the REST fallback
// keeping the client_id, a message listed before its ack, and the links.

const CH = 'ch1'
const KEY = chatMessagesKey(CH)
const msg = (id: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: CH,
  sender: { id: 's2', name: 'Youssef', role: 'student' },
  mine: false,
  body: `Texte ${id}`,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})
const ids = (log: ChannelLog | undefined) => log?.messages.map((m) => m.id)
const log = (messages: ChatMessage[], over: Partial<ChannelLog> = {}): ChannelLog => ({ messages, pending: [], more: false, cursor: messages.at(-1)?.id ?? '', ...over })
/** A page as the API answers it: newest first. */
const page = (asc: ChatMessage[], more: boolean) => ({ messages: [...asc].reverse(), more })

function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

describe('mergeNewest', () => {
  test('overlapping: the page replaces its range (a tombstone), older ones and `more` stay', () => {
    const cur = log([msg('m1'), msg('m2'), msg('m3')], { more: true })
    const out = mergeNewest(cur, page([msg('m2', { body: '', deleted: { at: '', by: 'author' } }), msg('m3'), msg('m4')], true))
    expect(ids(out)).toEqual(['m1', 'm2', 'm3', 'm4'])
    expect(out.messages[1]!.deleted?.by).toBe('author')
    expect(out.more).toBe(true)
    expect(out.cursor).toBe('m4')
  })

  test('a gap is found by the cursor, not by an acked message of one’s own above it', () => {
    // m9 came from an ack: the cursor (m3) is the last one read through a list.
    const cur = log([msg('m1'), msg('m2'), msg('m3'), msg('m9', { mine: true })], { cursor: 'm3' })
    const out = mergeNewest(cur, page([msg('m6'), msg('m7'), msg('m8')], true))
    expect(ids(out)).toEqual(['m6', 'm7', 'm8', 'm9'])
    expect(out.more).toBe(true)
    expect(out.cursor).toBe('m8')
    // Nothing read yet (the cursor empty): also a gap.
    expect(mergeNewest(log([msg('m9', { mine: true })], { cursor: '' }), page([msg('m7'), msg('m8')], true)).more).toBe(true)
  })

  test('held messages above the page’s top stay in every branch (a catch-up or an ack landed meanwhile)', () => {
    const cur = log([msg('m1'), msg('m5'), msg('m6')], { cursor: 'm6' })
    expect(ids(mergeNewest(cur, page([msg('m1'), msg('m5')], false)))).toEqual(['m1', 'm5', 'm6'])
    expect(ids(mergeNewest(cur, page([msg('m4'), msg('m5')], true)))).toEqual(['m1', 'm4', 'm5', 'm6'])
    expect(mergeNewest(cur, page([msg('m4'), msg('m5')], true)).cursor).toBe('m6')
  })
})

test('a refetch answered after a catch-up keeps what the catch-up read', async () => {
  const qc = new QueryClient()
  const newest = deferred<Response>()
  let first = true
  fakeApi({
    routes: {
      'GET /app/chat/channels/ch1/messages': (_init, url) => {
        if (url.searchParams.get('after') === 'm5') return json(200, page([msg('m6')], false))
        if (first) {
          first = false
          return json(200, page([msg('m4'), msg('m5')], false))
        }
        return newest.promise
      },
    },
  })
  await qc.fetchQuery(chatMessagesQuery(qc, CH))
  // A refetch starts (the socket reconnected); its page was cut before m6.
  const refetch = qc.fetchQuery({ ...chatMessagesQuery(qc, CH), staleTime: 0 })
  await catchUp(qc, CH)
  expect(ids(qc.getQueryData(KEY))).toEqual(['m4', 'm5', 'm6'])
  newest.resolve(json(200, page([msg('m4'), msg('m5')], false)))
  await refetch
  expect(ids(qc.getQueryData(KEY))).toEqual(['m4', 'm5', 'm6'])
  expect(qc.getQueryData<ChannelLog>(KEY)!.cursor).toBe('m6')
})

test('catch-up: one in flight per channel, an event during it asks for one more; capped at 20 pages', async () => {
  const qc = new QueryClient()
  qc.setQueryData(KEY, log([msg('m01')]))
  const gate = deferred<null>()
  let afters = 0
  fakeApi({
    routes: {
      'GET /app/chat/channels/ch1/messages': async (_init, url) => {
        afters++
        if (afters === 1) await gate.promise
        const after = url.searchParams.get('after')!
        const next = `m${String(Number(after.slice(1)) + 1).padStart(2, '0')}`
        return json(200, { messages: [msg(next)], more: false })
      },
    },
  })
  const run = catchUp(qc, CH)
  await catchUp(qc, CH)
  await catchUp(qc, CH)
  expect(afters).toBe(1)
  gate.resolve(null)
  await run
  // The two events while it ran: one more pass, not two.
  expect(afters).toBe(2)
  expect(ids(qc.getQueryData(KEY))).toEqual(['m01', 'm02', 'm03'])

  // Always "more": it stops after 20 pages.
  const qc2 = new QueryClient()
  qc2.setQueryData(KEY, log([msg('m00')]))
  let n = 0
  fakeApi({
    routes: {
      'GET /app/chat/channels/ch1/messages': () => {
        n++
        return json(200, { messages: [msg(`n${String(n).padStart(3, '0')}`)], more: true })
      },
    },
  })
  await catchUp(qc2, CH)
  expect(n).toBe(20)
})

test('chat.deleted on a channel not on screen drops its log; on screen it reads the message again', async () => {
  const qc = new QueryClient()
  qc.setQueryData(KEY, log([msg('m1'), msg('m2')]))
  events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm1' } }, qc)
  expect(qc.getQueryData(KEY)).toBeUndefined()

  fakeApi({
    routes: {
      'GET /app/chat/channels/ch1/messages': (_init, url) => {
        if (url.searchParams.get('before') === 'm2') return json(200, { messages: [msg('m1', { body: '', deleted: { at: '', by: 'author' } })], more: true })
        return json(200, page([msg('m1'), msg('m2')], false))
      },
    },
  })
  const observer = new QueryObserver(qc, chatMessagesQuery(qc, CH))
  const unsubscribe = observer.subscribe(() => {})
  await vi.waitFor(() => expect(ids(qc.getQueryData(KEY))).toEqual(['m1', 'm2']))
  events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 2, ts: '', data: { channel: CH, id: 'm1' } }, qc)
  await vi.waitFor(() => expect(qc.getQueryData<ChannelLog>(KEY)!.messages[0]!.deleted?.by).toBe('author'))
  unsubscribe()
})

describe('sendChatMessage', () => {
  const online = (fail: string) =>
    ({
      getState: () => ({ status: 'online', pending: 0 }),
      send: vi.fn(() => Promise.reject(new SocketError(fail, fail))),
    }) as unknown as SocketClient

  test.each(['timeout', 'stopped', 'not_started'])('a socket %s falls back to REST with the same client_id', async (code) => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const { calls } = fakeApi({
      routes: { 'POST /app/chat/channels/ch1/messages': () => json(201, { message: msg('m1', { mine: true, body: 'Salut' }) }) },
    })
    const socket = online(code)
    expect(await sendChatMessage(socket, qc, CH, 'cid-1', 'Salut')).toBeNull()
    expect(socket.send).toHaveBeenCalledWith('chat.send', { channel_id: CH, client_id: 'cid-1', body: 'Salut' }, expect.objectContaining({ failOnWait: true }))
    expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[0]![1]!.body))).toEqual({ client_id: 'cid-1', body: 'Salut' })
    expect(qc.getQueryData<ChannelLog>(KEY)).toMatchObject({ pending: [], messages: [{ id: 'm1' }] })
  })

  test('a message listed before its ack shows once: the pending one is hidden, then the ack removes it', async () => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([msg('m1')]))
    const ack = deferred<unknown>()
    const socket = { getState: () => ({ status: 'online', pending: 0 }), send: () => ack.promise } as unknown as SocketClient
    const sent = sendChatMessage(socket, qc, CH, 'cid-1', ' Salut\r\n ')
    fakeApi({ routes: { 'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [msg('m2', { mine: true, body: 'Salut' })], more: false }) } })
    await catchUp(qc, CH)
    const mid = qc.getQueryData<ChannelLog>(KEY)!
    expect(ids(mid)).toEqual(['m1', 'm2'])
    expect(mid.pending).toEqual([expect.objectContaining({ client_id: 'cid-1', shadowedBy: 'm2' })])
    ack.resolve({ message: msg('m2', { mine: true, body: 'Salut' }) })
    await sent
    expect(qc.getQueryData<ChannelLog>(KEY)).toMatchObject({ pending: [], messages: [{ id: 'm1' }, { id: 'm2' }] })
  })

  test('a refusal shows it again as failed, even once hidden by a listed message or gone', async () => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const ack = deferred<unknown>()
    const socket = { getState: () => ({ status: 'online', pending: 0 }), send: () => ack.promise } as unknown as SocketClient
    const sent = sendChatMessage(socket, qc, CH, 'cid-1', 'Salut')
    // Another tab sent the same text: listed meanwhile, it hides this one.
    qc.setQueryData<ChannelLog>(KEY, (old) => ({ ...old!, pending: old!.pending.map((p) => ({ ...p, shadowedBy: 'm9' })) }))
    ack.resolve(Promise.reject(new SocketError('chat_disabled', 'chat_disabled')))
    await sent
    expect(qc.getQueryData<ChannelLog>(KEY)!.pending).toEqual([expect.objectContaining({ client_id: 'cid-1', status: 'failed', shadowedBy: undefined })])

    // Dropped altogether: put back as failed.
    qc.setQueryData(KEY, log([]))
    const again = { getState: () => ({ status: 'online', pending: 0 }), send: () => Promise.reject(new SocketError('class_read_only', 'x')) } as unknown as SocketClient
    const p = sendChatMessage(again, qc, CH, 'cid-2', 'Re')
    qc.setQueryData(KEY, log([]))
    await p
    expect(qc.getQueryData<ChannelLog>(KEY)!.pending).toEqual([expect.objectContaining({ client_id: 'cid-2', body: 'Re', status: 'failed' })])
  })
})

test('splitLinks: http(s) only, punctuation and unbalanced brackets left out, no script schemes, Unicode hosts', () => {
  const links = (s: string) => splitLinks(s).filter((p) => p.href)
  expect(links('voir https://ex.test/a?b=1. et (http://ex.test/x_(y))')).toEqual([
    { text: 'https://ex.test/a?b=1', href: 'https://ex.test/a?b=1' },
    { text: 'http://ex.test/x_(y)', href: 'http://ex.test/x_(y)' },
  ])
  expect(links('javascript:alert(1) data:text/html,<b>x</b>')).toEqual([])
  // A script scheme right after the prefix is not a host: no link.
  expect(links('https://javascript:alert(1) http://data:text/html,x')).toEqual([])
  expect(links('https://exämple.test/ü')).toEqual([{ text: 'https://exämple.test/ü', href: 'https://xn--exmple-cua.test/%C3%BC' }])
  expect(splitLinks('a <b>b</b>').map((p) => p.text).join('')).toBe('a <b>b</b>')
})

describe('mergeDmFirstPage (the owner’s DM list read again on a DM event)', () => {
  const row = (n: number, last = `l${String(n).padStart(3, '0')}`) => ({ channel_id: `dm${n}`, member_id: `m${n}`, name: `S${n}`, last_message_id: last, last_message_at: '' })
  test('nothing held, or the whole list in one page: the page', () => {
    const page = { dms: [row(2), row(1)], more: false }
    expect(mergeDmFirstPage(undefined, page)).toBe(page)
    expect(mergeDmFirstPage({ dms: [row(9)], more: true }, page)).toBe(page)
  })
  test('a DM moved to the top: the first page leads, held rows below it stay, no duplicate', () => {
    // Held: two pages of 2 (5, 4 | 3, 2); 2 gets a message and moves up.
    const cur = { dms: [row(5), row(4), row(3), row(2)], more: true }
    const page = { dms: [row(2, 'l900'), row(5)], more: true }
    expect(mergeDmFirstPage(cur, page)).toEqual({ dms: [row(2, 'l900'), row(5), row(4), row(3)], more: true })
  })
  test('every row of the page changed (more than a page moved): only the page', () => {
    const cur = { dms: [row(5), row(4), row(3)], more: false }
    const page = { dms: [row(7), row(6)], more: true }
    expect(mergeDmFirstPage(cur, page)).toEqual(page)
  })
})

test('the DM list’s first page read again while "Plus" lands keeps the older page', async () => {
  const row = (n: number) => ({ channel_id: `dm${n}`, member_id: `m${n}`, name: `S${n}`, last_message_id: `l00${n}`, last_message_at: '' })
  const first = deferred<Response>()
  fakeApi({
    routes: {
      'GET /app/classes/k1/chat/dms': (_i, url) =>
        url.searchParams.get('before') ? json(200, { dms: [row(1)], more: false }) : first.promise,
    },
  })
  const qc = new QueryClient()
  qc.setQueryData(dmListKey('k1'), { dms: [row(3), row(2)], more: true })
  const refetch = qc.fetchQuery(dmListQuery(qc, 'k1'))
  await loadOlderDms(qc, 'k1')
  expect(qc.getQueryData<{ dms: { channel_id: string }[] }>(dmListKey('k1'))!.dms.map((d) => d.channel_id)).toEqual(['dm3', 'dm2', 'dm1'])
  first.resolve(json(200, { dms: [row(3), row(2)], more: true }))
  const out = await refetch
  expect(out.dms.map((d) => d.channel_id)).toEqual(['dm3', 'dm2', 'dm1'])
  expect(out.more).toBe(false)
})

test('an off-screen chat.deleted keeps the pending and failed sends of the log', () => {
  const qc = new QueryClient()
  const failed = { client_id: 'c1', body: 'Pas parti', status: 'failed' as const, error: null, at: '' }
  qc.setQueryData(KEY, log([msg('m1')], { pending: [failed] }))
  events.apply({ type: 'chat.deleted', topic: 'user:p1', seq: 1, ts: '', data: { channel: CH, id: 'm1' } }, qc)
  const held = qc.getQueryData<ChannelLog>(KEY)!
  expect(held.pending).toEqual([failed])
  expect(held.messages).toEqual([])
  expect(held.cursor).toBe('')
  expect(qc.getQueryState(KEY)!.isInvalidated).toBe(true)
  // Without pending ones, the log goes.
  qc.setQueryData(chatMessagesKey('ch2'), log([msg('m1')]))
  events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 1, ts: '', data: { channel: 'ch2', id: 'm1' } }, qc)
  expect(qc.getQueryData(chatMessagesKey('ch2'))).toBeUndefined()
})

// Attachments (M8-T03b): the browser's check, the upload before the send
// (progress, cancel), a failed send keeping the uploaded file for its retry.
describe('attachments', () => {
  const offline = { getState: () => ({ status: 'offline', pending: 0 }), send: vi.fn() } as unknown as SocketClient
  const photo = () => new File([new Uint8Array(400)], 'photo.png', { type: 'image/png' })
  const signed = (id: string) =>
    json(201, {
      file: { id, purpose: 'chat_attachment', name: 'photo.png', mime: 'image/png', size: 400, url: `/app/files/${id}`, created_at: '' },
      upload: { method: 'PUT', url: `http://bucket.test/b/${id}`, headers: { 'Content-Type': 'image/png' }, expires_at: '' },
    })
  const stored = (fileId: string) => msg('m1', { mine: true, body: '', file: { id: fileId, name: 'photo.png', mime: 'image/png', size: 400 } })
  const pending = (qc: QueryClient) => qc.getQueryData<ChannelLog>(KEY)!.pending

  test('checkChatFile: the org’s types and limit, an empty file and a long name refused; canRetry', () => {
    const f = (name: string, size: number) => Object.defineProperty(new File(['x'], name), 'size', { value: size })
    const def = { max_bytes: 10 << 20, types: ['pdf', 'png', 'jpg'] }
    expect(checkChatFile(f('notes.PDF', 3), def)).toBeNull()
    expect(checkChatFile(f('archive.xyz', 3), def)).toEqual({ key: 'files.error.type_not_allowed' })
    expect(checkChatFile(f('Makefile', 3), def)).toEqual({ key: 'files.error.type_not_allowed' })
    expect(checkChatFile(f('point.', 3), def)).toEqual({ key: 'files.error.type_not_allowed' })
    expect(checkChatFile(f('vide.pdf', 0), def)).toEqual({ key: 'files.error.invalid_size' })
    expect(checkChatFile(f(`${'a'.repeat(252)}.pdf`, 3), def)).toEqual({ key: 'files.error.invalid_name' })
    expect(checkChatFile(f('gros.pdf', (10 << 20) + 1), def)).toEqual({ key: 'chat.error.fileTooLarge', max: 10 << 20 })
    expect(checkChatFile(f('juste.pdf', 10 << 20), def)).toBeNull()
    // An org with a lower limit and narrower types.
    const narrow = { max_bytes: 1000, types: ['pdf'] }
    expect(checkChatFile(f('a.pdf', 1000), narrow)).toBeNull()
    expect(checkChatFile(f('a.pdf', 1001), narrow)).toEqual({ key: 'chat.error.fileTooLarge', max: 1000 })
    expect(checkChatFile(f('a.png', 10), narrow)).toEqual({ key: 'files.error.type_not_allowed' })
    expect(acceptOf(narrow)).toBe('.pdf')
    expect(acceptOf(def)).toBe('.pdf,.png,.jpg')
    expect(isInlineImage('image/webp')).toBe(true)
    expect(isInlineImage('image/svg+xml')).toBe(false)
    expect(isInlineImage('application/pdf')).toBe(false)
    for (const code of ['type_not_allowed', 'file_too_large', 'invalid_name', 'invalid_size']) expect(canRetry(new ApiError(400, code, code))).toBe(false)
    for (const code of ['rate_limited', 'upload_missing', 'files_not_configured', 'network']) expect(canRetry(new ApiError(400, code, code))).toBe(true)
    expect(canRetry(new Error('x'))).toBe(true)
  })

  test('signs for the channel, PUTs with progress, then sends the file id; the body may be empty', async () => {
    installFakeXhr()
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const { calls } = fakeApi({
      routes: { 'POST /app/files': () => signed('f1'), 'POST /app/chat/channels/ch1/messages': () => json(201, { message: stored('f1') }) },
    })
    const file = photo()
    const sent = sendChatMessage(offline, qc, CH, 'cid-1', '', file)
    expect(pending(qc)).toEqual([expect.objectContaining({ status: 'uploading', file: { local: file, progress: 0 } })])
    await uploadsSent(1)
    expect(JSON.parse(String(calls('POST /app/files')[0]![1]!.body))).toEqual({ purpose: 'chat_attachment', channel_id: CH, name: 'photo.png', size: 400 })
    const xhr = FakeXhr.instances[0]!
    expect(xhr).toMatchObject({ method: 'PUT', url: 'http://bucket.test/b/f1', headers: { 'Content-Type': 'image/png' }, withCredentials: false, body: file })
    xhr.progress(100, 400)
    expect(pending(qc)[0]!.file!.progress).toBe(0.25)
    xhr.respond(200)
    expect(await sent).toBeNull()
    expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[0]![1]!.body))).toEqual({ client_id: 'cid-1', body: '', file_id: 'f1' })
    expect(qc.getQueryData<ChannelLog>(KEY)).toMatchObject({ pending: [], messages: [{ id: 'm1', file: { id: 'f1' } }] })
  })

  test('a cancel aborts the PUT and drops the pending message; nothing is sent', async () => {
    installFakeXhr()
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const { calls } = fakeApi({ routes: { 'POST /app/files': () => signed('f1') } })
    const sent = sendChatMessage(offline, qc, CH, 'cid-1', 'Voici', photo())
    await uploadsSent(1)
    cancelChatUpload(qc, CH, 'cid-1')
    expect(FakeXhr.instances[0]!.aborted).toBe(true)
    expect(await sent).toBeNull()
    expect(pending(qc)).toEqual([])
    expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(0)
  })

  test('a refused send keeps the uploaded file: the retry sends the same id without uploading again', async () => {
    installFakeXhr()
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    let n = 0
    const { calls } = fakeApi({
      routes: {
        'POST /app/files': () => signed('f1'),
        'POST /app/chat/channels/ch1/messages': () => (++n === 1 ? json(429, { error: { code: 'rate_limited', message: 'x' } }, { 'Retry-After': '3' }) : json(201, { message: stored('f1') })),
      },
    })
    const first = sendChatMessage(offline, qc, CH, 'cid-1', '', photo())
    await uploadsSent(1)
    FakeXhr.instances[0]!.respond(200)
    expect(await first).toMatchObject({ code: 'rate_limited' })
    expect(pending(qc)).toEqual([expect.objectContaining({ status: 'failed', file: expect.objectContaining({ id: 'f1' }) })])
    expect(await sendChatMessage(offline, qc, CH, 'cid-1', '')).toBeNull()
    expect(calls('POST /app/files')).toHaveLength(1)
    expect(FakeXhr.instances).toHaveLength(1)
    expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[1]![1]!.body))).toEqual({ client_id: 'cid-1', body: '', file_id: 'f1' })
    expect(pending(qc)).toEqual([])
  })

  test.each(['upload_missing', 'upload_mismatch', 'invalid_file'])('after %s the retry uploads the file again', async (code) => {
    installFakeXhr()
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    let files = 0
    let sends = 0
    const { calls } = fakeApi({
      routes: {
        'POST /app/files': () => signed(`f${++files}`),
        'POST /app/chat/channels/ch1/messages': () => (++sends === 1 ? json(409, { error: { code, message: code } }) : json(201, { message: stored('f2') })),
      },
    })
    const first = sendChatMessage(offline, qc, CH, 'cid-1', 'Photo', photo())
    await uploadsSent(1)
    FakeXhr.instances[0]!.respond(200)
    expect(await first).toMatchObject({ code })
    expect(pending(qc)[0]!.file!.id).toBeUndefined()
    const retry = sendChatMessage(offline, qc, CH, 'cid-1', 'Photo')
    await uploadsSent(2)
    FakeXhr.instances[1]!.respond(200)
    expect(await retry).toBeNull()
    expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[1]![1]!.body))).toEqual({ client_id: 'cid-1', body: 'Photo', file_id: 'f2' })
  })

  test('the bucket refusing the PUT fails the message as upload_refused; nothing is sent', async () => {
    installFakeXhr()
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const { calls } = fakeApi({ routes: { 'POST /app/files': () => signed('f1') } })
    const sent = sendChatMessage(offline, qc, CH, 'cid-1', '', photo())
    await uploadsSent(1)
    FakeXhr.instances[0]!.respond(403)
    expect(await sent).toMatchObject({ code: 'upload_refused' })
    expect(pending(qc)).toEqual([expect.objectContaining({ status: 'failed', file: { local: expect.any(File) } })])
    expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(0)
  })

  test('a listed message of one’s own hides the pending one only when it carries the same file', async () => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([msg('m1')]))
    const ack = deferred<unknown>()
    const socket = { getState: () => ({ status: 'online', pending: 0 }), send: () => ack.promise } as unknown as SocketClient
    // Already uploaded (a retry): straight to the send.
    qc.setQueryData<ChannelLog>(KEY, (old) => ({ ...old!, pending: [{ client_id: 'cid-1', body: '', file: { local: photo(), id: 'f1' }, status: 'failed', error: null, at: '' }] }))
    const sent = sendChatMessage(socket, qc, CH, 'cid-1', '')
    fakeApi({
      routes: {
        'GET /app/chat/channels/ch1/messages': () =>
          json(200, { messages: [msg('m2', { mine: true, body: '', file: { id: 'f9', name: 'x.png', mime: 'image/png', size: 1 } }), stored('f1')].map((m, i) => ({ ...m, id: `m${i + 2}` })), more: false }),
      },
    })
    await catchUp(qc, CH)
    expect(pending(qc)).toEqual([expect.objectContaining({ client_id: 'cid-1', shadowedBy: 'm3' })])
    ack.resolve({ message: { ...stored('f1'), id: 'm3' } })
    await sent
    expect(pending(qc)).toEqual([])
  })
})

describe('moderation (M8-T04b)', () => {
  test('a send refused chat_muted (socket or REST) fails without a retry and asks for the channel list again', async () => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([]))
    const socket = { getState: () => ({ status: 'online', pending: 0 }), send: () => Promise.reject(new SocketError('chat_muted', 'muted')) } as unknown as SocketClient
    const err = await sendChatMessage(socket, qc, CH, 'cid-1', 'Salut')
    expect(err).toMatchObject({ status: 403, code: 'chat_muted' })
    expect(canRetry(err)).toBe(false)
    expect(changesChannel(err)).toBe(true)
    expect(qc.getQueryData<ChannelLog>(KEY)!.pending).toEqual([expect.objectContaining({ client_id: 'cid-1', status: 'failed' })])
    expect(canRetry(new ApiError(403, 'chat_disabled', ''))).toBe(true)
  })

  test('chatNotice: muted on the class channel only; the DM keeps its composer', () => {
    const chat: ClassChat = { class_enabled: true, dm_enabled: true, read_only: '', muted: true, channels: [] }
    expect(chatNotice(chat, { id: 'c', kind: 'class', enabled: true, can_send: false }, false)).toBe('chat.muted')
    // DMs off: the notice promises no private conversation.
    expect(chatNotice({ ...chat, dm_enabled: false }, { id: 'c', kind: 'class', enabled: true, can_send: false }, false)).toBe('chat.mutedNoDm')
    expect(chatNotice(chat, { id: 'd', kind: 'dm', enabled: true, can_send: true }, false)).toBeNull()
    // Off and read only say why first.
    expect(chatNotice(chat, { id: 'c', kind: 'class', enabled: false, can_send: false }, false)).toBe('chat.offNotice')
    expect(chatNotice({ ...chat, read_only: 'class_archived' }, { id: 'c', kind: 'class', enabled: true, can_send: false }, false)).toBe('chat.readOnly.archived')
  })

  test('the owner deletes another’s message: the tombstone says "par l’enseignant" at once; her own says "par l’auteur"', async () => {
    const qc = new QueryClient()
    qc.setQueryData(KEY, log([msg('m1'), msg('m2', { mine: true })]))
    const { calls } = fakeApi({ routes: { 'DELETE /app/chat/messages/m1': () => new Response(null, { status: 204 }), 'DELETE /app/chat/messages/m2': () => new Response(null, { status: 204 }) } })
    await deleteChatMessage(qc, CH, 'm1')
    await deleteChatMessage(qc, CH, 'm2')
    expect(calls('DELETE /app/chat/messages/m1')).toHaveLength(1)
    const [a, b] = qc.getQueryData<ChannelLog>(KEY)!.messages
    expect(a).toMatchObject({ body: '', file: null, deleted: { by: 'professor' } })
    expect(b).toMatchObject({ body: '', deleted: { by: 'author' } })
  })

  test('mute and report send what the server takes', async () => {
    const qc = new QueryClient()
    const { calls } = fakeApi({
      routes: {
        'PUT /app/classes/k1/members/mem1/chat-mute': () => json(200, { mute: { member_id: 'mem1', muted: true, muted_at: '2026-11-18T10:00:00Z' } }),
        'POST /app/chat/messages/m1/report': () => json(201, { report: { id: 'r1', created_at: '' } }),
      },
    })
    expect(await setChatMute(qc, 'k1', 'mem1', true)).toMatchObject({ muted: true })
    expect(JSON.parse(String(calls('PUT /app/classes/k1/members/mem1/chat-mute')[0]![1]!.body))).toEqual({ muted: true })
    await reportChatMessage('m1', '  spam\r\n ')
    await reportChatMessage('m1', '   ')
    const sent = calls('POST /app/chat/messages/m1/report').map(([, init]) => JSON.parse(String(init!.body)))
    expect(sent).toEqual([{ reason: 'spam' }, {}])
    // Counted as the server counts: code points after the normalization.
    expect(reasonLength(' 😀\r\n ')).toBe(1)
  })

  test('chat.mute reads the student’s list of that class again', () => {
    const qc = new QueryClient()
    qc.setQueryData(myClassChatKey('k1'), { class_enabled: true, dm_enabled: false, read_only: '', channels: [] })
    events.apply({ type: 'chat.mute', topic: 'user:s1', seq: 1, ts: '', data: { class: 'k1' } }, qc)
    expect(qc.getQueryState(myClassChatKey('k1'))!.isInvalidated).toBe(true)
  })

  test('loadUntil: found after older pages, absent once below it, gave up at the page cap, without progress, on a failure or a cancel', async () => {
    const all = Array.from({ length: 6 }, (_, i) => msg(`m${i}`))
    const st = { fail: false, empty: false }
    fakeApi({
      routes: {
        'GET /app/chat/channels/ch1/messages': (_init, url) => {
          if (st.fail) return json(500, { error: { code: 'internal', message: '' } })
          if (st.empty) return json(200, { messages: [], more: true })
          const before = url.searchParams.get('before')!
          const below = all.filter((m) => m.id < before).reverse().slice(0, 2)
          return json(200, { messages: below, more: below.at(-1)!.id > 'm0' })
        },
      },
    })
    const qc = new QueryClient()
    qc.setQueryData(KEY, log(all.slice(4), { more: true }))
    expect(await loadUntil(qc, CH, 'm1')).toBe('found')
    expect(ids(qc.getQueryData(KEY))).toEqual(['m0', 'm1', 'm2', 'm3', 'm4', 'm5'])
    // Not in the channel: between held ids, nothing read.
    expect(await loadUntil(qc, CH, 'm2x')).toBe('absent')
    // The page cap.
    qc.setQueryData(KEY, log(all.slice(4), { more: true }))
    expect(await loadUntil(qc, CH, 'm0', { maxPages: 1 })).toBe('gave_up')
    expect(ids(qc.getQueryData(KEY))).toEqual(['m2', 'm3', 'm4', 'm5'])
    // A page that brings nothing older stops the loop.
    st.empty = true
    expect(await loadUntil(qc, CH, 'm0')).toBe('gave_up')
    // A failed read.
    st.empty = false
    st.fail = true
    expect(await loadUntil(qc, CH, 'm0')).toBe('gave_up')
    // Cancelled: nothing read.
    st.fail = false
    const ctrl = new AbortController()
    ctrl.abort()
    expect(await loadUntil(qc, CH, 'm0', { signal: ctrl.signal })).toBe('gave_up')
    expect(ids(qc.getQueryData(KEY))).toEqual(['m2', 'm3', 'm4', 'm5'])
  })

  test('chat.deleted reads the owner’s reports lists again (a reported message deleted by its author or in another tab)', () => {
    const qc = new QueryClient()
    qc.setQueryData(['classes', 'chat-reports', 'k1', 'open'], { pages: [], pageParams: [] })
    events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm1' } }, qc)
    expect(qc.getQueryState(['classes', 'chat-reports', 'k1', 'open'])!.isInvalidated).toBe(true)
  })
})
