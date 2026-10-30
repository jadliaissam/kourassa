// Password reset and the devices list (backend: internal/auth/reset.go, devices.go).
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'

/** Always resolves the same way whether or not the address has an account. */
export const requestReset = (email: string) => api.post<undefined>('/public/password/forgot', { email })

export const resetPassword = (token: string, password: string) => api.post<undefined>('/public/password/reset', { token, password })

export interface Device {
  id: string
  current: boolean
  user_agent: string
  ip: string
  created_at: string
  last_used_at: string
}

export const devicesQuery = queryOptions({
  queryKey: ['me', 'sessions'],
  queryFn: async ({ signal }) => (await api.get<{ sessions: Device[] }>('/app/me/sessions', { signal })).sessions,
})

export const revokeDevice = (id: string) => api.delete<undefined>(`/app/me/sessions/${encodeURIComponent(id)}`)

export const revokeOtherDevices = () => api.post<{ revoked: number }>('/app/me/sessions/revoke-others')

/** "Chrome · macOS" from a User-Agent (best effort; empty parts are dropped). */
export function describeAgent(ua: string): { browser: string; os: string } {
  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /Firefox\//.test(ua)
      ? 'Firefox'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Safari\//.test(ua)
          ? 'Safari'
          : ''
  const os = /Android/.test(ua)
    ? 'Android'
    : /iPhone|iPad/.test(ua)
      ? 'iOS'
      : /Mac OS X|Macintosh/.test(ua)
        ? 'macOS'
        : /Windows/.test(ua)
          ? 'Windows'
          : /Linux/.test(ua)
            ? 'Linux'
            : ''
  return { browser, os }
}
