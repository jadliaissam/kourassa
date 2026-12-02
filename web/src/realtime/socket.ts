// The app's single WebSocket (`GET /app/ws?v=1`, docs/specs/realtime.md):
// reconnects with backoff and jitter, resumes stored topics from the last
// applied seqs, hands events to the cache registry and tracks client messages
// until their ack. Plain TypeScript; React reads it through useSocketState.
import type { QueryClient } from '@tanstack/react-query'
import { events as defaultRegistry, type EventRegistry, type SocketEvent } from './registry'

/**
 * - `idle`: not started (anonymous visitor) or stopped.
 * - `connecting`: the first attempt since start, or one asked for by `reconnect`.
 * - `online`: the server sent `subscribed`.
 * - `offline`: the connection dropped or could not be made; a retry is scheduled.
 * - `ended`: the server closed with 4401 (session ended); no retry.
 */
export type SocketStatus = 'idle' | 'connecting' | 'online' | 'offline' | 'ended'

export interface SocketState {
  status: SocketStatus
  /** Client messages sent (or queued) and not acked yet. */
  pending: number
}

/** The part of the browser WebSocket the client uses (a mock in tests). */
export interface WebSocketLike {
  send(data: string): void
  close(code?: number, reason?: string): void
  onopen: ((ev: Event) => void) | null
  onmessage: ((ev: MessageEvent) => void) | null
  onclose: ((ev: CloseEvent) => void) | null
}

/** A client message refused by the server (`error.code` of its ack) or never acked. */
export class SocketError extends Error {
  /** The ack's code (`forbidden`, `rate_limited`…), or `timeout`, `stopped`, `session_ended`, `not_started`. */
  readonly code: string

  constructor(code: string, message: string) {
    super(message)
    this.name = 'SocketError'
    this.code = code
  }
}

export function isSocketError(err: unknown): err is SocketError {
  return err instanceof SocketError
}

/** Close codes (backend/internal/realtime/hub.go). */
export const CLOSE_RESYNC = 4000
export const CLOSE_SESSION_ENDED = 4401

/** Only these topics keep events with a seq; the others are ephemeral. */
export function isStoredTopic(topic: string): boolean {
  return topic.startsWith('user:') || topic.startsWith('class:')
}

/** Delay before reconnect attempt `attempt` (0-based): exponential, capped, with jitter in [50 %, 100 %]. */
export function backoffDelay(attempt: number, random: () => number, baseMs = 500, maxMs = 30_000): number {
  const ceiling = Math.min(maxMs, baseMs * 2 ** Math.min(attempt, 16))
  return Math.round(ceiling * (0.5 + random() * 0.5))
}

export interface SocketClientOptions {
  queryClient: QueryClient
  registry?: EventRegistry
  createSocket?: (url: string) => WebSocketLike
  url?: () => string
  /** Called on close 4401 or when a failed handshake turns out to be a lost session. */
  onSessionEnded?: () => void
  /** Whether the session is still valid; asked after a handshake that never opened (a 401 upgrade looks like any network failure). */
  checkSession?: () => Promise<boolean>
  random?: () => number
  newId?: () => string
  /** Backoff bounds in ms. */
  backoff?: { baseMs: number; maxMs: number }
}

interface SendOptions {
  /** Reuse an id to retry a message the server may already have run (dedupe). Random by default. */
  id?: string
  /** Give up after this many ms (the message may still run). Default 30 s; `Infinity` waits for good. */
  timeoutMs?: number
  /**
   * A `rate_limited` ack carrying the seconds to wait (a feature's own limit,
   * as `chat.send`'s) rejects with it instead of being asked again; the
   * hub's per-connection limit (no number) is still retried.
   */
  failOnWait?: boolean
}

interface Pending {
  type: string
  data: unknown
  resolve: (data: unknown) => void
  reject: (err: SocketError) => void
  failOnWait?: boolean
  timer?: ReturnType<typeof setTimeout>
  /** A resend asked for by an `in_progress` or `rate_limited` ack. */
  retryTimer?: ReturnType<typeof setTimeout>
}

