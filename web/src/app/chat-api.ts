// A class's chat (M8-T01b; backend: internal/chat, docs/specs/chat.md): the
// class's channel list (the professor's switch and the student's view), a
// channel's messages as one log per channel in the query cache (oldest
// first, older pages on demand, the live catch-up with `after`), the
// optimistic send over the socket with a browser-made client_id (REST when
// the socket is not online; a retry keeps the client_id, so the server
// stores one message), the own delete and the live handlers.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, ApiError, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { events } from '../realtime/registry'
import { isSocketError, type SocketClient } from '../realtime/socket'
import { classKeys } from '../workspace/classes-api'

export interface ChatSender {
  id: string
  name: string
  role: 'professor' | 'student'
}

export interface ChatMessage {
  id: string
  channel_id: string
  /** null: the sender's account was deleted (then a tombstone). */
  sender: ChatSender | null
  mine: boolean
  /** '' once deleted. */
  body: string
  created_at: string
  /** by: 'author', 'account' (the sender's account was deleted), 'professor' (T04), '' (the deleting account is gone). */
  deleted: { at: string; by: 'author' | 'account' | 'professor' | '' } | null
}

export interface ChatChannel {
  id: string
  kind: 'class' | 'dm'
  enabled: boolean
  can_send: boolean
  /** A DM's student member (M8-T02a). */
  member_id?: string
}

export type ChatReadOnly = '' | 'class_archived' | 'org_archived' | 'owner_inactive'

export interface ClassChat {
  class_enabled: boolean
  /** The DMs' switch (M8-T02). */
  dm_enabled: boolean
  read_only: ChatReadOnly
  channels: ChatChannel[]
}

/** A message sent from this page and not stored yet (or refused). */
export interface PendingMessage {
  client_id: string
  body: string
  status: 'sending' | 'failed'
  /** The refusal (an ApiError), when failed. */
  error: unknown
  /** When it was written, for its place and time on screen. */
  at: string
  /**
   * The id of a listed message of one's own with the same text that arrived
   * before this one's ack (its event came first): the pending one is hidden
   * meanwhile, not dropped. The ack removes it (whatever id it carries); a
   * refusal shows it again as failed.
   */
  shadowedBy?: string
}

/** A channel's messages as this page holds them. */
export interface ChannelLog {
  /** Oldest first, ids ascending (UUIDv7: commit order per channel). */
  messages: ChatMessage[]
  /** Sent from this page, not stored yet, in the order written. */
  pending: PendingMessage[]
  /** Older messages exist on the server. */
  more: boolean
  /**
   * The largest id read through a list (never an ack): the live catch-up
   * asks `after` it, so a classmate's message committed just before one's
   * own is never skipped. '' while nothing has been read.
   */
  cursor: string
}

export const CHAT_BODY_MAX = 2000
export const CHAT_PAGE = 50

/** The write and send refusals told on screen; rate_limited is told with its wait (chatErrorText). */
export const CHAT_ERRORS: Partial<Record<string, MessageKey>> = {
  chat_disabled: 'chat.error.disabled',
  class_read_only: 'chat.error.readOnly',
  read_only_impersonation: 'errors.readOnlyImpersonation',
  invalid_body: 'chat.error.body',
  not_found: 'chat.error.notFound',
  not_author: 'chat.error.notAuthor',
}

/** How a refusal reads: rate_limited with its wait, the chat's codes, else the shared messages. */
export function chatErrorText(t: TranslateFn, err: unknown): string {
  if (isApiError(err) && err.code === 'rate_limited') return t('chat.error.rateLimited', { seconds: err.retryAfter ?? 10 })
  return t(errorMessageKey(err, CHAT_ERRORS))
}

/** Why a channel takes no message (off, read only, impersonation), or null when it does. */
export function chatNotice(chat: ClassChat, channel: ChatChannel, impersonating: boolean): MessageKey | null {
  if (channel.can_send) return null
  if (!channel.enabled) return channel.kind === 'dm' ? 'chat.dm.offNotice' : 'chat.offNotice'
  if (chat.read_only === 'class_archived') return 'chat.readOnly.archived'
  if (chat.read_only !== '') return 'chat.readOnly.class'
  if (impersonating) return 'chat.readOnly.impersonation'
  return 'chat.readOnly.class'
}

