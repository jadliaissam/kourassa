// Admin console: institutions (orgs). Server side: backend/internal/orgs.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { usageQuery } from '../api/files'
import type { MediaSlot } from '../api/media-image'

export interface Org {
  id: string
  name: string
  slug: string
  timezone: string
  locale_default: 'fr' | 'ar'
  /** null: the server default. */
  upload_max_bytes: number | null
  /** File extensions without the dot; null: the server default. */
  upload_types: string[] | null
  grade_email_enabled: boolean
  /** Public survey links (answered with no account) are allowed; off: every link answers 404. */
  public_surveys_enabled: boolean
  /** The logo's file; null: none. */
  logo_file_id: string | null
  banner_file_id?: string | null
  /** Presigned URLs of the two images; null: none, or no file storage. */
  logo_url?: string | null
  banner_url?: string | null
  archived_at: string | null
  created_at: string
}

export type OrgStatus = 'active' | 'archived' | 'all'

/** What the settings form saves (PUT sends the whole object). */
export type OrgSettings = Pick<
  Org,
  'name' | 'slug' | 'timezone' | 'locale_default' | 'upload_max_bytes' | 'upload_types' | 'grade_email_enabled'
>

/** What the create dialog sends; the overrides start at the defaults. */
export type NewOrg = Pick<Org, 'name' | 'slug' | 'timezone' | 'locale_default'>

interface OrgPage {
  orgs: Org[]
  /** Cursor of the next page; empty on the last one. */
  next: string
}

/** The upload size override's upper bound, as on the server (1 GiB). */
export const MAX_UPLOAD_BYTES = 1 << 30

export const orgKeys = {
  all: ['admin', 'orgs'] as const,
  list: (status: OrgStatus) => ['admin', 'orgs', 'list', status] as const,
  detail: (id: string) => ['admin', 'orgs', 'detail', id] as const,
}

export const orgsListQuery = (status: OrgStatus) =>
  infiniteQueryOptions({
    queryKey: orgKeys.list(status),
    queryFn: ({ pageParam, signal }) =>
      api.get<OrgPage>(`/app/admin/orgs?status=${status}${pageParam ? `&cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const orgQuery = (id: string) =>
  queryOptions({
    queryKey: orgKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}`, { signal })).org,
  })

/** Puts a saved org in the cache and refetches the lists it may have moved in. */
function remember(queryClient: QueryClient, org: Org): Org {
  queryClient.setQueryData(orgKeys.detail(org.id), org)
  void queryClient.invalidateQueries({ queryKey: [...orgKeys.all, 'list'] })
  return org
}

export async function createOrg(queryClient: QueryClient, input: NewOrg): Promise<Org> {
  return remember(queryClient, (await api.post<{ org: Org }>('/app/admin/orgs', input)).org)
}

export async function updateOrg(queryClient: QueryClient, id: string, settings: OrgSettings): Promise<Org> {
  const { org } = await api.put<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}`, settings)
  return remember(queryClient, org)
}

export async function setOrgArchived(queryClient: QueryClient, id: string, archived: boolean): Promise<Org> {
  const action = archived ? 'archive' : 'unarchive'
  return remember(queryClient, (await api.post<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}/${action}`)).org)
}

/** Turns the org's public survey links on or off (platform admin; saved at once). */
export async function setOrgPublicSurveys(queryClient: QueryClient, id: string, enabled: boolean): Promise<Org> {
  return remember(queryClient, (await api.put<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}/public-surveys`, { enabled })).org)
}

/** Makes an uploaded org_logo or org_banner file the org's logo or banner. */
export async function setOrgMedia(queryClient: QueryClient, id: string, slot: MediaSlot, fileId: string): Promise<Org> {
  const { org } = await api.put<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}/${slot}`, { file_id: fileId })
  void queryClient.invalidateQueries({ queryKey: usageQuery.queryKey })
  return remember(queryClient, org)
}

export async function removeOrgMedia(queryClient: QueryClient, id: string, slot: MediaSlot): Promise<Org> {
  return remember(queryClient, (await api.delete<{ org: Org }>(`/app/admin/orgs/${encodeURIComponent(id)}/${slot}`)).org)
}

/**
 * A slug suggested from a name: ASCII letters and digits, accents dropped,
 * runs of anything else turned into one hyphen, so it passes the server's
 * slug check.
 * Arabic-only names give an empty suggestion; the admin types one.
 */
export function slugify(name: string): string {
  return name
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
    .replace(/-+$/, '')
}

/** IANA time zones the browser knows, with `current` kept even if it does not. */
export function timeZones(current?: string): string[] {
  const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : ['Africa/Casablanca', 'UTC']
  return current && !zones.includes(current) ? [current, ...zones] : zones
}
