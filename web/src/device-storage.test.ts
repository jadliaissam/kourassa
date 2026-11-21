// Logout's Clear-Site-Data (M8-T09): the account's storage goes, the
// device's own keys come back.
import { QueryClient } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { logout } from './auth/session'
import { recentsKey } from './app/search-recents'
import { DEVICE_KEYS } from './device-storage'
import { THEME_STORAGE_KEY } from './theme'

afterEach(() => {
  localStorage.clear()
  sessionStorage.clear()
})

test('logout keeps the theme and the device ids, not the account storage', async () => {
  expect(DEVICE_KEYS).toEqual([THEME_STORAGE_KEY, 'kourassa-device', 'kourassa.device'])
  localStorage.setItem(THEME_STORAGE_KEY, 'dark')
  localStorage.setItem('kourassa-device', 'abcdefghijklmnop')
  localStorage.setItem('kourassa.device', 'quiz-device')
  localStorage.setItem('something-of-the-account', 'x')
  sessionStorage.setItem('kourassa.autosave.a1', '[]')
  // The browser applies the answer's Clear-Site-Data before fetch resolves.
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => {
      localStorage.clear()
      sessionStorage.clear()
      return new Response(null, { status: 204, headers: { 'Clear-Site-Data': '"cache", "storage"' } })
    }),
  )
  await logout(new QueryClient())
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
  expect(localStorage.getItem('kourassa-device')).toBe('abcdefghijklmnop')
  expect(localStorage.getItem('kourassa.device')).toBe('quiz-device')
  expect(localStorage.getItem('something-of-the-account')).toBeNull()
  expect(sessionStorage.length).toBe(0)
})

test('a failed logout (offline) still keeps the device keys and signs out locally', async () => {
  localStorage.setItem('kourassa-device', 'abcdefghijklmnop')
  vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('offline'))))
  const qc = new QueryClient()
  await expect(logout(qc)).rejects.toBeTruthy()
  expect(localStorage.getItem('kourassa-device')).toBe('abcdefghijklmnop')
  expect(qc.getQueryData(['me'])).toBeNull()
})

test('the recent searches are the account\'s storage: a sign-out drops them (they are not a device key)', async () => {
  const key = recentsKey('a1')
  localStorage.setItem(key, JSON.stringify(['salma']))
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => {
      localStorage.clear()
      return new Response(null, { status: 204, headers: { 'Clear-Site-Data': '"cache", "storage"' } })
    }),
  )
  await logout(new QueryClient())
  expect(localStorage.getItem(key)).toBeNull()
})
