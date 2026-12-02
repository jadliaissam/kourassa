// A class's chat (M8-T01b; backend: internal/chat, docs/specs/chat.md): the
// class's channel list (the professor's switch and the student's view), a
// channel's messages as one log per channel in the query cache (oldest
// first, older pages on demand, the live catch-up with `after`), the
// optimistic send over the socket with a browser-made client_id (REST when
// the socket is not online; a retry keeps the client_id, so the server
// stores one message), the own delete and the live handlers. Attachments
// (M8-T03b): one file per message, uploaded before the send (progress,
// cancel), its id kept by a failed send for the retry. Moderation
// (M8-T04b): the owner's delete of any message, mute and unmute, the
// student's report, the owner's reports list and the jump to a message.
// Unread, typing, presence (M8-T05b): the counts (the lists' `unread` and the
// navigation's totals) refetched on the events, coalesced; the read mark;
// the typing frames; the presence query.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, ApiError, isApiError } from '../api/client'
import { uploadFile } from '../api/files'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { events } from '../realtime/registry'
import { isSocketError, type SocketClient } from '../realtime/socket'
import { meQuery } from '../auth/session'
import { classKeys } from '../workspace/classes-api'
import { Debouncer, isReading, noteTyping, ReadMarker, TypingThrottle } from './chat-live'

export interface ChatSender {
  id: string
  name: string
  role: 'professor' | 'student'
}

/** A message's attachment (M8-T03a); its bytes: GET /app/files/{id}. */
export interface ChatFile {
  id: string
  name: string
  mime: string
  size: number
}

export interface ChatMessage {
  id: string
  channel_id: string
  /** null: the sender's account was deleted (then a tombstone). */
  sender: ChatSender | null
  mine: boolean
  /** '' once deleted. */
  body: string
  /** The attachment, or null (always null on a tombstone). */
  file: ChatFile | null
  created_at: string
  /** by: 'author', 'account' (the sender's account was deleted), 'professor' (T04), '' (the deleting account is gone). */
  deleted: { at: string; by: 'author' | 'account' | 'professor' | '' } | null
  /** Reactions (UX3-T01s): per emoji, its count and whether the caller is among them. Absent from older fixtures. */
  reactions?: ChatReaction[]
  /** The quoted parent of a reply (UX3-T01s). */
  reply_to?: ChatReplyTo | null
  /** Pinned in the class channel by the owner (UX3-T01s). */
  pinned?: boolean
  /** Set when the owner marked this message as the answer to question_id (UX3-T01s). */
  answer?: { question_id: string; at: string } | null
  /** On a question: the reply marked as its answer (UX3-T01s). */
  answer_id?: string | null
}

export interface ChatReaction {
  emoji: string
  count: number
  mine: boolean
}

/** author is null for a deleted account; a deleted parent has no excerpt. */
export interface ChatReplyTo {
  id: string
  author: string | null
  excerpt: string
  deleted: boolean
}

export interface ChatChannel {
  id: string
  kind: 'class' | 'dm'
  enabled: boolean
  can_send: boolean
  /** A DM's student member (M8-T02a). */
  member_id?: string
  /** Others' live messages above the caller's read mark, up to 100 (M8-T05a). */
  unread?: number
}

export type ChatReadOnly = '' | 'class_archived' | 'org_archived' | 'owner_inactive'

/** What an attachment may be in the class's org (M8-T03b): the values the upload enforces. */
export interface ChatUpload {
  /** min(the org's limit, 10 MiB). */
  max_bytes: number
  /** Lowercased extensions. */
  types: string[]
}

export interface ClassChat {
  class_enabled: boolean
  /** The DMs' switch (M8-T02). */
  dm_enabled: boolean
  read_only: ChatReadOnly
  channels: ChatChannel[]
  /** null (or absent): no file storage, nothing can be attached. */
  upload?: ChatUpload | null
  /** The caller is muted in the class channel (M8-T04a; always false for the owner). */
  muted?: boolean
  /** When the mute ends (UX3-T04s); null while it has no end or the caller is not muted. */
  muted_until?: string | null
  /** The emoji a message may be reacted to with, in display order (UX3-T01s). */
  reaction_emojis?: string[]
}

/** A pending message's attachment: the local file (previewed from it: the uploader cannot read an unsent file). */
export interface PendingFile {
  local: File
  /** The uploaded file's id, once the bytes are in the bucket: a retry sends it again without uploading. */
  id?: string
  /** The share sent while uploading (0 to 1). */
  progress?: number
}

/** A message sent from this page and not stored yet (or refused). */
export interface PendingMessage {
  client_id: string
  body: string
  /** The attachment (M8-T03b). */
  file?: PendingFile
  /** The message it replies to (UX3-T05): quoted while pending, sent as `reply_to`, kept by a retry. */
  reply?: ChatReplyTo
  status: 'uploading' | 'sending' | 'failed'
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

/** The platform's cap on an attachment (M8 decision 7); the org's limit can be lower (ChatUpload). */
export const CHAT_FILE_MAX_BYTES = 10 << 20
const FILE_NAME_MAX = 255

/** Shown inline (M8 decision 7); every other type is a download chip. */
const INLINE_IMAGES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])
export const isInlineImage = (mime: string) => INLINE_IMAGES.has(mime)
/** The local file's preview in the composer and a pending row: the same types, by extension (as the server derives them). */
export const isImageName = (name: string) => /\.(png|jpe?g|gif|webp)$/i.test(name)

