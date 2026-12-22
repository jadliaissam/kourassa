// Batches the web app's error reports and sends them to
// POST /public/client-logs (docs/ops/monitoring.md). Loaded lazily by
// ./log on the first report, so the app shell does not carry it.
//
// Volume stays small for Grafana Cloud's free log quota: the same event
// repeated is sent once with a count, at most MAX_PER_PAGE events leave a
// page load, and a 429 mutes sending for a minute. Paths lose their query
// strings and ids here already; the API cleans them again.
import type { ClientLogEvent } from './log'

export const ENDPOINT = '/public/client-logs'
export const MAX_PER_PAGE = 30
/** Events per POST (the API logs at most 10). */
export const MAX_BATCH = 10
export const FLUSH_DELAY_MS = 3000
const MUTE_MS = 60_000
const MAX_MESSAGE = 300
const MAX_STACK = 2000

interface Queued extends ClientLogEvent {
  page: string
  version: string
  revision: string
  online: boolean
  count: number
}

export interface ReporterOptions {
  send?: (body: string) => Promise<Response>
  now?: () => number
  /** location.pathname at the time of the event. */
  page?: () => string
  schedule?: (fn: () => void, ms: number) => unknown
}

/** Drops the query and fragment and replaces ids and tokens in a path. */
export function cleanPath(path: string): string {
  const bare = path.split(/[?#]/, 1)[0] ?? ''
  return bare
    .split('/')
    .map((s) => {
      if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(s)) return ':id'
      if (/^\d+$/.test(s)) return ':n'
      if (/^[A-Za-z0-9_-]{16,}$/.test(s) || s.length > 40) return ':token'
      return s
    })
    .join('/')
}

const cut = (s: string | undefined, max: number) => (s && s.length > max ? `${s.slice(0, max)}…` : s)

export class Reporter {
  private queue = new Map<string, Queued>()
  private sent = 0
  private mutedUntil = 0
  private timer: unknown = null
  private readonly send: (body: string) => Promise<Response>
  private readonly now: () => number
  private readonly page: () => string
  private readonly schedule: (fn: () => void, ms: number) => unknown

  constructor(opts: ReporterOptions = {}) {
    this.send =
      opts.send ??
      ((body) =>
        fetch(ENDPOINT, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body, keepalive: true, credentials: 'omit' }))
    this.now = opts.now ?? Date.now
    this.page = opts.page ?? (() => window.location.pathname)
    this.schedule = opts.schedule ?? ((fn, ms) => setTimeout(fn, ms))
  }

  add(event: ClientLogEvent): void {
    if (this.now() < this.mutedUntil) return
    const page = cleanPath(this.page())
    const path = event.path === undefined ? undefined : cleanPath(event.path)
    const key = [event.level, event.kind, event.message, event.method, path, event.status, page].join('|')
    const same = this.queue.get(key)
    if (same) {
      same.count++
      return
    }
    if (this.sent + this.queue.size >= MAX_PER_PAGE) return
    this.queue.set(key, {
      ...event,
      message: cut(event.message, MAX_MESSAGE) ?? '',
      stack: cut(event.stack, MAX_STACK),
      path,
      page,
      version: __APP_VERSION__,
      revision: import.meta.env.VITE_REVISION || 'dev',
      online: typeof navigator === 'undefined' ? true : navigator.onLine,
      count: 1,
    })
    if (this.timer === null) this.timer = this.schedule(() => void this.flush(), FLUSH_DELAY_MS)
  }

  /** Sends what is queued, MAX_BATCH events per POST. */
  async flush(): Promise<void> {
    this.timer = null
    while (this.queue.size > 0 && this.now() >= this.mutedUntil) {
      const batch = [...this.queue.entries()].slice(0, MAX_BATCH)
      for (const [k] of batch) this.queue.delete(k)
      this.sent += batch.length
      try {
        const res = await this.send(JSON.stringify({ events: batch.map(([, e]) => e) }))
        if (res.status === 429) this.mutedUntil = this.now() + MUTE_MS
      } catch {
        // Offline or the page is going away: these events are lost.
        return
      }
    }
  }
}

let instance: Reporter | null = null

/** The page's reporter; it flushes when the page is hidden or left. */
export function reporter(): Reporter {
  if (instance === null) {
    const r = new Reporter()
    const flushNow = () => void r.flush()
    window.addEventListener('pagehide', flushNow)
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') flushNow()
    })
    instance = r
  }
  return instance
}
