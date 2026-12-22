// Typed JSON client for the same-origin API (`/app/*`, `/public/*`). Every
// failure becomes an ApiError, so screens map `code` to a message and never
// parse responses themselves.

import { reportClient } from '../observability/log'

/** Error code of a request that never got an HTTP answer (offline, DNS, aborted). */
export const NETWORK_ERROR = 'network'

export class ApiError extends Error {
  /** HTTP status; 0 when the request got no answer. */
  readonly status: number
  /** The API's `error.code` (`invalid_credentials`, `rate_limited`…), or `http_<status>` / `network`. */
  readonly code: string
  /** Seconds from `Retry-After`, on 429 and 503. */
  readonly retryAfter?: number
  /** The whole JSON body, for errors that carry more than a code (e.g. a `rubric` or `submission` answer). */
  readonly body?: unknown

  constructor(status: number, code: string, message: string, retryAfter?: number, body?: unknown) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.body = body
  }
}

export function isApiError(err: unknown): err is ApiError {
  return err instanceof ApiError
}

/** True when the session is missing or expired (the API answered 401). */
export function isUnauthenticated(err: unknown): boolean {
  return isApiError(err) && err.status === 401
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

interface RequestOptions {
  body?: unknown
  signal?: AbortSignal
  /** Extra request headers (the quiz attempt's device id, M3-T07). */
  headers?: Record<string, string>
}

function parseRetryAfter(header: string | null): number | undefined {
  if (!header) return undefined
  const s = Number(header)
  return Number.isFinite(s) && s >= 0 ? s : undefined
}

async function errorFrom(res: Response): Promise<ApiError> {
  let code = `http_${res.status}`
  let message = res.statusText || code
  let body: unknown
  try {
    body = await res.json()
    const err = (body as { error?: { code?: unknown; message?: unknown } } | null)?.error
    if (typeof err?.code === 'string') code = err.code
    if (typeof err?.message === 'string') message = err.message
  } catch {
    // not JSON (proxy error page): keep the status-based code
  }
  return new ApiError(res.status, code, message, parseRetryAfter(res.headers.get('Retry-After')), body)
}

/** Sends one request; resolves to the decoded JSON body (`undefined` for 204), rejects with ApiError. */
export async function request<T>(method: Method, path: string, { body, signal, headers: extra }: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...extra, Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
      signal,
    })
  } catch (err) {
    if (signal?.aborted) throw err
    const message = err instanceof Error ? err.message : 'network error'
    // Offline is the user's network, not the app: reported only while online.
    if (typeof navigator === 'undefined' || navigator.onLine) reportClient({ level: 'warn', kind: 'network', message, method, path })
    throw new ApiError(0, NETWORK_ERROR, message)
  }
  if (!res.ok) {
    const err = await errorFrom(res)
    // 4xx answers are expected (validation, sign-in); a 5xx is the server's fault.
    if (res.status >= 500) {
      reportClient({ level: 'error', kind: 'api', message: err.message, method, path, status: res.status, code: err.code, request_id: res.headers.get('X-Request-Id') ?? undefined })
    }
    throw err
  }
  if (res.status === 204) return undefined as T
  // A body-less answer (202 Accepted, for one) is undefined too.
  const text = await res.text()
  if (text === '') return undefined as T
  try {
    return JSON.parse(text) as T
  } catch {
    reportClient({ level: 'error', kind: 'api', message: 'response is not JSON', method, path, status: res.status, code: 'bad_response', request_id: res.headers.get('X-Request-Id') ?? undefined })
    throw new ApiError(res.status, 'bad_response', 'response is not JSON')
  }
}

export const api = {
  get: <T>(path: string, opts?: Omit<RequestOptions, 'body'>) => request<T>('GET', path, opts),
  post: <T>(path: string, body?: unknown, opts?: Omit<RequestOptions, 'body'>) => request<T>('POST', path, { ...opts, body }),
  put: <T>(path: string, body: unknown, opts?: Omit<RequestOptions, 'body'>) => request<T>('PUT', path, { ...opts, body }),
  delete: <T>(path: string, opts?: Omit<RequestOptions, 'body'>) => request<T>('DELETE', path, opts),
}