/** A file name's lowercased extension, as the server takes it ('' without one). */
export function extensionOf(name: string): string {
  const base = name.trim()
  const dot = base.lastIndexOf('.')
  return dot < 0 || dot === base.length - 1 ? '' : base.slice(dot + 1).toLowerCase()
}

/** The `accept` of the file input: the org's extensions. */
export const acceptOf = (upload: ChatUpload) => upload.types.map((t) => `.${t}`).join(',')

/** A refusal of the browser's check, with what the message needs. */
export type FileRefusal = { key: MessageKey; max?: number }

/**
 * The browser's check before anything is sent, with the values the upload
 * enforces in the class's org (`upload`, from the chat's list): a name of
 * 1–255 characters, one of the org's types, not empty, at most the org's
 * limit (10 MiB at most). The server's refusals stay the fallback.
 */
export function checkChatFile(file: File, upload: ChatUpload): FileRefusal | null {
  const name = file.name.trim()
  if (name === '' || [...name].length > FILE_NAME_MAX) return { key: 'files.error.invalid_name' }
  if (!upload.types.includes(extensionOf(name))) return { key: 'files.error.type_not_allowed' }
  if (file.size === 0) return { key: 'files.error.invalid_size' }
  if (file.size > upload.max_bytes) return { key: 'chat.error.fileTooLarge', max: upload.max_bytes }
  return null
}

/**
 * Refusals a retry cannot change: the same file is refused again, and a
 * muted writer (M8-T04b) is refused until the owner lifts the mute. The
 * failed row offers only "Abandonner".
 */
const FINAL = new Set(['type_not_allowed', 'file_too_large', 'invalid_name', 'invalid_size', 'chat_muted', 'invalid_reply'])
export const canRetry = (err: unknown) => !(isApiError(err) && FINAL.has(err.code))