const enc = encodeURIComponent

// The professor's under 'classes' (an org switch drops it); the student's
// under their class (membership.changed refetches it with the class page).
export const classChatKey = (classId: string) => ['classes', 'chat', classId] as const
export const myClassChatKey = (classId: string) => ['me', 'classes', classId, 'chat'] as const
export const chatMessagesKey = (channelId: string) => ['chat', 'messages', channelId] as const

const classChatFn =
  (classId: string) =>
  async ({ signal }: { signal: AbortSignal }) =>
    (await api.get<{ chat: ClassChat }>(`/app/classes/${enc(classId)}/chat`, { signal })).chat

export const classChatQuery = (classId: string) => queryOptions({ queryKey: classChatKey(classId), queryFn: classChatFn(classId) })
export const myClassChatQuery = (classId: string) => queryOptions({ queryKey: myClassChatKey(classId), queryFn: classChatFn(classId) })

/** Turns the class channel or the DMs on or off (the owner); the answer is the professor's list. */
export async function setChatSettings(qc: QueryClient, classId: string, settings: { class_enabled: boolean } | { dm_enabled: boolean }): Promise<ClassChat> {
  const { chat } = await api.put<{ chat: ClassChat }>(`/app/classes/${enc(classId)}/chat-settings`, settings)
  qc.setQueryData(classChatKey(classId), chat)
  void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
  return chat
}

/** Turns the class channel on or off (the owner). */
export const setClassChat = (qc: QueryClient, classId: string, enabled: boolean) => setChatSettings(qc, classId, { class_enabled: enabled })

// DMs (M8-T02b; server: docs/specs/chat.md "DMs (M8-T02a)").

/** A row of the owner's DM list: one per student who has a message in their DM. */
export interface DmSummary {
  channel_id: string
  member_id: string
  name: string
  last_message_id: string
  last_message_at: string
}

/** The owner's DM list as the page holds it: newest last message first, older pages on demand. */
export interface DmList {
  dms: DmSummary[]
  more: boolean
}

export const DM_PAGE = 50

export const dmListKey = (classId: string) => ['classes', 'chat-dms', classId] as const

function fetchDms(classId: string, before: string, signal?: AbortSignal) {
  const q = new URLSearchParams({ limit: String(DM_PAGE) })
  if (before) q.set('before', before)
  return api.get<DmList>(`/app/classes/${enc(classId)}/chat/dms?${q}`, { signal })
}

/**
 * The first page merged into what the page holds (a DM moves to the top when
 * it gets a message, so the list drifts while paging; the first page is read
 * again on each DM event). The first page's rows lead; held rows below its
 * last stay (older pages the professor opened), unless every row of the page
 * changed since (a gap: more than a page moved), then only the page is kept.
 */
export function mergeDmFirstPage(cur: DmList | undefined, page: DmList): DmList {
  if (!cur || !page.more || page.dms.length === 0) return page
  const known = new Map(cur.dms.map((d) => [d.channel_id, d.last_message_id]))
  if (!page.dms.some((d) => known.get(d.channel_id) === d.last_message_id)) return page
  const inPage = new Set(page.dms.map((d) => d.channel_id))
  const bottom = page.dms.at(-1)!.last_message_id
  const kept = cur.dms.filter((d) => !inPage.has(d.channel_id) && d.last_message_id < bottom)
  return { dms: [...page.dms, ...kept], more: kept.length > 0 ? cur.more : page.more }
}

/** The owner's DM list of a class (read whatever the switch). */
export const dmListQuery = (qc: QueryClient, classId: string) =>
  queryOptions({
    queryKey: dmListKey(classId),
    queryFn: async ({ signal }) => {
      const page = await fetchDms(classId, '', signal)
      // What is held when the answer arrives: a "Plus" that landed meanwhile stays.
      return mergeDmFirstPage(qc.getQueryData<DmList>(dmListKey(classId)), page)
    },
  })

