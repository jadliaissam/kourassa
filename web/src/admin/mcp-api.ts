// The platform admin's AI connector (MCP) screens (backend: internal/oauth
// admin.go and internal/mcp admin.go; spec docs/specs/mcp.md "Admin
// screens", "Usage dashboard and alerts" and their "As built" notes): usage,
// a professor's usage and limits, alerts, settings and providers. Days are
// Casablanca days (`YYYY-MM-DD`), as the server counts them.
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import type { McpGrant, McpProviderRef } from '../app/mcp-api'
import { mcpAlertCountKey } from './mcp-alert-count'

const enc = encodeURIComponent

/** The server's zone for MCP days and quotas. */
export const MCP_TIME_ZONE = 'Africa/Casablanca'
/** The dashboard's range: 7 days by default, 31 at most; hourly bars up to 14 days. */
export const DEFAULT_RANGE_DAYS = 7
export const MAX_RANGE_DAYS = 31
export const HOURLY_MAX_DAYS = 14

export { MCP_TABS, type McpTab } from './mcp-tabs'
export { mcpAlertCountQuery } from './mcp-alert-count'

export interface Counts {
  calls: number
  writes: number
  errors: number
  refused: number
}

export interface UsageTotals extends Counts {
  active_professors: number
  connected_professors: number
  active_grants: number
}

export interface HourPoint extends Counts {
  hour: string
}

export interface DayPoint extends Counts {
  day: string
}

export interface ProviderUsage extends Counts {
  id: string
  name: string | null
  professors: number
}

export interface Ref {
  id: string
  name: string
}

export interface Limits {
  calls_per_minute: number
  calls_per_day: number
  writes_per_hour: number
}

export interface ProfessorLoad {
  id: string
  name: string
  alt_name: string
  email: string
  orgs: Ref[]
  calls_today: number
  /** Today's calls as a percentage of the effective daily quota (0 to 100+, one decimal); null when the quota is 0. */
  quota_percent: number | null
  refused_today: number
  writes_hour: number
  calls_range: number
  limits: { effective: Limits; overridden: boolean; enabled: boolean }
  last_call_at: string | null
  providers: Ref[]
}

export interface UsageDashboard {
  from: string
  to: string
  timezone: string
  totals: UsageTotals
  hourly_from: string | null
  hourly_to: string | null
  hourly: HourPoint[]
  daily: DayPoint[]
  providers: ProviderUsage[]
  professors: ProfessorLoad[]
  next_cursor: string | null
}

export interface Override {
  enabled: boolean | null
  calls_per_minute: number | null
  calls_per_day: number | null
  writes_per_hour: number | null
  note: string | null
  updated_at?: string
}

export interface LimitsView {
  override: Override
  global: Limits
  effective: Limits
  enabled: boolean
}

export interface AdminGrant extends McpGrant {
  revoked_at: string | null
  revoked_reason: string | null
}

export interface ProfessorUsage {
  professor: { id: string; name: string; alt_name: string; email: string }
  days: number
  from: string
  to: string
  timezone: string
  totals: Counts
  daily: DayPoint[]
  tools: (Counts & { tool: string })[]
  calls_today: number
  quota_percent: number | null
  refused_today: number
  writes_hour: number
  grants: AdminGrant[]
  limits: LimitsView
  overridden: boolean
}

export type AlertKind = 'warning' | 'reached' | 'repeated' | 'global_capacity'

export interface McpAlert {
  id: string
  kind: AlertKind | string
  limit: 'minute' | 'day' | 'writes_hour' | 'capacity_day' | string
  limit_value: number
  window_start: string
  created_at: string
  read_at: string | null
  professor: { id: string; name: string; alt_name: string } | null
}

export interface McpSettings {
  enabled: boolean
  calls_per_minute: number
  calls_per_day: number
  writes_per_hour: number
  alerts_enabled: boolean
  alert_warn_percent: number
  alert_email: boolean
  global_capacity_per_day: number | null
  alert_warning: boolean
  alert_repeated_email: boolean
  alert_capacity_email: boolean
  effective_capacity_per_day?: number
  updated_at?: string
}

export type MatchKind = 'cimd_host' | 'redirect_host'

export interface ProviderMatch {
  kind: MatchKind
  value: string
}

export interface McpProvider extends McpProviderRef {
  enabled: boolean
  matches: ProviderMatch[]
  professors: number
  created_at: string
  updated_at: string
}

export interface ProviderInput {
  name: string
  logo_url: string | null
  enabled: boolean
  matches: ProviderMatch[]
}

export const mcpAdminKeys = {
  all: ['admin', 'mcp'] as const,
  usage: (from: string, to: string) => ['admin', 'mcp', 'usage', from, to] as const,
  professor: (id: string) => ['admin', 'mcp', 'professor', id] as const,
  alerts: (unread: boolean) => ['admin', 'mcp', 'alerts', unread] as const,
  alertsAll: ['admin', 'mcp', 'alerts'] as const,
  alertCount: mcpAlertCountKey,
  settings: ['admin', 'mcp', 'settings'] as const,
  providers: ['admin', 'mcp', 'providers'] as const,
}

const PAGE = 50