/** The write and send refusals told on screen; rate_limited is told with its wait (chatErrorText). */
export const CHAT_ERRORS: Partial<Record<string, MessageKey>> = {
  chat_disabled: 'chat.error.disabled',
  class_read_only: 'chat.error.readOnly',
  read_only_impersonation: 'errors.readOnlyImpersonation',
  invalid_body: 'chat.error.body',
  not_found: 'chat.error.notFound',
  not_author: 'chat.error.notAuthor',
  invalid_file: 'chat.error.file',
  file_too_large: 'files.error.file_too_large',
  type_not_allowed: 'files.error.type_not_allowed',
  invalid_name: 'files.error.invalid_name',
  invalid_size: 'files.error.invalid_size',
  files_not_configured: 'files.error.files_not_configured',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  upload_refused: 'files.error.upload_refused',
  chat_muted: 'chat.error.muted',
  already_reported: 'chat.error.alreadyReported',
  message_deleted: 'chat.error.messageDeleted',
  not_reportable: 'chat.error.notReportable',
  invalid_reason: 'chat.error.reason',
  member_not_found: 'chat.mute.unknown',
  invalid_reply: 'chat.error.invalidReply',
  invalid_emoji: 'chat.error.invalidEmoji',
  pin_limit: 'chat.error.pinLimit',
  not_a_reply: 'chat.error.notAReply',
  not_class_channel: 'chat.error.notClassChannel',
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
  // Muted (M8-T04b): the class channel only; her DM keeps its composer (offered only while the DMs are on).
  if (chat.muted && channel.kind === 'class') return chat.dm_enabled ? 'chat.muted' : 'chat.mutedNoDm'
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
  /** The student's messages above the owner's read mark, up to 100 (M8-T05a). */
  unread?: number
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

/** A pending message and a stored one carry the same attachment (by its id once uploaded, else none on either). */
const sameFile = (p: PendingMessage, m: ChatMessage) => (p.file?.id ?? null) === (m.file?.id ?? null)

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
      const i = pending.findIndex((p) => p.status === 'sending' && !p.shadowedBy && normalizeBody(p.body) === m.body && sameFile(p, m))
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

const STATUS: Record<string, number> = {
  rate_limited: 429,
  chat_disabled: 403,
  read_only_impersonation: 403,
  not_author: 403,
  not_found: 404,
  class_read_only: 409,
  client_id_reused: 409,
  invalid_file: 400,
  upload_missing: 409,
  upload_mismatch: 409,
  files_not_configured: 503,
  chat_muted: 403,
  invalid_reply: 400,
}

/** Refusals after which the uploaded file cannot be sent: a retry uploads it again. */
const STALE_FILE = new Set(['invalid_file', 'upload_missing', 'upload_mismatch'])

/** The uploads in flight, by channel and client_id: a cancel aborts the PUT. */
const uploads = new Map<string, AbortController>()
const uploadKey = (channelId: string, clientId: string) => `${channelId}\n${clientId}`

/** A browser-made client_id (the server's 1–64 of A–Z a–z 0–9 - _). */
export const newClientId = () => crypto.randomUUID()

/**
 * Sends `body` (and `file`, or the pending one's on a retry) with `clientId`
 * (a retry passes the same one): shown at once as pending; the file is
 * uploaded first (progress on the pending row; `cancelChatUpload` aborts it)
 * unless an earlier attempt already did; then over the socket when it is
 * online, else (or when the socket gives no answer) over REST; the stored
 * message replaces the pending one. Resolves with the refusal (an ApiError)
 * or null (also when cancelled).
 */
export async function sendChatMessage(
  socket: SocketClient,
  qc: QueryClient,
  channelId: string,
  clientId: string,
  body: string,
  file?: File,
  /** `null`: no quote, whatever a failed attempt held (the quoted message is gone). */
  replyTo?: ChatReplyTo | null,
): Promise<unknown> {
  const at = new Date().toISOString()
  const held = qc.getQueryData<ChannelLog>(chatMessagesKey(channelId))?.pending.find((p) => p.client_id === clientId)
  const reply = replyTo === null ? undefined : (replyTo ?? held?.reply)
  let attached: PendingFile | undefined = file ? { local: file } : held?.file
  const upload = attached !== undefined && attached.id === undefined
  patchPending(qc, channelId, clientId, (p) => ({
    client_id: clientId,
    body,
    file: attached && { ...attached, progress: upload ? 0 : undefined },
    reply,
    status: upload ? 'uploading' : 'sending',
    error: null,
    at: p?.at ?? at,
    shadowedBy: p?.shadowedBy,
  }))
  const key = uploadKey(channelId, clientId)
  const ctrl = new AbortController()
  try {
    if (attached && upload) {
      uploads.set(key, ctrl)
      let shown = 0
      const local = attached.local
      const uploaded = await uploadFile({ purpose: 'chat_attachment', channel_id: channelId, file: local }, ctrl.signal, (sent) => {
        // Every 5 %: one cache write per step, not per network event.
        const pct = Math.floor(sent * 20) * 5
        if (pct === shown) return
        shown = pct
        patchPending(qc, channelId, clientId, (p) => (p?.file ? { ...p, file: { ...p.file, progress: pct / 100 } } : (p ?? null)))
      })
      uploads.delete(key)
      attached = { local, id: uploaded.id }
      const done = attached
      patchPending(qc, channelId, clientId, (p) => (p ? { ...p, file: done, status: 'sending' } : null))
    }
    const fileId = attached?.id
    const payload = { client_id: clientId, body, ...(fileId ? { file_id: fileId } : {}), ...(reply ? { reply_to: reply.id } : {}) }
    let message: ChatMessage | undefined
    if (socket.getState().status === 'online') {
      try {
        message = (await socket.send<{ message: ChatMessage }>('chat.send', { channel_id: channelId, ...payload }, { timeoutMs: 10_000, failOnWait: true })).message
      } catch (err) {
        if (!isSocketError(err)) throw err
        if (!FALLBACK.has(err.code)) {
          const wait = err.code === 'rate_limited' ? Number(err.message) || undefined : undefined
          throw new ApiError(STATUS[err.code] ?? 400, err.code, err.message, wait)
        }
      }
    }
    message ??= (await api.post<{ message: ChatMessage }>(`/app/chat/channels/${enc(channelId)}/messages`, payload)).message
    const stored = message
    qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) => {
      if (!old) return old
      const without = { ...old, pending: old.pending.filter((p) => p.client_id !== clientId) }
      return upsert(without, [stored])
    })
    if (stored.file) void qc.invalidateQueries({ queryKey: ['chat', 'files', channelId] })
    return null
  } catch (err) {
    // Cancelled: the pending one is already gone.
    if (ctrl.signal.aborted) return null
    // A file the server will not take is uploaded again by the retry.
    const keep = attached && (isApiError(err) && STALE_FILE.has(err.code) ? { local: attached.local } : { local: attached.local, id: attached.id })
    // Shown again as failed even if a listed message had hidden it (or it was dropped).
    patchPending(qc, channelId, clientId, (p) => ({ ...(p ?? { client_id: clientId, body, at }), file: keep, reply, status: 'failed', error: err, shadowedBy: undefined }))
    return err
  } finally {
    if (uploads.get(key) === ctrl) uploads.delete(key)
  }
}

/** Cancels an upload in flight (the PUT is aborted) and drops its pending message. */
export function cancelChatUpload(qc: QueryClient, channelId: string, clientId: string) {
  uploads.get(uploadKey(channelId, clientId))?.abort()
  patchPending(qc, channelId, clientId, () => null)
}

/** Drops a failed message the writer gave up on. */
export const discardPending = cancelChatUpload

/**
 * Deletes a message: one's own, or (the class's owner, M8-T04b) anyone's in
 * the class's channels. The tombstone at once ("par l'auteur" for one's own,
 * "par l'enseignant" for another's), then the server's (chat.deleted).
 */
export async function deleteChatMessage(qc: QueryClient, channelId: string, id: string): Promise<void> {
  await api.delete(`/app/chat/messages/${enc(id)}`)
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) =>
    old && {
      ...old,
      messages: old.messages.map((m) =>
        m.id === id && !m.deleted ? { ...m, body: '', file: null, deleted: { at: new Date().toISOString(), by: m.mine ? 'author' : 'professor' } } : m,
      ),
    },
  )
  clearAnswerLinks(qc, channelId, id)
  void qc.invalidateQueries({ queryKey: ['chat', 'files', channelId] })
  // A reported message now reads as a tombstone in the reports list.
  void qc.invalidateQueries({ queryKey: ['classes', 'chat-reports'] })
}