interface ClientMessage {
  id: string
  type: string
  data: unknown
}

interface ServerMessage {
  type?: unknown
  topic?: unknown
  seq?: unknown
  id?: unknown
  ts?: unknown
  ok?: unknown
  data?: unknown
  error?: { code?: unknown; message?: unknown } | null
}

/** Wait before resending a message whose first copy still runs (`in_progress`) or that hit the rate limit. */
const RETRY_MS = 1000

/**
 * Outgoing pace, under the server's per-connection limit (burst 20, then
 * 10/s; the resume counts too): a burst of 15, then one message per 100 ms.
 */
const SEND_BURST = 15
const SEND_INTERVAL_MS = 100

function defaultUrl(): string {
  const scheme = window.location.protocol === 'https:' ? 'wss' : 'ws'
  return `${scheme}://${window.location.host}/app/ws?v=1`
}

export class SocketClient {
  private readonly queryClient: QueryClient
  private readonly registry: EventRegistry
  private readonly createSocket: (url: string) => WebSocketLike
  private readonly url: () => string
  private readonly onSessionEnded: () => void
  private readonly checkSession?: () => Promise<boolean>
  private readonly random: () => number
  private readonly newId: () => string
  private readonly backoff: { baseMs: number; maxMs: number }

  private state: SocketState = { status: 'idle', pending: 0 }
  private listeners = new Set<() => void>()

  private ws: WebSocketLike | null = null
  /** Bumped by start and stop: async results of an earlier run (checkSession) are dropped. */
  private run = 0
  /** The current socket got its first `subscribed`. */
  private subscribed = false
  private attempt = 0
  private reconnectTimer?: ReturnType<typeof setTimeout>

  /** Subscribed topics of the current connection. */
  private topics = new Set<string>()
  /** Last applied seq per stored topic; kept across reconnects, cleared on stop. */
  private seqs = new Map<string, number>()
  /** The outstanding resume: its id and topics. Stored events of those topics are ignored until its ack. */
  private resume: { id: string; topics: Set<string> } | null = null

  private pending = new Map<string, Pending>()
  /** Messages waiting for a send token, and the token bucket (per connection, like the server's). */
  private outbox: ClientMessage[] = []
  private tokens = SEND_BURST
  private refilledAt = 0
  private flushTimer?: ReturnType<typeof setTimeout>

  constructor(opts: SocketClientOptions) {
    this.queryClient = opts.queryClient
    this.registry = opts.registry ?? defaultRegistry
    this.createSocket = opts.createSocket ?? ((url) => new WebSocket(url))
    this.url = opts.url ?? defaultUrl
    this.onSessionEnded = opts.onSessionEnded ?? (() => {})
    this.checkSession = opts.checkSession
    this.random = opts.random ?? Math.random
    this.newId = opts.newId ?? (() => crypto.randomUUID())
    this.backoff = opts.backoff ?? { baseMs: 500, maxMs: 30_000 }
  }

  // --- React binding (useSyncExternalStore) ---

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  getState = (): SocketState => this.state

  private setState(patch: Partial<SocketState>) {
    const next = { ...this.state, ...patch }
    if (next.status === this.state.status && next.pending === this.state.pending) return
    this.state = next
    for (const l of this.listeners) l()
  }

  // --- Lifecycle ---

  /** Connects (signed-in); a no-op while already running. */
  start() {
    if (this.state.status !== 'idle' && this.state.status !== 'ended') return
    this.run++
    this.setState({ status: 'connecting' })
    window.addEventListener('online', this.onBrowserOnline)
    this.connect()
  }

  /** Disconnects and forgets everything (sign-out, account change). Pending messages fail with `stopped`. */
  stop() {
    this.run++
    this.halt('stopped')
    this.attempt = 0
    this.failAll('stopped', 'the socket was stopped')
    this.setState({ status: 'idle' })
  }

