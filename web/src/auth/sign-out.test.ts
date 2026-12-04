// The account menu's sign-out does not wait for the server (Arc held the
// Clear-Site-Data answer for seconds and the old page stayed on screen); a
// login after it waits for that answer, which would clear the new cookie.
import { QueryClient } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { login, signOutNow } from './session'

afterEach(() => {
  vi.useRealTimers()
  localStorage.clear()
})

const account = { id: 'a1', kind: 'student', email: 'e@x.test' }

test('signs out locally at once, before the answer, and keeps the device keys', async () => {
  localStorage.setItem('kourassa-device', 'abcdefghijklmnop')
  let answer!: (r: Response) => void
  vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => (answer = r))))
  const qc = new QueryClient()
  qc.setQueryData(['me'], account)
  qc.setQueryData(['me', 'orgs'], [])
  const done = signOutNow(qc)
  expect(qc.getQueryData(['me'])).toBeNull()
  expect(qc.getQueryData(['me', 'orgs'])).toBeUndefined()
  expect(fetch).toHaveBeenCalledWith('/app/auth/logout', expect.objectContaining({ method: 'POST' }))
  localStorage.clear() // the browser applies Clear-Site-Data
  answer(new Response(null, { status: 204 }))
  await done
  expect(localStorage.getItem('kourassa-device')).toBe('abcdefghijklmnop')
})

test('an offline sign-out still settles', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('offline'))))
  await expect(signOutNow(new QueryClient())).resolves.toBeUndefined()
})

test('a login waits for the sign-out still in flight', async () => {
  const calls: string[] = []
  let answer!: (r: Response) => void
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
      if (url === '/app/auth/logout') return new Promise<Response>((r) => (answer = r))
      return Promise.resolve(Response.json({ account }))
    }),
  )
  const qc = new QueryClient()
  void signOutNow(qc)
  const signedIn = login(qc, 'e@x.test', 'pw')
  await new Promise((r) => setTimeout(r, 20))
  expect(calls).toEqual(['/app/auth/logout'])
  answer(new Response(null, { status: 204 }))
  await signedIn
  expect(calls).toEqual(['/app/auth/logout', '/app/auth/login'])
})

test('a login waits 30 s at most for a sign-out the browser holds', async () => {
  vi.useFakeTimers()
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
      if (url === '/app/auth/logout') return new Promise<Response>(() => {})
      return Promise.resolve(Response.json({ account }))
    }),
  )
  const qc = new QueryClient()
  void signOutNow(qc)
  const signedIn = login(qc, 'e@x.test', 'pw')
  await vi.advanceTimersByTimeAsync(29_900)
  expect(calls).toEqual(['/app/auth/logout'])
  await vi.advanceTimersByTimeAsync(200)
  await signedIn
  expect(calls).toEqual(['/app/auth/logout', '/app/auth/login'])
})
