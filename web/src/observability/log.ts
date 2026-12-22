// The web app's error reports (docs/ops/monitoring.md): uncaught errors,
// unhandled promise rejections, failed API calls (5xx, unreadable answers,
// network failures while online) and route error pages go to
// POST /public/client-logs, which writes them into the API's logs with
// source "web". This file stays tiny because it is in the app shell; the
// batching and sending live in ./client-log, loaded on the first report.
// Off in dev and tests (import.meta.env.PROD).

export type ClientLogLevel = 'error' | 'warn' | 'info'

export interface ClientLogEvent {
  level: ClientLogLevel
  /** uncaught, unhandled_rejection, api, network, route_error... */
  kind: string
  message: string
  stack?: string
  /** The failed API call (kind api or network). */
  method?: string
  path?: string
  status?: number
  code?: string
  /** The API's X-Request-Id answer, to find its own log lines. */
  request_id?: string
}

const enabled = import.meta.env.PROD

/** Queues one event for the next batch (no-op in dev and tests). */
export function reportClient(event: ClientLogEvent): void {
  if (!enabled) return
  void import('./client-log').then(
    (m) => m.reporter().add(event),
    () => {},
  )
}

// Browser noise that says nothing about the app.
const IGNORED = /ResizeObserver loop|^Script error\.?$/

/** Reports uncaught errors and unhandled rejections (once, from main.tsx). */
export function installErrorReporting(): void {
  if (!enabled) return
  window.addEventListener('error', (e) => {
    const message = e.error instanceof Error ? e.error.message : e.message
    if (!message || IGNORED.test(message)) return
    reportClient({ level: 'error', kind: 'uncaught', message, stack: e.error instanceof Error ? e.error.stack : undefined })
  })
  window.addEventListener('unhandledrejection', (e) => {
    const r: unknown = e.reason
    // A 4xx ApiError is an expected answer; a 5xx one was reported by the client.
    if (r instanceof Error && r.name === 'ApiError') return
    if (r instanceof Error && r.name === 'AbortError') return
    const message = r instanceof Error ? r.message : String(r)
    if (IGNORED.test(message)) return
    reportClient({ level: 'error', kind: 'unhandled_rejection', message, stack: r instanceof Error ? r.stack : undefined })
  })
}