  /**
   * Drops the current connection (or the attempt in flight) and connects
   * again at once, keeping the run: the upgrade carries the cookies again,
   * so a language switch reaches the server, which picks names per
   * connection (docs/plans/NAMES.md decision 5). As after any drop, stored
   * topics resume from their seqs and unacked messages go again with their
   * ids on the new connection. A no-op when idle or ended.
   */
  reconnect() {
    if (this.state.status === 'idle' || this.state.status === 'ended') return
    clearTimeout(this.reconnectTimer)
    const ws = this.ws
    this.detach()
    ws?.close(1000, 'reconnect')
    this.attempt = 0
    // Not `offline`: nothing was lost, and no offline banner or fallback should start.
    if (this.state.status === 'online') this.setState({ status: 'connecting' })
    this.connect()
  }

  /** No more retries: closes the socket if any and forgets the seqs. */
  private halt(reason: string) {
    window.removeEventListener('online', this.onBrowserOnline)
    clearTimeout(this.reconnectTimer)
    const ws = this.ws
    this.detach()
    ws?.close(1000, reason)
    this.seqs.clear()
  }

  private detach() {
    if (this.ws) this.ws.onopen = this.ws.onmessage = this.ws.onclose = null
    this.ws = null
    this.subscribed = false
    this.resume = null
    this.topics.clear()
    this.outbox = []
    clearTimeout(this.flushTimer)
    this.flushTimer = undefined
  }

  private connect() {
    clearTimeout(this.reconnectTimer)
    if (this.state.status === 'idle' || this.state.status === 'ended') return
    let opened = false
    let ws: WebSocketLike
    try {
      ws = this.createSocket(this.url())
    } catch {
      // A bad URL or a blocked scheme: retry like a failed handshake.
      this.setState({ status: 'offline' })
      this.scheduleReconnect()
      return
    }
    this.ws = ws
    ws.onopen = () => {
      opened = true
    }
    ws.onmessage = (ev) => this.onMessage(ev.data)
    ws.onclose = (ev) => this.onClose(ev.code, opened)
  }

  private onClose(code: number, opened: boolean) {
    this.detach()
    if (code === CLOSE_SESSION_ENDED) {
      this.endSession()
      return
    }
    // Anything else (1001 deploy, 1006 network, 4000 resync required) retries.
    // A dropped open connection had reset the backoff, so it comes straight
    // back; the reconnect resumes stored topics and refetches the rest.
    this.setState({ status: 'offline' })
    this.scheduleReconnect()
    // An upgrade refused with 401 never opens and carries no code we can
    // see: ask the API whether the session is still there.
    if (!opened && this.checkSession) {
      const run = this.run
      this.checkSession().then(
        (valid) => {
          // Not after a stop or a restart (account switch), and not once back online.
          if (!valid && run === this.run && this.state.status === 'offline') this.endSession()
        },
        () => {}, // offline too: keep retrying
      )
    }
  }

  private endSession() {
    // A retry socket may be in flight (the checkSession path): close it too.
    this.halt('session ended')
    this.failAll('session_ended', 'the session ended')
    this.setState({ status: 'ended' })
    this.onSessionEnded()
  }

  private scheduleReconnect() {
    clearTimeout(this.reconnectTimer)
    const delay = backoffDelay(this.attempt++, this.random, this.backoff.baseMs, this.backoff.maxMs)
    this.reconnectTimer = setTimeout(() => this.connect(), delay)
  }

  // The network came back: retry now instead of waiting out the backoff.
  private onBrowserOnline = () => {
    if (this.state.status !== 'offline' || this.ws) return
    this.attempt = 0
    this.connect()
  }

  // --- Incoming ---