/** The DM list's next page (keyset on the last row's last message id). */
export async function loadOlderDms(qc: QueryClient, classId: string): Promise<void> {
  const last = qc.getQueryData<DmList>(dmListKey(classId))?.dms.at(-1)
  if (!last) return
  const page = await fetchDms(classId, last.last_message_id)
  qc.setQueryData<DmList>(dmListKey(classId), (old) => {
    if (!old) return old
    const seen = new Set(old.dms.map((d) => d.channel_id))
    return { dms: [...old.dms, ...page.dms.filter((d) => !seen.has(d.channel_id))], more: page.more }
  })
}

/**
 * Opens a DM, made on first use (`201`) or the existing one (`200`): the
 * owner names the member; a student opens her own (no member).
 */
export async function openDm(qc: QueryClient, classId: string, memberId?: string): Promise<ChatChannel> {
  const { channel } = await api.post<{ channel: ChatChannel }>(`/app/classes/${enc(classId)}/chat/dms`, memberId ? { member_id: memberId } : undefined)
  // The student's list now holds it (the owner's lists only DMs with a message).
  if (!memberId) void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })
  return channel
}

interface Page {
  messages: ChatMessage[]
  more: boolean
}

function fetchPage(channelId: string, params: { before?: string; after?: string; limit?: number }, signal?: AbortSignal) {
  const q = new URLSearchParams({ limit: String(params.limit ?? CHAT_PAGE) })
  if (params.before) q.set('before', params.before)
  if (params.after) q.set('after', params.after)
  return api.get<Page>(`/app/chat/channels/${enc(channelId)}/messages?${q}`, { signal })
}

const maxId = (a: string, b: string) => (a > b ? a : b)
const byId = (a: ChatMessage, b: ChatMessage) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)

/** The server's normalization of a body (CR and CRLF to LF, ends trimmed), to match a pending one. */
export const normalizeBody = (body: string) => body.replace(/\r\n?/g, '\n').trim()

/**
 * Puts `incoming` into the log (a known id is replaced: a tombstone), ids
 * ascending. A message of one's own that arrives through a list while one
 * with the same text is still being sent (its event came before its ack)
 * hides that pending one (`shadowedBy`) until the ack or a refusal settles it.
 */
function upsert(log: ChannelLog, incoming: ChatMessage[], cursor = log.cursor): ChannelLog {
  if (incoming.length === 0 && cursor === log.cursor) return log
  const map = new Map(log.messages.map((m) => [m.id, m]))
  let pending = log.pending
  for (const m of incoming) {
    if (!map.has(m.id) && m.mine && m.deleted === null && !pending.some((p) => p.shadowedBy === m.id)) {
      const i = pending.findIndex((p) => p.status === 'sending' && !p.shadowedBy && normalizeBody(p.body) === m.body)
      if (i >= 0) pending = pending.map((p, j) => (j === i ? { ...p, shadowedBy: m.id } : p))
    }
    map.set(m.id, m)
  }
  return { ...log, messages: [...map.values()].sort(byId), pending, cursor }
}

/**
 * The newest page (newest first) merged into what the page holds now (read
 * when the answer arrives, so a catch-up or an ack that landed meanwhile is
 * kept). Held messages above the page's top always stay; a page that reaches
 * the held ones (by the cursor, the largest id read through a list) replaces
 * its range and keeps the older ones; one above the cursor leaves a gap: the
 * held ones below it go and `more` is set.
 */
export function mergeNewest(cur: ChannelLog | undefined, page: Page): ChannelLog {
  const newest = [...page.messages].reverse()
  const top = newest.reduce((c, m) => maxId(c, m.id), '')
  if (!cur) return { messages: newest, pending: [], more: page.more, cursor: top }
  const cursor = maxId(cur.cursor, top)
  const above = cur.messages.filter((m) => m.id > top)
  // Everything fits in the page: it is the whole channel (up to its top).
  if (!page.more) return { ...upsert({ ...cur, messages: above }, newest, cursor), more: false }
  const oldest = newest[0]?.id ?? ''
  // A gap between what was read and this page: start again from it.
  if (cur.cursor === '' || oldest > cur.cursor) return { ...upsert({ ...cur, messages: above }, newest, cursor), more: true }
  // Overlapping: the page replaces its range (tombstones), older and newer ones stay.
  const kept = cur.messages.filter((m) => m.id < oldest || m.id > top)
  return { ...upsert({ ...cur, messages: kept }, newest, cursor), more: cur.more }
}