// Reactions, pins, answers (UX3-T05; server: docs/specs/chat.md "Reactions, replies, pins, answers").

/** A pinned message as one line of text: its body, else its file's name. */
export const pinText = (m: ChatMessage) => (m.body.replace(/\s+/g, ' ').trim() || m.file?.name || '').trim()

export const chatPinsKey = (channelId: string) => ['chat', 'pins', channelId] as const

/** The pinned messages of the class channel, newest pin first (at most 10). */
export const chatPinsQuery = (channelId: string) =>
  queryOptions({
    queryKey: chatPinsKey(channelId),
    queryFn: ({ signal }) => api.get<{ messages: ChatMessage[] }>(`/app/chat/channels/${enc(channelId)}/pins`, { signal }),
    retry: false,
  })

/** Changes a held message (the thread's log and the pinned list), if held. */
export function patchMessage(qc: QueryClient, channelId: string, id: string, fn: (m: ChatMessage) => ChatMessage) {
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) => old && { ...old, messages: old.messages.map((m) => (m.id === id ? fn(m) : m)) })
  qc.setQueryData<{ messages: ChatMessage[] }>(chatPinsKey(channelId), (old) => old && { messages: old.messages.map((m) => (m.id === id ? fn(m) : m)) })
}

/** A reaction's count set (a chip leaves at 0); `mine` is kept. */
export function withReactionCount(m: ChatMessage, emoji: string, count: number): ChatMessage {
  const cur = m.reactions ?? []
  const has = cur.some((r) => r.emoji === emoji)
  const next = has ? cur.map((r) => (r.emoji === emoji ? { ...r, count } : r)) : [...cur, { emoji, count, mine: false }]
  return { ...m, reactions: next.filter((r) => r.count > 0) }
}

export function withReactionMine(m: ChatMessage, emoji: string, active: boolean): ChatMessage {
  const cur = m.reactions ?? []
  if (!cur.some((r) => r.emoji === emoji)) return active ? { ...m, reactions: [...cur, { emoji, count: 1, mine: true }] } : m
  return { ...m, reactions: cur.map((r) => (r.emoji === emoji ? { ...r, mine: active } : r)) }
}

/** The owner's mark of a reply as the answer to `questionId` (or its removal), on the answer and on the question. */
export function applyAnswered(qc: QueryClient, channelId: string, id: string, questionId: string, answered: boolean) {
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) =>
    old && {
      ...old,
      messages: old.messages.map((m) => {
        if (m.id === id) return { ...m, answer: answered ? { question_id: questionId, at: new Date().toISOString() } : null }
        // The mark moves: the question's earlier answer loses it.
        if (answered && m.answer?.question_id === questionId) return { ...m, answer: null }
        if (m.id === questionId) return answered ? { ...m, answer_id: id } : m.answer_id === id ? { ...m, answer_id: null } : m
        return m
      }),
    },
  )
}

/**
 * A deleted message's links go with it: its question loses `answer_id`, its
 * replies lose `answer`, and the replies quoting it say "deleted" (no excerpt).
 */
function clearAnswerLinks(qc: QueryClient, channelId: string, id: string) {
  const quoted = (m: ChatMessage): ChatMessage => (m.reply_to?.id === id ? { ...m, reply_to: { ...m.reply_to, deleted: true, excerpt: '' } } : m)
  const clear = (m: ChatMessage): ChatMessage => quoted(m.answer_id === id ? { ...m, answer_id: null } : m.answer?.question_id === id ? { ...m, answer: null } : m)
  qc.setQueryData<ChannelLog>(chatMessagesKey(channelId), (old) => old && { ...old, messages: old.messages.map(clear) })
  qc.setQueryData<{ messages: ChatMessage[] }>(chatPinsKey(channelId), (old) => old && { messages: old.messages.filter((m) => m.id !== id).map(clear) })
}

/** Toggles (or sets, with `on`) the caller's reaction; the answer's full list replaces the message's. */
export async function toggleReaction(qc: QueryClient, channelId: string, id: string, emoji: string, on?: boolean): Promise<void> {
  const r = await api.put<{ reactions: ChatReaction[] }>(`/app/chat/messages/${enc(id)}/reaction`, { emoji, ...(on === undefined ? {} : { on }) })
  patchMessage(qc, channelId, id, (m) => ({ ...m, reactions: r.reactions }))
}

/** Pins or unpins (the owner, class channel); the pinned list is read again. */
export async function setPinned(qc: QueryClient, channelId: string, id: string, pinned: boolean): Promise<void> {
  if (pinned) await api.put(`/app/chat/messages/${enc(id)}/pin`, undefined)
  else await api.delete(`/app/chat/messages/${enc(id)}/pin`)
  patchMessage(qc, channelId, id, (m) => ({ ...m, pinned }))
  await qc.invalidateQueries({ queryKey: chatPinsKey(channelId) })
}

