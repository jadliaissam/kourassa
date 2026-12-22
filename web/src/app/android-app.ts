// The Android app's download (docs/specs/mobile.md "Install prompt"): the APK
// of the latest GitHub release, and the account's "I already have it".
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { meQuery, type Account } from '../auth/session'

/** The latest release's APK: GitHub keeps this address on the newest release. */
export const ANDROID_DOWNLOAD_URL = 'https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk'

interface AndroidSettings {
  download_url: string
  min_version: string
}

/** The server's download address (ANDROID_DOWNLOAD_URL), falling back to the release's. */
export const androidSettingsQuery = queryOptions({
  queryKey: ['public', 'app', 'android'],
  queryFn: ({ signal }) => api.get<AndroidSettings>('/public/app/android', { signal }),
  staleTime: 60 * 60 * 1000,
  retry: false,
})

/** A safe https download address: the server's when it is one, else the release's. */
export function downloadUrl(settings?: AndroidSettings): string {
  const u = settings?.download_url
  return u && /^https:\/\/[^\s"'<>]+$/.test(u) ? u : ANDROID_DOWNLOAD_URL
}

/** Saves "I already have the app" (or clears it) on the account; the answer replaces the cached account. */
export async function setAppInstalled(qc: QueryClient, installed: boolean): Promise<Account> {
  const { account } = await api.put<{ account: Account }>('/app/me/app-installed', { installed })
  qc.setQueryData(meQuery.queryKey, account)
  return account
}
