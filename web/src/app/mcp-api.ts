// The AI connector (MCP) for professors (backend: internal/oauth, spec
// docs/specs/mcp.md "Consent page" and "Grants and revocation"): the consent
// page's request, approve and deny, and the account card's connected
// assistants. The admin's screens are in admin/mcp-api.ts.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'

export const SCOPE_READ = 'kourassa.read'
export const SCOPE_WRITE = 'kourassa.write'

/** An accepted AI provider as Kourassa lists it (its logo is never the client's own). */
export interface McpProviderRef {
  id: string
  name: string
  logo_url: string | null
}

export interface ConsentOrg {
  id: string
  name: string
}

/** GET /app/oauth/requests/{id}. */
export interface ConsentRequest {
  id: string
  /** What the client says it is; only `verified` clients are vouched for by their provider's host. */
  client: { name: string; kind: string; domain: string; verified: boolean }
  provider: McpProviderRef
  /** Where the browser goes after the answer. */
  redirect_host: string
  scopes: string[]
  expires_at: string
  orgs: ConsentOrg[]
  active_org_id: string | null
}

const enc = encodeURIComponent

export const consentKeys = {
  request: (id: string) => ['oauth', 'request', id] as const,
}

/** The request: opening it binds it to the professor. Read once; a refetch after the answer would be a 404. */
export const consentRequestQuery = (id: string) =>
  queryOptions({
    queryKey: consentKeys.request(id),
    queryFn: ({ signal }) => api.get<{ request: ConsentRequest }>(`/app/oauth/requests/${enc(id)}`, { signal }).then((r) => r.request),
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    retry: false,
  })

export const approveConsent = (id: string, body: { org_id: string; scopes: string[] }) =>
  api.post<{ redirect_to: string }>(`/app/oauth/requests/${enc(id)}/approve`, body)

export const denyConsent = (id: string) => api.post<{ redirect_to: string }>(`/app/oauth/requests/${enc(id)}/deny`)

/** The codes the authorization endpoint sends to /oauth/consent?error= (and a few the consent API answers). */
export const CONSENT_ERROR_CODES = [
  'invalid_request',
  'invalid_client',
  'invalid_redirect_uri',
  'unauthorized_client',
  'access_denied',
  'mcp_disabled',
] as const
export type ConsentErrorCode = (typeof CONSENT_ERROR_CODES)[number]

export function consentErrorCode(v: unknown): ConsentErrorCode | 'other' {
  return CONSENT_ERROR_CODES.includes(v as ConsentErrorCode) ? (v as ConsentErrorCode) : 'other'
}

/** One of the professor's connected assistants (GET /app/mcp/grants). */
export interface McpGrant {
  id: string
  provider: McpProviderRef
  client: { name: string; kind: string; verified: boolean }
  org: ConsentOrg
  scopes: string[]
  created_at: string
  last_used_at: string | null
}

export const mcpGrantsKey = ['mcp', 'grants'] as const

export const mcpGrantsQuery = queryOptions({
  queryKey: mcpGrantsKey,
  queryFn: ({ signal }) => api.get<{ grants: McpGrant[] }>('/app/mcp/grants', { signal }).then((r) => r.grants),
})

export const revokeMcpGrant = (id: string) => api.delete<undefined>(`/app/mcp/grants/${enc(id)}`)

/** The address professors give their AI client: this site's /mcp. */
export function mcpServerUrl(origin: string = window.location.origin): string {
  return `${origin.replace(/\/+$/, '')}/mcp`
}
