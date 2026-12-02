// Chat search, jump to a message and shared files (UX3-T03s). Types and
// fetchers only: UX3-T06 builds the screens. Server: docs/specs/chat.md
// ("Search, jump, shared files (UX3-T03s)").
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import type { ChatFile, ChatMessage, ChatSender } from './chat-api'

export type ChatSearchScope = 'all' | 'messages' | 'people' | 'files'

/** A range of a highlight's text, in UTF-16 code units (what `String.slice` indexes), end exclusive. */
export interface ChatSpan {
  start: number
  end: number
}

/** A text cut (at most 160 characters) around its first match; cut_start / cut_end: the original goes on. */
export interface ChatHighlight {
  text: string
  cut_start: boolean
  cut_end: boolean
  matches: ChatSpan[]
}

export interface ChatSearchChannel {
  id: string
  kind: 'class' | 'dm'
  member_id?: string
  member_name?: string
  /** Matches among the searched messages, counted on its own up to 1000. */
  matches: number
  /** The channel has live messages older than the window searched (its newest 2000): a match there may be missing. */
  partial: boolean
  /** Time of the oldest message searched; null for an empty channel. */
  searched_from: string | null
}

export interface ChatMessageHit {
  id: string
  channel_id: string
  channel_kind: 'class' | 'dm'
  sender: ChatSender | null
  mine: boolean
  created_at: string
  excerpt: ChatHighlight
  file: ChatFile | null
}

export interface ChatFileHit {
  message_id: string
  channel_id: string
  channel_kind: 'class' | 'dm'
  sender: ChatSender | null
  created_at: string
  file: ChatFile
  name: ChatHighlight
}

export interface ChatPersonHit {
  id: string
  name: ChatHighlight
  /** The other name version with its own highlight, or null without an Arabic name (NAMES.md decision 9). */
  alt_name: ChatHighlight | null
  role: 'professor' | 'student'
  /** The caller's readable DM with this person; null for herself and when there is none. */
  dm_channel_id: string | null
}

/** Counts per scope, exact up to 1000 (`capped`: only the 1000 cap cut a list; per-channel coverage is `channels[].partial`); `all` is their sum ("Résultat 1 sur N"). */
export interface ChatSearchTotals {
  all: number
  messages: number
  people: number
  files: number
  capped: boolean
}

export interface ChatHitPage<T> {
  hits: T[]
  more: boolean
  /** Passed back as `cursor` with the same scope, query and filters; '' on the last page. */
  next_cursor: string
}

export interface ChatSearchResult {
  query: string
  scope: ChatSearchScope
  /** Told with the first page only: null when `cursor` is set. */
  totals: ChatSearchTotals | null
  /** Every readable conversation with its matches and its coverage; empty when `cursor` is set. */
  channels: ChatSearchChannel[]
  messages: ChatHitPage<ChatMessageHit> | null
  files: ChatHitPage<ChatFileHit> | null
  people: ChatPersonHit[] | null
}

export interface ChatSearchParams {
  q: string
  scope?: ChatSearchScope
  /** Author account id (De). */
  from?: string
  /** RFC 3339, inclusive / exclusive (the org's time zone is the caller's to apply). */
  since?: string
  until?: string
  channel?: string
  /** Only with scope messages or files. */
  cursor?: string
  limit?: number
}

const enc = encodeURIComponent

export function chatSearchPath(classId: string, p: ChatSearchParams): string {
  const qs = new URLSearchParams({ q: p.q })
  for (const k of ['scope', 'from', 'since', 'until', 'channel', 'cursor'] as const) if (p[k]) qs.set(k, p[k])
  if (p.limit) qs.set('limit', String(p.limit))
  return `/app/classes/${enc(classId)}/chat/search?${qs}`
}

/** `GET /app/classes/{id}/chat/search`: only what the caller can already read, among each channel's newest 2000 messages (see `channels[].partial`). */
export const chatSearchQuery = (classId: string, p: ChatSearchParams) =>
  queryOptions({
    queryKey: ['chat', 'search', classId, p] as const,
    queryFn: ({ signal }) => api.get<ChatSearchResult>(chatSearchPath(classId, p), { signal }),
    retry: false,
  })

/** `GET /app/chat/channels/{id}/around/{messageId}`: newest first like the page; more: older exist; more_after: newer exist. */
export interface ChatWindow {
  messages: ChatMessage[]
  more: boolean
  more_after: boolean
  target: string
}

export const chatWindowQuery = (channelId: string, messageId: string, limit?: number) =>
  queryOptions({
    queryKey: ['chat', 'window', channelId, messageId, limit ?? null] as const,
    queryFn: ({ signal }) => api.get<ChatWindow>(`/app/chat/channels/${enc(channelId)}/around/${enc(messageId)}${limit ? `?limit=${limit}` : ''}`, { signal }),
    retry: false,
  })

/** An attachment shared in a channel; its bytes: GET /app/files/{id}. */
export interface ChatSharedFile {
  message_id: string
  file: ChatFile
  sender: ChatSender | null
  created_at: string
}

export interface ChatSharedFiles {
  files: ChatSharedFile[]
  more: boolean
}

/** `GET /app/chat/channels/{id}/files?before=`: newest first, keyset on the message id. */
export const chatSharedFilesQuery = (channelId: string, before?: string) =>
  queryOptions({
    queryKey: ['chat', 'files', channelId, before ?? null] as const,
    queryFn: ({ signal }) => api.get<ChatSharedFiles>(`/app/chat/channels/${enc(channelId)}/files${before ? `?before=${enc(before)}` : ''}`, { signal }),
    retry: false,
  })

/** The shared files read page by page ("Voir plus"): keyset on the last row's message id. */
export const chatSharedFilesInfiniteQuery = (channelId: string) =>
  infiniteQueryOptions({
    queryKey: ['chat', 'files', channelId, 'pages'] as const,
    queryFn: ({ pageParam, signal }) =>
      api.get<ChatSharedFiles>(`/app/chat/channels/${enc(channelId)}/files${pageParam ? `?before=${enc(pageParam)}` : ''}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => (last.more ? last.files.at(-1)?.message_id : undefined),
    retry: false,
  })

/**
 * The search read page by page ("Voir plus"): the first page carries the totals
 * and the channels, the next ones (scope messages or files only) the `cursor`
 * the previous page gave, as the server wants it (URL-encoded by URLSearchParams).
 */
export const chatSearchInfiniteQuery = (classId: string, p: Omit<ChatSearchParams, 'cursor'>) =>
  infiniteQueryOptions({
    queryKey: ['chat', 'search', classId, p, 'pages'] as const,
    queryFn: ({ pageParam, signal }) => api.get<ChatSearchResult>(chatSearchPath(classId, { ...p, cursor: pageParam || undefined }), { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => {
      const page = last.scope === 'messages' ? last.messages : last.scope === 'files' ? last.files : null
      return page?.more && page.next_cursor ? page.next_cursor : undefined
    },
    retry: false,
  })
