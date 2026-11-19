// AI keys, bring your own key (M9-T01b; server: backend/internal/ai,
// docs/specs/ai.md "Keys"). A professor's own keys (`/app/ai/keys`) and an
// org's keys, set by the platform admin (`/app/admin/orgs/{id}/ai/keys`), have
// the same shape. The key itself is sent once and never comes back: a read
// shows the provider, label, model, base URL and the last four characters.
// Without AI_KEYRING on the server every route answers 503 ai_unavailable.
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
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
}

/** A PUT's body: `key` left out keeps the stored key (label and model only). */
export interface AiKeyInput {
  key?: string
  label: string
  model: string
  base_url?: string | null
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
  })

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
export type AiRequestStatus = 'queued' | 'running' | 'done' | 'failed'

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
}

export const isSettled = (r: AiRequest | undefined) => r?.status === 'done' || r?.status === 'failed'

export const aiRequestKey = (id: string) => ['ai', 'requests', id] as const

export const aiRequestQuery = (id: string) =>
  queryOptions({
    queryKey: aiRequestKey(id),
    queryFn: ({ signal }) => api.get<AiRequest>(`/app/ai/requests/${encodeURIComponent(id)}`, { signal }),
    // A settled request never changes again.
    staleTime: (q) => (isSettled(q.state.data) ? Infinity : 0),
  })

export const testAiKey = (p: Provider) => api.post<{ id: string; status: AiRequestStatus }>(`/app/ai/keys/${p}/test`)

const off = events.on('ai.request_done', (event, queryClient) => {
  const id = (event.data as { id?: unknown } | undefined)?.id
  if (typeof id === 'string') void queryClient.invalidateQueries({ queryKey: aiRequestKey(id) })
})
import.meta.hot?.dispose(off)