/** A channel's log: the newest page first, merged into what the page already holds (a refetch keeps older pages and pending messages). */
export const chatMessagesQuery = (qc: QueryClient, channelId: string) =>
  queryOptions({
    queryKey: chatMessagesKey(channelId),
    queryFn: async ({ signal }) => {
      const page = await fetchPage(channelId, {}, signal)
      return mergeNewest(qc.getQueryData<ChannelLog>(chatMessagesKey(channelId)), page)
    },
    // Fresh through the events (chat.message, chat.deleted) and the socket's refetch on reconnect.
    staleTime: Infinity,
    // Kept for the session: a log can hold pending or failed sends of a
    // conversation that is not on screen (a DM row switched, a card hidden).
    gcTime: Infinity,
  })

/** The page before the oldest held. */
export async function loadOlder(qc: QueryClient, channelId: string): Promise<void> {
  const key = chatMessagesKey(channelId)
  const oldest = qc.getQueryData<ChannelLog>(key)?.messages[0]?.id
  if (!oldest) return
  const page = await fetchPage(channelId, { before: oldest })
  qc.setQueryData<ChannelLog>(key, (old) => old && { ...upsert(old, page.messages), more: page.more })
}

/** One catch-up per channel at a time; an event during one asks for another after it. */
const catchUps = new WeakMap<QueryClient, Map<string, { again: boolean }>>()

/** Reads the messages after the cursor (oldest first), page by page. */
export async function catchUp(qc: QueryClient, channelId: string): Promise<void> {
  let running = catchUps.get(qc)
  if (!running) catchUps.set(qc, (running = new Map()))
  const inFlight = running.get(channelId)
  if (inFlight) {
    inFlight.again = true
    return
  }
  const entry = { again: false }
  running.set(channelId, entry)
  const key = chatMessagesKey(channelId)
  try {
    do {
      entry.again = false
      // Bounded: past 20 pages behind, the newest page is read again instead.
      for (let i = 0; ; i++) {
        const cur = qc.getQueryData<ChannelLog>(key)
        if (!cur || cur.cursor === '' || i === 20) {
          await qc.invalidateQueries({ queryKey: key })
          break
        }
        const page = await fetchPage(channelId, { after: cur.cursor })
        const top = page.messages.reduce((c, m) => maxId(c, m.id), '')
        qc.setQueryData<ChannelLog>(key, (old) => old && upsert(old, page.messages, maxId(old.cursor, top)))
        if (!page.more) break
      }
    } while (entry.again)
  } catch {
    // The next event or the socket's refetch on reconnect reads them.
  } finally {
    running.delete(channelId)
  }
}

/** Reads one message again (a tombstone): its neighbour is the cursor. */
async function refreshMessage(qc: QueryClient, channelId: string, id: string): Promise<void> {
  const key = chatMessagesKey(channelId)
  const msgs = qc.getQueryData<ChannelLog>(key)?.messages ?? []
  const i = msgs.findIndex((m) => m.id === id)
  if (i < 0) return
  const prev = msgs[i - 1]?.id
  const next = msgs[i + 1]?.id
  if (!prev && !next) {
    await qc.invalidateQueries({ queryKey: key })
    return
  }
  const page = await fetchPage(channelId, prev ? { after: prev, limit: 1 } : { before: next, limit: 1 })
  qc.setQueryData<ChannelLog>(key, (old) => old && upsert(old, page.messages.filter((m) => m.id === id)))
}

