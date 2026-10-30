import { api, ApiError, isUnauthenticated } from './client'
import { errorMessageKey } from './messages'

const stubFetch = (impl: typeof fetch) => vi.stubGlobal('fetch', vi.fn(impl))

test('a JSON body is sent with its content type and the decoded answer is returned', async () => {
  const fetchMock = vi.fn<typeof fetch>(async () => new Response('{"ok":1}', { status: 200 }))
  vi.stubGlobal('fetch', fetchMock)

  await expect(api.post('/app/x', { a: 1 })).resolves.toEqual({ ok: 1 })
  const init = fetchMock.mock.calls[0]![1]!
  expect(init.method).toBe('POST')
  expect(init.body).toBe('{"a":1}')
  expect(init.headers).toMatchObject({ 'Content-Type': 'application/json' })
  expect(init.credentials).toBe('same-origin')
})

test('a request without a body sends no content type, and 204 resolves to undefined', async () => {
  const fetchMock = vi.fn<typeof fetch>(async () => new Response(null, { status: 204 }))
  vi.stubGlobal('fetch', fetchMock)

  await expect(api.post('/app/auth/logout')).resolves.toBeUndefined()
  expect(fetchMock.mock.calls[0]![1]!.headers).not.toHaveProperty('Content-Type')
})

test('an API error keeps its status, code and Retry-After', async () => {
  stubFetch(async () =>
    new Response('{"error":{"code":"rate_limited","message":"slow down"}}', { status: 429, headers: { 'Retry-After': '42' } }),
  )
  const err = await api.get('/app/x').catch((e: unknown) => e)
  expect(err).toBeInstanceOf(ApiError)
  expect(err).toMatchObject({ status: 429, code: 'rate_limited', message: 'slow down', retryAfter: 42 })
  expect(errorMessageKey(err)).toBe('errors.rateLimited')
})

test('a non-JSON error page gets a status-based code', async () => {
  stubFetch(async () => new Response('<html>bad gateway</html>', { status: 502 }))
  await expect(api.get('/app/x')).rejects.toMatchObject({ status: 502, code: 'http_502' })
})

test('no answer at all is a network error', async () => {
  stubFetch(async () => {
    throw new TypeError('Failed to fetch')
  })
  const err = await api.get('/app/x').catch((e: unknown) => e)
  expect(err).toMatchObject({ status: 0, code: 'network' })
  expect(errorMessageKey(err)).toBe('errors.network')
})

test('an abort is rethrown as is, not turned into a network error', async () => {
  const ctrl = new AbortController()
  stubFetch(async () => {
    ctrl.abort()
    throw new DOMException('aborted', 'AbortError')
  })
  await expect(api.get('/app/x', { signal: ctrl.signal })).rejects.toBeInstanceOf(DOMException)
})

test('401 is recognised as unauthenticated; screen codes override the shared messages', () => {
  const err = new ApiError(401, 'invalid_credentials', 'x')
  expect(isUnauthenticated(err)).toBe(true)
  expect(errorMessageKey(err)).toBe('errors.generic')
  expect(errorMessageKey(err, { invalid_credentials: 'login.invalidCredentials' })).toBe('login.invalidCredentials')
  expect(errorMessageKey(new Error('boom'))).toBe('errors.generic')
})

test('an empty 202 resolves to undefined', async () => {
  stubFetch(async () => new Response(null, { status: 202 }))
  await expect(api.post('/public/password/forgot', { email: 'x@univ.test' })).resolves.toBeUndefined()
})