  private onMessage(raw: unknown) {
    let m: ServerMessage
    try {
      m = JSON.parse(String(raw)) as ServerMessage
    } catch {
      return
    }
    if (!m || typeof m !== 'object') return
    switch (m.type) {
      case 'subscribed':
        this.onSubscribed(m.data)
        return
      case 'ack':
        if (typeof m.id === 'string') this.onAck(m.id, m.ok === true, m.data, m.error)
        return
      case 'resync':
        if (typeof m.topic === 'string' && typeof m.seq === 'number') this.onResync(m.topic, m.seq)
        return
    }
    if (typeof m.type !== 'string' || typeof m.topic !== 'string') return
    const event: SocketEvent = {
      type: m.type,
      topic: m.topic,
      ts: typeof m.ts === 'string' ? m.ts : '',
      data: m.data,
    }
    if (typeof m.id === 'string') event.id = m.id
    if (typeof m.seq === 'number' && isStoredTopic(m.topic)) {
      // A live event can overtake the replay of a topic being resumed; the
      // server sends it again, in order, after the resume ack.
      if (this.resume?.topics.has(m.topic)) return
      const last = this.seqs.get(m.topic)
      if (last !== undefined && m.seq <= last) return
      this.seqs.set(m.topic, m.seq)
      event.seq = m.seq
    }
    this.registry.apply(event, this.queryClient)
  }

  /** Refetches over REST; topics no longer subscribed are left out. */
  private refetch(topics: string[]) {
    this.registry.refetch(
      topics.filter((t) => this.topics.has(t)),
      this.queryClient,
    )
  }

  private onSubscribed(data: unknown) {
    const list = (data as { topics?: unknown } | null)?.topics
    const topics = Array.isArray(list) ? list.filter((t): t is string => typeof t === 'string') : []
    const previous = this.topics
    this.topics = new Set(topics)
    for (const t of this.seqs.keys()) if (!this.topics.has(t)) this.seqs.delete(t)

    if (this.subscribed) {
      // Topics changed on an open connection: the new ones start at the
      // server's current seq, so their data is refetched.
      this.refetch(topics.filter((t) => !previous.has(t)))
      return
    }

    this.subscribed = true
    this.attempt = 0
    this.tokens = SEND_BURST
    this.refilledAt = Date.now()
    const resumable = topics.filter((t) => isStoredTopic(t) && this.seqs.has(t))
    if (resumable.length > 0) {
      const id = this.newId()
      this.resume = { id, topics: new Set(resumable) }
      this.write({ id, type: 'resume', data: { topics: Object.fromEntries(resumable.map((t) => [t, this.seqs.get(t)!])) } })
    }
    // Unacked messages go again with their ids; the server's dedupe runs each once.
    for (const [id, p] of this.pending) {
      clearTimeout(p.retryTimer)
      this.write({ id, type: p.type, data: p.data })
    }
    this.setState({ status: 'online' })
    // What cannot be resumed (ephemeral topics, stored ones with no event
    // seen yet) may have changed since it was loaded or since the drop,
    // including between a page's REST load and this subscribe: refetch it
    // (only active queries actually reload).
    this.refetch(topics.filter((t) => !resumable.includes(t)))
  }

  private onResync(topic: string, seq: number) {
    // Before the resume ack, the resume decides where the topic restarts.
    if (this.resume?.topics.has(topic)) return
    this.seqs.set(topic, seq)
    this.refetch([topic])
  }