export const mcpUsageQuery = (from: string, to: string) =>
  infiniteQueryOptions({
    queryKey: mcpAdminKeys.usage(from, to),
    queryFn: ({ pageParam, signal }) =>
      api.get<UsageDashboard>(
        `/app/admin/mcp/usage?from=${enc(from)}&to=${enc(to)}&limit=${PAGE}${pageParam ? `&cursor=${enc(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
  })

export const professorMcpUsageQuery = (id: string, days = 30) =>
  queryOptions({
    queryKey: [...mcpAdminKeys.professor(id), days],
    queryFn: ({ signal }) => api.get<ProfessorUsage>(`/app/admin/professors/${enc(id)}/mcp-usage?days=${days}`, { signal }),
  })

export const revokeProfessorGrant = (professorId: string, grantId: string) =>
  api.post<undefined>(`/app/admin/professors/${enc(professorId)}/mcp-grants/${enc(grantId)}/revoke`)

export const putProfessorLimits = (id: string, body: Omit<Override, 'updated_at'>) =>
  api.put<{ limits: LimitsView }>(`/app/admin/professors/${enc(id)}/mcp-limits`, body).then((r) => r.limits)

export const deleteProfessorLimits = (id: string) =>
  api.delete<{ limits: LimitsView }>(`/app/admin/professors/${enc(id)}/mcp-limits`).then((r) => r.limits)

export const mcpAlertsQuery = (unread: boolean) =>
  infiniteQueryOptions({
    queryKey: mcpAdminKeys.alerts(unread),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ alerts: McpAlert[]; next_cursor: string | null }>(
        `/app/admin/mcp/alerts?limit=${PAGE}${unread ? '&unread=1' : ''}${pageParam ? `&cursor=${enc(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
  })

/** The sidebar's unread count, read again every minute while a page is open. */
export const markMcpAlertsRead = (body: { ids: string[] } | { all: true }) =>
  api.post<{ marked: number }>('/app/admin/mcp/alerts/read', body)

export const mcpSettingsQuery = queryOptions({
  queryKey: mcpAdminKeys.settings,
  queryFn: ({ signal }) => api.get<{ settings: McpSettings }>('/app/admin/mcp/settings', { signal }).then((r) => r.settings),
})

/** Saves every setting (the read-only figures are not sent back). */
export const putMcpSettings = (s: McpSettings) =>
  api
    .put<{ settings: McpSettings }>('/app/admin/mcp/settings', {
      enabled: s.enabled,
      calls_per_minute: s.calls_per_minute,
      calls_per_day: s.calls_per_day,
      writes_per_hour: s.writes_per_hour,
      alerts_enabled: s.alerts_enabled,
      alert_warn_percent: s.alert_warn_percent,
      alert_email: s.alert_email,
      global_capacity_per_day: s.global_capacity_per_day,
      alert_warning: s.alert_warning,
      alert_repeated_email: s.alert_repeated_email,
      alert_capacity_email: s.alert_capacity_email,
    })
    .then((r) => r.settings)

export const mcpProvidersQuery = queryOptions({
  queryKey: mcpAdminKeys.providers,
  queryFn: ({ signal }) => api.get<{ providers: McpProvider[] }>('/app/admin/mcp/providers', { signal }).then((r) => r.providers),
})

export const createMcpProvider = (p: ProviderInput) =>
  api.post<{ provider: McpProvider }>('/app/admin/mcp/providers', p).then((r) => r.provider)

export const updateMcpProvider = (id: string, p: ProviderInput) =>
  api.put<{ provider: McpProvider }>(`/app/admin/mcp/providers/${enc(id)}`, p).then((r) => r.provider)

export const deleteMcpProvider = (id: string) => api.delete<undefined>(`/app/admin/mcp/providers/${enc(id)}`)

/** The quota bar's colour: amber from 80 %, red from 100 % of the daily quota. */
export type QuotaTone = 'ok' | 'warning' | 'danger'
export function quotaTone(percent: number | null | undefined): QuotaTone {
  if (percent == null) return 'ok'
  if (percent >= 100) return 'danger'
  if (percent >= 80) return 'warning'
  return 'ok'
}

/** Today in Casablanca, `YYYY-MM-DD`. */
export function mcpToday(now: Date = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone: MCP_TIME_ZONE, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now)
}

/** `day` moved by `n` calendar days. */
export function addDays(day: string, n: number): string {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

/** Days from `from` to `to`, both included (0 or less when `to` is before `from`). */
export function rangeDays(from: string, to: string): number {
  const ms = Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)
  return Number.isFinite(ms) ? Math.round(ms / 86_400_000) + 1 : 0
}

const DAY_RE = /^\d{4}-\d{2}-\d{2}$/

/** The range's problem, if any: an empty or misordered range, or longer than 31 days. */
export function rangeError(from: string, to: string): 'invalid' | 'tooLong' | null {
  if (!DAY_RE.test(from) || !DAY_RE.test(to)) return 'invalid'
  const n = rangeDays(from, to)
  if (n < 1) return 'invalid'
  return n > MAX_RANGE_DAYS ? 'tooLong' : null
}

/** A limit field: empty inherits (null), else a whole number 0 to 1 000 000; undefined when invalid. */
export function parseLimit(v: string): number | null | undefined {
  const s = v.trim()
  if (s === '') return null
  if (!/^\d+$/.test(s)) return undefined
  const n = Number(s)
  return n <= 1_000_000 ? n : undefined
}

/** Unread first, each group newest first (the order the pages came in). */
export function unreadFirst(alerts: McpAlert[]): McpAlert[] {
  return [...alerts.filter((a) => !a.read_at), ...alerts.filter((a) => a.read_at)]
}