function patchPending(qc: QueryClient, channelId: string, clientId: string, patch: (p: PendingMessage | undefined) => PendingMessage | null) {
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) => {
    if (!old) return old
    const i = old.pending.findIndex((p) => p.client_id === clientId)
    const next = patch(old.pending[i])
    if (i < 0) return next ? { ...old, pending: [...old.pending, next] } : old
    return { ...old, pending: next ? old.pending.map((p, j) => (j === i ? next : p)) : old.pending.filter((_, j) => j !== i) }
  })
}

/** Socket refusals that are not the server's answer to the message: REST is tried. */
const FALLBACK = new Set(['timeout', 'not_started', 'stopped', 'session_ended', 'internal', 'in_progress', 'unknown_type'])

const STATUS: Record<string, number> = { rate_limited: 429, chat_disabled: 403, read_only_impersonation: 403, not_author: 403, not_found: 404, class_read_only: 409, client_id_reused: 409 }

/** A browser-made client_id (the server's 1–64 of A–Z a–z 0–9 - _). */
export const newClientId = () => crypto.randomUUID()

/**
 * Sends `body` with `clientId` (a retry passes the same one): shown at once
 * as pending, over the socket when it is online, else (or when the socket
 * gives no answer) over REST; the stored message replaces the pending one.
 * Resolves with the refusal (an ApiError) or null.
 */
export async function sendChatMessage(socket: SocketClient, qc: QueryClient, channelId: string, clientId: string, body: string): Promise<unknown> {
  const at = new Date().toISOString()
  patchPending(qc, channelId, clientId, (p) => ({ client_id: clientId, body, status: 'sending', error: null, at: p?.at ?? at, shadowedBy: p?.shadowedBy }))
  try {
    let message: ChatMessage | undefined
    if (socket.getState().status === 'online') {
      try {
        message = (await socket.send<{ message: ChatMessage }>('chat.send', { channel_id: channelId, client_id: clientId, body }, { timeoutMs: 10_000, failOnWait: true })).message
      } catch (err) {
        if (!isSocketError(err)) throw err
        if (!FALLBACK.has(err.code)) {
          const wait = err.code === 'rate_limited' ? Number(err.message) || undefined : undefined
          throw new ApiError(STATUS[err.code] ?? 400, err.code, err.message, wait)
        }
      }
    }
    message ??= (await api.post<{ message: ChatMessage }>(`/app/chat/channels/${enc(channelId)}/messages`, { client_id: clientId, body })).message
    const stored = message
    qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) => {
      if (!old) return old
      const without = { ...old, pending: old.pending.filter((p) => p.client_id !== clientId) }
      return upsert(without, [stored])
    })
    return null
  } catch (err) {
    // Shown again as failed even if a listed message had hidden it (or it was dropped).
    patchPending(qc, channelId, clientId, (p) => ({ ...(p ?? { client_id: clientId, body, at }), status: 'failed', error: err, shadowedBy: undefined }))
    return err
  }
}

/** Drops a failed message the writer gave up on. */
export function discardPending(qc: QueryClient, channelId: string, clientId: string) {
  patchPending(qc, channelId, clientId, () => null)
}

/** Deletes one's own message: a tombstone at once, then the server's (chat.deleted) when it comes. */
export async function deleteChatMessage(qc: QueryClient, channelId: string, id: string): Promise<void> {
  await api.delete(`/app/chat/messages/${enc(id)}`)
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) =>
    old && { ...old, messages: old.messages.map((m) => (m.id === id && !m.deleted ? { ...m, body: '', deleted: { at: new Date().toISOString(), by: 'author' } } : m)) },
  )
}

/** Whether a refusal means the channel's state changed (refetch the class's list). */
export const changesChannel = (err: unknown) => isApiError(err) && ['chat_disabled', 'class_read_only', 'not_found', 'read_only_impersonation'].includes(err.code)

// Live (stored events on class:{id}, a DM's on user:{id}, ids only). An open channel reads the new
// message(s) with `after`; one not on screen is read again when it opens.
// The switch refetches the class's list on both sides and the professor's class.
function observed(qc: QueryClient, channelId: string) {
  return (qc.getQueryCache().find({ queryKey: chatMessagesKey(channelId), exact: true })?.getObserversCount() ?? 0) > 0
}

