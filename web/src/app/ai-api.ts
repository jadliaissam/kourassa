// AI keys, bring your own key (M9-T01b; server: backend/internal/ai,
// docs/specs/ai.md "Keys"). A professor's own keys (`/app/ai/keys`) and an
// org's keys, set by the platform admin (`/app/admin/orgs/{id}/ai/keys`), have
// the same shape. The key itself is sent once and never comes back: a read
// shows the provider, label, model, base URL and the last four characters.
// Without AI_KEYRING on the server every route answers 503 ai_unavailable.
import { infiniteQueryOptions, keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { events } from '../realtime/registry'
import type { MessageKey } from '../i18n/messages'

export const PROVIDERS = ['openai', 'anthropic', 'gemini'] as const
export type Provider = (typeof PROVIDERS)[number]

export const PROVIDER_NAME: Record<Provider, MessageKey> = {
  openai: 'ai.provider.openai',
  anthropic: 'ai.provider.anthropic',
  gemini: 'ai.provider.gemini',
}

/** AI is off on the server (no AI_KEYRING). */
export const isAiOff = (err: unknown) => isApiError(err) && err.code === 'ai_unavailable'

/** The model a new key starts with (editable: a model name is not a secret, and lists change). */
export const DEFAULT_MODEL: Record<Provider, string> = {
  openai: 'gpt-4.1-mini',
  anthropic: 'claude-sonnet-5-5',
  gemini: 'gemini-2.5-flash',
}

export interface AiKey {
  provider: Provider
  label: string
  model: string
  /** OpenAI-compatible only; null: the default (api.openai.com). */
  base_url: string | null
  last4: string
  updated_at: string
  /** Optional prices per million tokens, USD (M9-T06a), for the usage estimate. */
  price_in_per_mtok: number | null
  price_out_per_mtok: number | null
}

/** A PUT's body: `key` left out keeps the stored key (label and model only). */
export interface AiKeyInput {
  key?: string
  label: string
  model: string
  base_url?: string | null
  /** Left out keeps the stored price, null clears it; the dialog always sends both. */
  price_in_per_mtok?: number | null
  price_out_per_mtok?: number | null
}

/** Whose keys: the signed-in professor's, or an org's (platform admin). */
export type KeyScope = { kind: 'own' } | { kind: 'org'; orgId: string }

const base = (s: KeyScope) => (s.kind === 'own' ? '/app/ai/keys' : `/app/admin/orgs/${encodeURIComponent(s.orgId)}/ai/keys`)

export const aiKeys = (s: KeyScope) => (s.kind === 'own' ? (['ai', 'keys', 'own'] as const) : (['admin', 'ai', s.orgId, 'keys'] as const))

export const aiKeysQuery = (s: KeyScope) =>
  queryOptions({
    queryKey: aiKeys(s),
    queryFn: async ({ signal }) => (await api.get<{ keys: AiKey[] }>(base(s), { signal })).keys,
    // 503 (AI off), 404 (an impersonating admin): an answer, not a hiccup.
    retry: false,
    // No name in it: a language switch keeps it (and the key rows with their test result).
    meta: { sameInEveryLanguage: true },
  })

// The key dialog's price fields (M9-T06b).
/** Arabic-Indic digits (an Arabic keyboard) as ASCII ones. */
export const westernDigits = (s: string) => s.replace(/[\u0660-\u0669]/g, (d) => String(d.charCodeAt(0) - 0x0660))

/** A typed price: empty is null (no price), else 0..100000 with a dot or a comma; undefined: invalid. */
export function parsePrice(raw: string): number | null | undefined {
  const v = westernDigits(raw.trim()).replace(/[,\u066b]/, '.')
  if (v === '') return null
  if (!/^\d{1,6}(\.\d{1,4})?$/.test(v)) return undefined
  const n = Number(v)
  return n <= 100000 ? n : undefined
}

export const putAiKey = (s: KeyScope, p: Provider, input: AiKeyInput) => api.put<AiKey>(`${base(s)}/${p}`, input)
export const deleteAiKey = (s: KeyScope, p: Provider) => api.delete<undefined>(`${base(s)}/${p}`)

export interface AiClass {
  id: string
  title: string
  owner_name: string
  archived: boolean
  org_key_enabled: boolean
}

interface AiClassPage {
  classes: AiClass[]
  next: { after_title: string; after_id: string } | null
}

export const aiClassesKey = (orgId: string) => ['admin', 'ai', orgId, 'classes'] as const

/** The org's classes with the org-key switch, by title, 100 a page. */
export const aiClassesQuery = (orgId: string) =>
  infiniteQueryOptions({
    queryKey: aiClassesKey(orgId),
    queryFn: ({ pageParam, signal }) => {
      const q = pageParam ? `?after_title=${encodeURIComponent(pageParam.after_title)}&after_id=${encodeURIComponent(pageParam.after_id)}` : ''
      return api.get<AiClassPage>(`/app/admin/orgs/${encodeURIComponent(orgId)}/ai/classes${q}`, { signal })
    },
    initialPageParam: null as AiClassPage['next'],
    getNextPageParam: (last) => last.next ?? undefined,
    retry: false,
  })

export const setAiClassOrgKey = (orgId: string, classId: string, enabled: boolean) =>
  api.put<{ id: string; org_key_enabled: boolean }>(`/app/admin/orgs/${encodeURIComponent(orgId)}/ai/classes/${encodeURIComponent(classId)}`, {
    org_key_enabled: enabled,
  })

// The key test (M9-T02c; server: docs/specs/ai.md "Request pipeline"). A
// tiny request through the professor's own key: the POST answers 202 with the
// request's id, the worker calls the provider, and `ai.request_done {id}` on
// the professor's user: topic says it settled. Nothing polls: the event (or
// the socket's refetch after a gap) reads the request again.
export type AiRequestStatus = 'queued' | 'running' | 'done' | 'failed' | 'canceled'

export interface AiRequest {
  id: string
  kind: string
  provider: Provider
  model: string
  status: AiRequestStatus
  error_code: string | null
  /** The provider's own short code (`invalid_api_key`…), when it gave one. */
  provider_code: string | null
  tokens_in: number
  tokens_out: number
  created_at: string
  finished_at: string | null
  /** A done `page` request's text (AI-T02s), kept one hour. */
  markdown?: string
  /** A done `roster` request's students read from the photo, kept one hour. */
  students?: { institutional_id: string; last_name: string; first_name: string; name_ar: string; email: string; group: string }[]
}

export const isSettled = (r: AiRequest | undefined) => r?.status === 'done' || r?.status === 'failed' || r?.status === 'canceled'

export const aiRequestKey = (id: string) => ['ai', 'requests', id] as const
/** The admin's read of a request of its own (the org key test, AI-T01). */
export const adminAiRequestKey = (id: string) => ['admin', 'ai', 'requests', id] as const

/** `scope` picks the professor's read or the admin's (same view); default: the professor's. */
export const aiRequestQuery = (id: string, scope: KeyScope = { kind: 'own' }) =>
  queryOptions({
    queryKey: scope.kind === 'own' ? aiRequestKey(id) : adminAiRequestKey(id),
    queryFn: ({ signal }) =>
      api.get<AiRequest>(`${scope.kind === 'own' ? '/app/ai/requests' : '/app/admin/ai/requests'}/${encodeURIComponent(id)}`, { signal }),
    // A settled request never changes again.
    staleTime: (q) => (isSettled(q.state.data) ? Infinity : 0),
    // Codes only (the screen words them): a language switch keeps it.
    meta: { sameInEveryLanguage: true },
  })

export const testAiKey = (s: KeyScope, p: Provider) =>
  api.post<{ id: string; status: AiRequestStatus }>(
    s.kind === 'own' ? `/app/ai/keys/${p}/test` : `/app/admin/orgs/${encodeURIComponent(s.orgId)}/ai/keys/${p}/test`,
  )

// Caps and usage (M9-T06; server: docs/specs/ai.md "Caps and usage"). The
// professor's month is Casablanca's; an org's budget and usage use the org's
// zone. The server names the month it answered for (`month`, YYYY-MM).
export type KeySource = 'professor' | 'org'

export interface AiUsageRow {
  provider: Provider
  key_source: KeySource
  requests: number
  tokens_in: number
  tokens_out: number
  /** USD; only for the professor's own key, when both prices are set. */
  estimate_usd: number | null
}

export interface AiUsage {
  month: string
  rows: AiUsageRow[]
  requests: number
  tokens_in: number
  tokens_out: number
  monthly_requests_limit: number
  per_minute_limit: number
}

export interface OrgAiUsageRow {
  professor_id: string
  professor_name: string
  provider: Provider
  requests: number
  tokens_in: number
  tokens_out: number
  estimate_usd: number | null
}

export interface OrgAiUsage {
  month: string
  rows: OrgAiUsageRow[]
  requests: number
  tokens_in: number
  tokens_out: number
  monthly_tokens: number
}

/** `null`: this month (the server's answer names it). */
export type Month = string | null

const monthQuery = (m: Month) => (m ? `?month=${encodeURIComponent(m)}` : '')

/** Every usage query of a key scope (a key's prices change its estimates). */
export const usageScopeKey = (s: KeyScope) => (s.kind === 'own' ? (['ai', 'usage'] as const) : (['admin', 'ai', s.orgId, 'usage'] as const))

export const aiUsageKey = (m: Month) => ['ai', 'usage', m ?? 'current'] as const

export const aiUsageQuery = (m: Month) =>
  queryOptions({
    queryKey: aiUsageKey(m),
    queryFn: ({ signal }) => api.get<AiUsage>(`/app/ai/usage${monthQuery(m)}`, { signal }),
    // Another month keeps the last answer on screen while it loads.
    placeholderData: keepPreviousData,
    retry: false,
  })

export const orgAiUsageKey = (orgId: string, m: Month) => ['admin', 'ai', orgId, 'usage', m ?? 'current'] as const

export const orgAiUsageQuery = (orgId: string, m: Month) =>
  queryOptions({
    queryKey: orgAiUsageKey(orgId, m),
    queryFn: ({ signal }) => api.get<OrgAiUsage>(`/app/admin/orgs/${encodeURIComponent(orgId)}/ai/usage${monthQuery(m)}`, { signal }),
    placeholderData: keepPreviousData,
    retry: false,
  })

export const setOrgAiBudget = (orgId: string, monthlyTokens: number) =>
  api.put<{ monthly_tokens: number }>(`/app/admin/orgs/${encodeURIComponent(orgId)}/ai/budget`, { monthly_tokens: monthlyTokens })

/** The months a usage page offers, newest first: from 2026-01 up to `current` (YYYY-MM). */
export function monthsUpTo(current: string): string[] {
  const m = /^(\d{4})-(\d{2})$/.exec(current)
  if (!m) return []
  let y = Number(m[1])
  let mo = Number(m[2])
  const out: string[] = []
  while (y > 2026 || (y === 2026 && mo >= 1)) {
    out.push(`${y}-${String(mo).padStart(2, '0')}`)
    if (out.length >= 36) break
    mo -= 1
    if (mo === 0) {
      mo = 12
      y -= 1
    }
  }
  return out
}

const off = events.on('ai.request_done', (event, queryClient) => {
  const id = (event.data as { id?: unknown } | undefined)?.id
  if (typeof id === 'string') void queryClient.invalidateQueries({ queryKey: aiRequestKey(id) })
  // The admin's own request (the org key test, AI-T01), on the admin's user: topic.
  if (typeof id === 'string') void queryClient.invalidateQueries({ queryKey: adminAiRequestKey(id) })
  // A settled request changes the professor's tokens (the usage card, if shown).
  void queryClient.invalidateQueries({ queryKey: ['ai', 'usage'] })
  void queryClient.invalidateQueries({ queryKey: ['admin', 'ai'], predicate: (q) => q.queryKey[3] === 'usage' })
  // A generation settled (M9-T04b): its course's list and drafts (workspace/ai-drafts-api).
  void queryClient.invalidateQueries({ queryKey: ['ai', 'generations'] })
  void queryClient.invalidateQueries({ queryKey: ['ai', 'drafts'] })
  // A grading suggestion settled (M9-T05b): the grader's list (workspace/ai-suggest-api).
  void queryClient.invalidateQueries({ queryKey: ['ai', 'suggestions'] })
})
import.meta.hot?.dispose(off)