/** Marks a reply as the answer to its question, or removes the mark (the owner). */
export async function setAnswered(qc: QueryClient, channelId: string, m: ChatMessage, answered: boolean): Promise<void> {
  if (answered) await api.put(`/app/chat/messages/${enc(m.id)}/answer`, undefined)
  else await api.delete(`/app/chat/messages/${enc(m.id)}/answer`)
  const q = m.reply_to?.id ?? m.answer?.question_id
  if (q) applyAnswered(qc, channelId, m.id, q, answered)
}

/** Whether a refusal means the channel's state changed (refetch the class's list); a mute too (M8-T04b). */
export const changesChannel = (err: unknown) =>
  isApiError(err) && ['chat_disabled', 'class_read_only', 'not_found', 'read_only_impersonation', 'chat_muted'].includes(err.code)

// Moderation (M8-T04b; server: docs/specs/chat.md "Moderation (M8-T04a)").

/** The answer of a mute or an unmute. */
export interface ChatMute {
  member_id: string
  muted: boolean
  muted_at: string | null
  /** When the mute ends (UX3-T04s); null when it has no end or the member is not muted. */
  until?: string | null
}

/**
 * Mutes or unmutes a member in the class channel (the owner). The members
 * lists and the member's details carry `chat_muted_at`: read again.
 */
export async function setChatMute(qc: QueryClient, classId: string, memberId: string, muted: boolean): Promise<ChatMute> {
  const { mute } = await api.put<{ mute: ChatMute }>(`/app/classes/${enc(classId)}/members/${enc(memberId)}/chat-mute`, { muted })
  void qc.invalidateQueries({ queryKey: ['classes', 'members', classId] })
  void qc.invalidateQueries({ queryKey: ['classes', 'member', classId] })
  return mute
}

export const REPORT_REASON_MAX = 300

/** A reason's length as the server counts it (code points after the body's normalization). */
export const reasonLength = (reason: string) => [...normalizeBody(reason)].length

/** A student reports a classmate's (or the professor's) live message in the class channel; a blank reason is none. */
export async function reportChatMessage(messageId: string, reason: string, kind?: ReportKind): Promise<void> {
  const r = normalizeBody(reason)
  // The phone sheet (UX3-T07) names the kind; the desktop dialog sends the note alone.
  await api.post(`/app/chat/messages/${enc(messageId)}/report`, { ...(kind && { kind }), ...(r && { reason: r }) })
}

export type ReportStatus = 'open' | 'handled'

/** A row of the owner's reports list. */
export interface ChatReport {
  id: string
  /** As the channel shows it to the owner (a tombstone has no body and no file). */
  message: ChatMessage
  reporter: { id: string; name: string }
  /** The details the reporter wrote (the old name of `details`). */
  reason: string | null
  /** The reason enum (UX3-T04s), never null ("other" for a report made without one). */
  kind?: ReportKind
  details?: string | null
  created_at: string
  handled_at: string | null
  /** What the owner decided (UX3-T04s); null while open. */
  decision?: ReportDecision | null
}

/** Moderation v2 (UX3-T04s; server: docs/specs/chat.md "Moderation v2 (UX3-T04s)"). Types only: the screens are UX3-T06 and UX3-T07. */
export type ReportKind = 'disrespectful' | 'spam' | 'cheating' | 'personal_data' | 'other'
export type ReportDecisionKind = 'delete' | 'mute' | 'warn' | 'dismiss'

export interface ReportDecision {
  kind: ReportDecisionKind
  /** The author was also warned by private message (always true for `warn`). */
  warned: boolean
  /** The end of the mute decided; null: no end, or not a mute. */
  mute_until: string | null
  at: string
}

/** The body of POST .../chat/reports/{reportId}/decision. */
export interface ReportDecisionInput {
  decision: ReportDecisionKind
  /** With `mute` only: in the future, within a year; none: no end. */
  mute_until?: string
  /** The warning's text (pre-filled by the client, edited by the owner); required for `warn`, optional alongside any other decision. */
  warn?: { text: string }
}

export interface ReportAuthor {
  member_id: string
  name: string
}

export interface ReportHistoryItem {
  id: string
  kind: ReportKind
  created_at: string
  handled_at: string | null
  decision: ReportDecision | null
  message_id: string
}

export interface ReportStats {
  semester: string
  since: string
  until: string
  messages: number
  reports: number
  deleted: number
  muted: number
  warned: number
  dismissed: number
}

/** GET .../chat/reports/{reportId}: the report in context, the author's history (at most 20) and semester stats; `author` is null when she is gone. */
export interface ReportReview {
  report: ChatReport
  author: ReportAuthor | null
  stats: ReportStats | null
  history: ReportHistoryItem[]
  context: { messages: ChatMessage[]; more: boolean; more_after: boolean; target: string }
}

/** A row of GET .../chat/decisions (keyset on `before_at` + `before`, the previous page's last decision time and report id). */
export interface RecentDecision {
  report_id: string
  message_id: string
  kind: ReportKind
  decision: ReportDecision
  decided_by: string | null
  author: ReportAuthor | null
}

export interface ReportsPage {
  reports: ChatReport[]
  more: boolean
  /** Open and handled totals (UX3-T04s), for the filters' counts. */
  counts?: { open: number; handled: number }
}

export const REPORTS_PAGE = 50

export const chatReportsKey = (classId: string, status: ReportStatus) => ['classes', 'chat-reports', classId, status] as const