const channelOf = (data: unknown) => {
  const d = data as { channel?: unknown; id?: unknown } | undefined
  return typeof d?.channel === 'string' ? { channel: d.channel, id: typeof d.id === 'string' ? d.id : '' } : null
}

/**
 * A DM's events come on the user: topic (never class:). The owner's DM lists
 * read their first page again (the DM moved to the top, or is new); a
 * student's class list that does not hold the channel yet (the professor
 * opened it) is read again.
 */
function dmEvent(qc: QueryClient, topic: string, channelId: string) {
  if (!topic.startsWith('user:')) return
  void qc.invalidateQueries({ queryKey: ['classes', 'chat-dms'] })
  void qc.invalidateQueries({
    predicate: (q) => {
      const k = q.queryKey
      if (k.length !== 4 || k[0] !== 'me' || k[1] !== 'classes' || k[3] !== 'chat') return false
      const data = q.state.data as ClassChat | undefined
      return data !== undefined && data.dm_enabled && !data.channels.some((ch) => ch.id === channelId)
    },
  })
}

function dropStored(qc: QueryClient, channelId: string) {
  const key = chatMessagesKey(channelId)
  const log = qc.getQueryData<ChannelLog>(key)
  if (!log?.pending.length) {
    qc.removeQueries({ queryKey: key, exact: true })
    return
  }
  // An empty cursor: the next read is the newest page, as a gap.
  qc.setQueryData<ChannelLog>(key, { ...log, messages: [], cursor: '', more: true })
  void qc.invalidateQueries({ queryKey: key, exact: true, refetchType: 'none' })
}

const off = [
  events.on('chat.message', (event, qc) => {
    const c = channelOf(event.data)
    if (!c) return
    dmEvent(qc, event.topic, c.channel)
    if (observed(qc, c.channel)) void catchUp(qc, c.channel)
    else void qc.invalidateQueries({ queryKey: chatMessagesKey(c.channel), refetchType: 'none' })
  }),
  events.on('chat.deleted', (event, qc) => {
    const c = channelOf(event.data)
    if (!c) return
    if (observed(qc, c.channel)) void refreshMessage(qc, c.channel, c.id).catch(() => undefined)
    // Not on screen: read again from the newest page when it opens. Pending
    // and failed sends stay (only the stored messages are dropped).
    else dropStored(qc, c.channel)
  }),
  events.on('chat.settings', (event, qc) => {
    const classId = (event.data as { class?: unknown } | undefined)?.class
    if (typeof classId !== 'string') return
    void qc.invalidateQueries({ queryKey: classChatKey(classId) })
    void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })
    void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
    void qc.invalidateQueries({ queryKey: dmListKey(classId) })
  }),
]
import.meta.hot?.dispose(() => off.forEach((o) => o()))

/** A body split into text and links (http and https only), for rendering as text nodes and anchors. */
export type BodyPart = { text: string; href?: string }

const URL_RE = /\bhttps?:\/\/[^\s<>"]+/gi
const TRAILING = /[.,;:!?'"»…)\]}]+$/

export function splitLinks(body: string): BodyPart[] {
  const parts: BodyPart[] = []
  let last = 0
  for (const m of body.matchAll(URL_RE)) {
    let raw = m[0]
    // Trailing punctuation belongs to the sentence; a closing bracket only when unbalanced.
    for (;;) {
      const t = TRAILING.exec(raw)
      if (!t) break
      const ch = raw.at(-1)!
      const open = ch === ')' ? '(' : ch === ']' ? '[' : ch === '}' ? '{' : ''
      if (open && raw.split(open).length >= raw.split(ch).length) break
      raw = raw.slice(0, -1)
    }
    let href: string
    try {
      const u = new URL(raw)
      if (u.protocol !== 'http:' && u.protocol !== 'https:') continue
      href = u.href
    } catch {
      continue
    }
    const start = m.index
    if (start > last) parts.push({ text: body.slice(last, start) })
    parts.push({ text: raw, href })
    last = start + raw.length
  }
  if (last < body.length) parts.push({ text: body.slice(last) })
  return parts
}