  private onAck(id: string, ok: boolean, data: unknown, error: ServerMessage['error']) {
    if (this.resume?.id === id) {
      const resumed = this.resume.topics
      this.resume = null
      if (ok) {
        // Ignored topics were not replayed: forget their seq and refetch the
        // ones still subscribed. Topics listed in `resync` get a resync
        // message next, with their seq.
        const list = (data as { ignored?: unknown } | null)?.ignored
        const ignored = Array.isArray(list) ? list.filter((t): t is string => typeof t === 'string') : []
        for (const t of ignored) this.seqs.delete(t)
        this.refetch(ignored)
      } else {
        // The resume failed (rate limit, database error): the topics went
        // on from the server's current seq; refetch them and follow live.
        for (const t of resumed) this.seqs.delete(t)
        this.refetch([...resumed])
      }
      return
    }
    const p = this.pending.get(id)
    if (!p) return
    const code = typeof error?.code === 'string' ? error.code : 'internal'
    const wait = code === 'rate_limited' && p.failOnWait && typeof error?.message === 'string' && /^\d+$/.test(error.message)
    if (!ok && !wait && (code === 'in_progress' || code === 'rate_limited')) {
      // The first copy (sent before a reconnect) is still running, or the
      // server's bucket was empty: ask again until the message times out.
      // While offline, the reconnect resends it anyway.
      clearTimeout(p.retryTimer)
      p.retryTimer = setTimeout(() => {
        if (this.pending.get(id) === p && this.subscribed) this.write({ id, type: p.type, data: p.data })
      }, RETRY_MS)
      return
    }
    this.settle(id)
    if (ok) p.resolve(data)
    else p.reject(new SocketError(code, typeof error?.message === 'string' ? error.message : code))
  }

  // --- Outgoing ---

  /**
   * Sends a client message and resolves with its ack's `data`, or rejects
   * with a SocketError. While offline it waits and goes out on reconnect;
   * a message whose ack was lost is resent with the same id.
   */
  send<T = unknown>(type: string, data: unknown, { id: givenId, timeoutMs = 30_000, failOnWait = false }: SendOptions = {}): Promise<T> {
    if (this.state.status === 'idle' || this.state.status === 'ended') {
      return Promise.reject(new SocketError('not_started', 'the socket is not connected'))
    }
    const id = givenId ?? this.newId()
    return new Promise<T>((resolve, reject) => {
      const p: Pending = { type, data, resolve: resolve as (d: unknown) => void, reject, failOnWait }
      if (Number.isFinite(timeoutMs)) {
        p.timer = setTimeout(() => {
          if (this.pending.get(id) !== p) return
          this.settle(id)
          reject(new SocketError('timeout', 'no answer from the server'))
        }, timeoutMs)
      }
      this.pending.set(id, p)
      this.setState({ pending: this.pending.size })
      if (this.subscribed) this.write({ id, type, data })
    })
  }

  private settle(id: string) {
    const p = this.pending.get(id)
    if (!p) return
    clearTimeout(p.timer)
    clearTimeout(p.retryTimer)
    this.pending.delete(id)
    this.setState({ pending: this.pending.size })
  }

  private failAll(code: string, message: string) {
    const all = [...this.pending.values()]
    for (const p of all) {
      clearTimeout(p.timer)
      clearTimeout(p.retryTimer)
    }
    this.pending.clear()
    this.setState({ pending: 0 })
    for (const p of all) p.reject(new SocketError(code, message))
  }

  /** Queues a message for the current connection; `flush` sends it when the bucket allows. */
  private write(msg: ClientMessage) {
    if (!this.ws || this.outbox.some((m) => m.id === msg.id)) return
    this.outbox.push(msg)
    this.flush()
  }

  private flush() {
    const now = Date.now()
    this.tokens = Math.min(SEND_BURST, this.tokens + (now - this.refilledAt) / SEND_INTERVAL_MS)
    this.refilledAt = now
    while (this.outbox.length > 0 && this.tokens >= 1) {
      const msg = this.outbox.shift()!
      // Settled (timed out) while it waited: nothing to send.
      if (msg.type !== 'resume' && !this.pending.has(msg.id)) continue
      this.tokens--
      try {
        this.ws?.send(JSON.stringify(msg))
      } catch {
        // Closing: the message stays pending and goes again on reconnect.
      }
    }
    if (this.outbox.length > 0 && this.flushTimer === undefined) {
      this.flushTimer = setTimeout(() => {
        this.flushTimer = undefined
        this.flush()
      }, SEND_INTERVAL_MS)
    }
  }
}