/** The owner's reports of a class, newest first, keyset on the report's id ("Plus"). */
export const chatReportsQuery = (classId: string, status: ReportStatus) =>
  infiniteQueryOptions({
    queryKey: chatReportsKey(classId, status),
    queryFn: ({ pageParam, signal }) => {
      const q = new URLSearchParams({ status, limit: String(REPORTS_PAGE) })
      if (pageParam) q.set('before', pageParam)
      return api.get<ReportsPage>(`/app/classes/${enc(classId)}/chat/reports?${q}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => (last.more ? last.reports.at(-1)?.id : undefined),
  })

/** What the jump to a message found: held, not in the channel, or not reached (too old, a failed read, cancelled). */
export type FindResult = 'found' | 'absent' | 'gave_up'

/**
 * Brings a message into the log for the jump from a report: older pages are
 * read until it is held, the channel has no older message, or `maxPages`
 * pages were read. Ids grow with time, so once the oldest held id is below
 * it and it is not held, it is not in the channel ('absent'). The page cap,
 * a page that brings nothing older, a failed read or the signal (checked
 * between pages) give up.
 */
export async function loadUntil(qc: QueryClient, channelId: string, id: string, { signal, maxPages = 20 }: { signal?: AbortSignal; maxPages?: number } = {}): Promise<FindResult> {
  const key = chatMessagesKey(channelId)
  for (let i = 0; ; i++) {
    if (signal?.aborted) return 'gave_up'
    const log = qc.getQueryData<ChannelLog>(key)
    if (!log) return 'gave_up'
    if (log.messages.some((m) => m.id === id)) return 'found'
    const oldest = log.messages[0]?.id
    if (!log.more || (oldest !== undefined && oldest < id)) return 'absent'
    if (i === maxPages) return 'gave_up'
    try {
      await loadOlder(qc, channelId)
    } catch {
      return 'gave_up'
    }
    // No progress (an empty page that still says "more"): stop rather than ask again.
    if (qc.getQueryData<ChannelLog>(key)?.messages[0]?.id === oldest) return 'gave_up'
  }
}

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

// Unread, typing, presence (M8-T05b; server: docs/specs/chat.md "Unread,
// typing, presence (M8-T05a)").

/** The navigation's totals: per class (absent: 0), and the sum; each capped at 100. */
export interface ChatUnread {
  classes: { class_id: string; unread: number }[]
  total: number
}

export const chatUnreadKey = ['chat', 'unread'] as const

/** The totals of the active org (the server counts the caller's classes there): one entry per org, so a switch never shows the other org's. */
export const chatUnreadQuery = (orgId: string | null | undefined) =>
  queryOptions({
    queryKey: [...chatUnreadKey, orgId ?? ''] as const,
    queryFn: async ({ signal }) => api.get<ChatUnread>('/app/chat/unread', { signal }),
  })

/** A class's total in the navigation's answer. */
export const classUnread = (data: ChatUnread | undefined, classId: string) => data?.classes.find((c) => c.class_id === classId)?.unread ?? 0

const isMyClassChat = (k: readonly unknown[]) => k.length === 4 && k[0] === 'me' && k[1] === 'classes' && k[3] === 'chat'

/** The lists on screen that carry `unread`: the class lists (both sides) and the owner's DM lists. Only those on screen refetch. */
function refetchChatLists(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ['classes', 'chat'] })
  void qc.invalidateQueries({ queryKey: ['classes', 'chat-dms'] })
  void qc.invalidateQueries({ predicate: (q) => isMyClassChat(q.queryKey) })
}

/** Every count the screens show, now: the navigation's totals and the lists (a reconnect). */
export function refetchChatCounts(qc: QueryClient) {
  totalsDebouncer(qc).flush()
  void qc.invalidateQueries({ queryKey: chatUnreadKey })
  refetchChatLists(qc)
}

/** How long the lists on screen wait for more events before they are read again (a burst of messages is one refetch). */
export const COUNTS_COALESCE_MS = 300
/** The navigation's totals (on every page): read again 1 s after the last event, at the latest 3 s after the first of a burst. */
export const TOTALS_DEBOUNCE_MS = 1000
export const TOTALS_MAX_WAIT_MS = 3000
const countTimers = new WeakMap<QueryClient, ReturnType<typeof setTimeout>>()
const totals = new WeakMap<QueryClient, Debouncer>()

function totalsDebouncer(qc: QueryClient): Debouncer {
  let d = totals.get(qc)
  if (!d) {
    d = new Debouncer(() => void qc.invalidateQueries({ queryKey: chatUnreadKey }), TOTALS_DEBOUNCE_MS, TOTALS_MAX_WAIT_MS)
    totals.set(qc, d)
  }
  return d
}

/**
 * The counts are read again from the server (never by local arithmetic):
 * the lists on screen once for the events of the next COUNTS_COALESCE_MS,
 * the navigation's totals with a trailing debounce (TOTALS_DEBOUNCE_MS,
 * at most TOTALS_MAX_WAIT_MS after the first event).
 */
export function scheduleChatCounts(qc: QueryClient) {
  totalsDebouncer(qc).call()
  if (countTimers.has(qc)) return
  countTimers.set(
    qc,
    setTimeout(() => {
      countTimers.delete(qc)
      refetchChatLists(qc)
    }, COUNTS_COALESCE_MS),
  )
}

/** The badge of a channel this tab just marked read: 0 at once in the lists that hold it (the refetch confirms). */
function clearChannelBadge(qc: QueryClient, channelId: string) {
  // A project's discussion (the unread count on its page's tab, PX-T03) and the
  // project lists' unread flag (PX-T06), which is read again.
  for (const root of [['projects'], ['me', 'projects']]) {
    const queryKey = [...root, 'chat']
    type Held = { channel: { id: string; unread: number } }
    qc.setQueriesData<Held>({ queryKey }, (old) =>
      old?.channel.id === channelId && old.channel.unread > 0 ? { ...old, channel: { ...old.channel, unread: 0 } } : old,
    )
    if (qc.getQueriesData<Held>({ queryKey }).some(([, data]) => data?.channel.id === channelId)) {
      void qc.invalidateQueries({ queryKey: [...root, 'list'] })
    }
  }
  const patchChat = (old: ClassChat | undefined) =>
    old && old.channels.some((c) => c.id === channelId && c.unread)
      ? { ...old, channels: old.channels.map((c) => (c.id === channelId ? { ...c, unread: 0 } : c)) }
      : old
  qc.setQueriesData<ClassChat>({ queryKey: ['classes', 'chat'] }, patchChat)
  qc.setQueriesData<ClassChat>({ predicate: (q) => isMyClassChat(q.queryKey) }, patchChat)
  qc.setQueriesData<DmList>({ queryKey: ['classes', 'chat-dms'] }, (old) =>
    old && old.dms.some((d) => d.channel_id === channelId && d.unread)
      ? { ...old, dms: old.dms.map((d) => (d.channel_id === channelId ? { ...d, unread: 0 } : d)) }
      : old,
  )
}

/** `PUT /app/chat/channels/{id}/read`: monotonic on the server; never sent under impersonation (the caller checks). */
export async function markChannelRead(qc: QueryClient, channelId: string, lastReadId: string): Promise<void> {
  await api.put(`/app/chat/channels/${enc(channelId)}/read`, { last_read_id: lastReadId })
  clearChannelBadge(qc, channelId)
  scheduleChatCounts(qc)
}

const markers = new WeakMap<QueryClient, { account: string; marker: ReadMarker }>()

/**
 * The tab's read marks: one sender per query client and account (forward
 * only across every conversation of the tab). Another account signed in
 * here (login, logout, impersonation) gets a new one: the old one's waiting
 * marks are dropped, and a mark that fires after a switch is not sent.
 */
export function readMarker(qc: QueryClient): ReadMarker {
  const account = qc.getQueryData(meQuery.queryKey)?.id ?? ''
  const cur = markers.get(qc)
  if (cur?.account === account) return cur.marker
  cur?.marker.cancelAll()
  const marker = new ReadMarker((channelId, id) => {
    if ((qc.getQueryData(meQuery.queryKey)?.id ?? '') !== account) return Promise.reject(new Error('account changed'))
    return markChannelRead(qc, channelId, id)
  })
  markers.set(qc, { account, marker })
  return marker
}

const typingThrottles = new WeakMap<SocketClient, TypingThrottle>()

/**
 * The composer's typing frame (`chat.typing {channel_id}`): at most one per
 * 3 s per channel, only while the socket is online (a frame is never queued
 * for a reconnect: it would be stale), its answer ignored. The caller sends
 * only from a composer that may send (not muted there, not read only, not
 * an impersonation).
 */
export function sendTyping(socket: SocketClient, channelId: string) {
  if (socket.getState().status !== 'online') return
  let th = typingThrottles.get(socket)
  if (!th) {
    th = new TypingThrottle()
    typingThrottles.set(socket, th)
  }
  if (!th.take(channelId)) return
  socket.send('chat.typing', { channel_id: channelId }, { timeoutMs: 5000 }).catch(() => undefined)
}

/** `GET /app/classes/{id}/chat/presence`: the owner's online students, a student's professor. Never stored on the server. */
export interface ChatPresence {
  online_member_ids?: string[]
  professor_online?: boolean
  /** People of the class with a live socket now (active students and the professor); no identity. Computed per call. */
  online_count: number
}

/** Asked again every minute while the tab is visible (TanStack pauses the interval in a hidden tab) and on the tab's return. */
export const PRESENCE_EVERY_MS = 60_000

export const chatPresenceQuery = (classId: string) =>
  queryOptions({
    queryKey: ['chat', 'presence', classId] as const,
    queryFn: async ({ signal }) => api.get<ChatPresence>(`/app/classes/${enc(classId)}/chat/presence`, { signal }),
    staleTime: 30_000,
    refetchInterval: PRESENCE_EVERY_MS,
    refetchIntervalInBackground: false,
    retry: false,
  })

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

export type ChannelEventListener = (type: 'chat.message' | 'chat.deleted', channelId: string, messageId: string, qc: QueryClient) => void
const channelListeners = new Set<ChannelEventListener>()

/** Subscribe to `chat.message` / `chat.deleted` events without registering duplicate handlers on `events`. */
export function onChannelEvent(fn: ChannelEventListener): () => void {
  channelListeners.add(fn)
  return () => channelListeners.delete(fn)
}

const off = [
  events.on('chat.message', (event, qc) => {
    const c = channelOf(event.data)
    if (!c) return
    channelListeners.forEach((fn) => fn('chat.message', c.channel, c.id, qc))
    dmEvent(qc, event.topic, c.channel)
    if (observed(qc, c.channel)) {
      // The shared files change only when a new message carries a file.
      const held = new Set(qc.getQueryData<ChannelLog>(chatMessagesKey(c.channel))?.messages.map((m) => m.id))
      void catchUp(qc, c.channel).then(() => {
        const log = qc.getQueryData<ChannelLog>(chatMessagesKey(c.channel))
        if (log?.messages.some((m) => m.file && !held.has(m.id))) void qc.invalidateQueries({ queryKey: ['chat', 'files', c.channel] })
      })
    } else void qc.invalidateQueries({ queryKey: chatMessagesKey(c.channel), refetchType: 'none' })
    // The counts (M8-T05b), unless the channel is being read here: its mark follows, and its chat.read refetches them.
    if (!isReading(c.channel)) scheduleChatCounts(qc)
  }),
  events.on('chat.deleted', (event, qc) => {
    const c = channelOf(event.data)
    if (!c) return
    channelListeners.forEach((fn) => fn('chat.deleted', c.channel, c.id, qc))
    clearAnswerLinks(qc, c.channel, c.id)
    void qc.invalidateQueries({ queryKey: ['chat', 'files', c.channel] })
    if (observed(qc, c.channel)) void refreshMessage(qc, c.channel, c.id).catch(() => undefined)
    // Not on screen: read again from the newest page when it opens. Pending
    // and failed sends stay (only the stored messages are dropped).
    else dropStored(qc, c.channel)
    // A reported message deleted (by its author, or in another tab): the owner's reports lists show the tombstone.
    void qc.invalidateQueries({ queryKey: ['classes', 'chat-reports'] })
    // A tombstone never counts (M8-T05a): an unread one leaves the badges.
    scheduleChatCounts(qc)
  }),
  events.on('chat.message_reaction', (event, qc) => {
    const d = event.data as { channel?: unknown; id?: unknown; emoji?: unknown; count?: unknown } | undefined
    if (typeof d?.channel !== 'string' || typeof d.id !== 'string' || typeof d.emoji !== 'string' || typeof d.count !== 'number') return
    const { emoji, count } = d
    patchMessage(qc, d.channel, d.id, (m) => withReactionCount(m, emoji, count))
  }),
  events.on('chat.reaction_mine', (event, qc) => {
    const d = event.data as { channel?: unknown; id?: unknown; emoji?: unknown; active?: unknown } | undefined
    if (typeof d?.channel !== 'string' || typeof d.id !== 'string' || typeof d.emoji !== 'string' || typeof d.active !== 'boolean') return
    const { emoji, active } = d
    patchMessage(qc, d.channel, d.id, (m) => withReactionMine(m, emoji, active))
  }),
  events.on('chat.message_pinned', (event, qc) => {
    const d = event.data as { channel?: unknown; id?: unknown; pinned?: unknown } | undefined
    if (typeof d?.channel !== 'string' || typeof d.id !== 'string' || typeof d.pinned !== 'boolean') return
    const pinned = d.pinned
    patchMessage(qc, d.channel, d.id, (m) => ({ ...m, pinned }))
    void qc.invalidateQueries({ queryKey: chatPinsKey(d.channel) })
  }),
  events.on('chat.message_answered', (event, qc) => {
    const d = event.data as { channel?: unknown; id?: unknown; question_id?: unknown; answered?: unknown } | undefined
    if (typeof d?.channel !== 'string' || typeof d.id !== 'string' || typeof d.question_id !== 'string' || typeof d.answered !== 'boolean') return
    applyAnswered(qc, d.channel, d.id, d.question_id, d.answered)
  }),
  events.on('chat.settings', (event, qc) => {
    const classId = (event.data as { class?: unknown } | undefined)?.class
    if (typeof classId !== 'string') return
    void qc.invalidateQueries({ queryKey: classChatKey(classId) })
    void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })
    void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
    void qc.invalidateQueries({ queryKey: dmListKey(classId) })
    void qc.invalidateQueries({ queryKey: chatUnreadKey })
  }),
  // The reader's mark moved (M8-T05a; her own user: topic, this tab's or another's): the counts are read again.
  events.on('chat.read', (event, qc) => {
    if (!channelOf(event.data)) return
    scheduleChatCounts(qc)
  }),
  // Ephemeral: who is typing where (shown 5 s; the screen ignores the viewer's own account).
  events.on('chat.typing', (event) => {
    const d = event.data as { channel?: unknown; account_id?: unknown; name?: unknown; name_ar?: unknown } | undefined
    if (typeof d?.channel !== 'string' || typeof d.account_id !== 'string') return
    noteTyping(d.channel, d.account_id, typeof d.name === 'string' ? d.name : '', Date.now(), typeof d.name_ar === 'string' ? d.name_ar : null)
  }),
  // A mute or an unmute, on the member's own user: topic (M8-T04a): her list says `muted` and `can_send`.
  events.on('chat.mute', (event, qc) => {
    const classId = (event.data as { class?: unknown } | undefined)?.class
    if (typeof classId !== 'string') return
    void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })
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
