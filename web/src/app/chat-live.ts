// The chat's live helpers (M8-T05b; server: docs/specs/chat.md "Unread,
// typing, presence (M8-T05a)"), kept free of the API and the cache so they
// test alone: the read mark's sender (one PUT per second per channel at most,
// only forward), the typing frames' throttle (one per 3 s per channel), the
// store of who is typing where (frames shown 5 s, the viewer's own ignored)
// and the channels being read on screen right now.

/** How long the read mark waits before it goes, gathering the messages that arrive meanwhile. */
export const READ_MARK_DELAY_MS = 1000
/** A channel's later marks go no more often than this (each forward mark stores a chat.read event). */
export const READ_MARK_EVERY_MS = 3000
/** The server drops a second typing frame of a channel within 3 s (chat.TypingEvery). */
export const TYPING_EVERY_MS = 3000
/** How long a typing frame is shown after it came (M8 decision 9). */
export const TYPING_SHOWN_MS = 5000

/**
 * Sends a channel's read mark `delayMs` after the first want, later ones no
 * more often than every `everyMs` per channel, and only forward:
 * an id at or below the highest already sent (or in flight) is dropped (ids
 * are UUIDv7, in commit order per channel). A failed PUT gives its id back,
 * so the next want tries again; it is never retried by itself.
 */
export class ReadMarker {
  private sent = new Map<string, string>()
  private waiting = new Map<string, { id: string; timer: ReturnType<typeof setTimeout> }>()
  private sentAt = new Map<string, number>()
  private readonly put: (channelId: string, id: string) => Promise<unknown>
  private readonly delayMs: number
  private readonly everyMs: number

  constructor(put: (channelId: string, id: string) => Promise<unknown>, delayMs = READ_MARK_DELAY_MS, everyMs = READ_MARK_EVERY_MS) {
    this.put = put
    this.delayMs = delayMs
    this.everyMs = everyMs
  }

  /** The newest message on screen is `id`: mark it within `delayMs` (`everyMs` after the channel's last mark); a later want in the window raises it. */
  want(channelId: string, id: string) {
    if (!id || id <= (this.sent.get(channelId) ?? '')) return
    const w = this.waiting.get(channelId)
    if (w) {
      if (id > w.id) w.id = id
      return
    }
    const last = this.sentAt.get(channelId)
    const delay = last === undefined ? this.delayMs : Math.max(this.delayMs, last + this.everyMs - Date.now())
    const entry = { id, timer: setTimeout(() => this.fire(channelId), delay) }
    this.waiting.set(channelId, entry)
  }

  /** Every waiting mark is dropped (the account changed): nothing more is sent by this marker. */
  cancelAll() {
    for (const w of this.waiting.values()) clearTimeout(w.timer)
    this.waiting.clear()
  }

  /** The channel left the screen (or the tab was hidden) before its mark went: nothing is sent. */
  cancel(channelId: string) {
    const w = this.waiting.get(channelId)
    if (!w) return
    clearTimeout(w.timer)
    this.waiting.delete(channelId)
  }

  /** The highest id sent (or in flight) for a channel, '' when none. */
  sentFor(channelId: string): string {
    return this.sent.get(channelId) ?? ''
  }

  private fire(channelId: string) {
    const w = this.waiting.get(channelId)
    this.waiting.delete(channelId)
    if (!w) return
    const before = this.sent.get(channelId) ?? ''
    if (w.id <= before) return
    this.sent.set(channelId, w.id)
    this.sentAt.set(channelId, Date.now())
    this.put(channelId, w.id).catch(() => {
      // Given back only if nothing higher went meanwhile.
      if (this.sent.get(channelId) === w.id) {
        if (before) this.sent.set(channelId, before)
        else this.sent.delete(channelId)
      }
    })
  }
}

/**
 * A trailing debounce with a maximum wait: `run` goes `delayMs` after the
 * last call, and never later than `maxWaitMs` after the first call of a
 * burst (so a busy class refetches at most once per `maxWaitMs`).
 */
export class Debouncer {
  private timer: ReturnType<typeof setTimeout> | undefined
  private first: number | undefined
  private readonly run: () => void
  private readonly delayMs: number
  private readonly maxWaitMs: number

  constructor(run: () => void, delayMs: number, maxWaitMs: number) {
    this.run = run
    this.delayMs = delayMs
    this.maxWaitMs = maxWaitMs
  }

  call(now = Date.now()) {
    this.first ??= now
    clearTimeout(this.timer)
    const wait = Math.max(0, Math.min(this.delayMs, this.first + this.maxWaitMs - now))
    this.timer = setTimeout(() => {
      this.timer = undefined
      this.first = undefined
      this.run()
    }, wait)
  }

  /** Runs now if a call is waiting. */
  flush() {
    if (this.timer === undefined) return
    clearTimeout(this.timer)
    this.timer = undefined
    this.first = undefined
    this.run()
  }
}

/** At most one typing frame per channel every `everyMs` (the server's own limit: extra frames would be dropped anyway). */
export class TypingThrottle {
  private last = new Map<string, number>()
  private readonly everyMs: number

  constructor(everyMs = TYPING_EVERY_MS) {
    this.everyMs = everyMs
  }

  /** True when a frame for `channelId` may go now (and records it). */
  take(channelId: string, now = Date.now()): boolean {
    const at = this.last.get(channelId)
    if (at !== undefined && now - at < this.everyMs) return false
    this.last.set(channelId, now)
    return true
  }
}

// Who is typing, per channel: account → { name, at }. A snapshot per channel
// is replaced on each change (useSyncExternalStore compares references).

export interface Typer {
  account_id: string
  name: string
  /** The Arabic-script name, null without one (the frame carries both; the screen picks). */
  name_ar: string | null
  /** When the last frame came (ms since the epoch, the browser's clock). */
  at: number
}

type Listener = () => void

const typing = new Map<string, readonly Typer[]>()
const listeners = new Set<Listener>()
const EMPTY: readonly Typer[] = []

/** A `chat.typing {channel, account_id, name, name_ar}` frame came. */
export function noteTyping(channelId: string, accountId: string, name: string, now = Date.now(), nameAr: string | null = null) {
  const cur = typing.get(channelId) ?? EMPTY
  // Expired ones go with the change.
  const kept = cur.filter((x) => x.account_id !== accountId && now - x.at < TYPING_SHOWN_MS)
  typing.set(channelId, [...kept, { account_id: accountId, name, name_ar: nameAr, at: now }])
  notify()
  // Once shown long enough, the screens read the store again and drop it.
  setTimeout(notify, TYPING_SHOWN_MS + 50)
}

function notify() {
  listeners.forEach((l) => l())
}

/** Forgets every typing frame (a sign-out, a test). */
export function clearTyping() {
  typing.clear()
  notify()
}

export function subscribeTyping(listener: Listener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** The channel's typers as last noted (the same reference until a frame comes). */
export function typersOf(channelId: string): readonly Typer[] {
  return typing.get(channelId) ?? EMPTY
}

/**
 * Who is typing now, oldest frame first: the frames of the last
 * TYPING_SHOWN_MS, never the viewer's own account (the class topic sends a
 * typer's frame back to her own sockets).
 */
export function typingNow(typers: readonly Typer[], me: string | undefined, now = Date.now()): Typer[] {
  return typers.filter((x) => x.account_id !== me && now - x.at < TYPING_SHOWN_MS).sort((a, b) => a.at - b.at)
}

/** When the next shown typer expires (ms from `now`), or null when none is shown. */
export function nextTypingExpiry(shown: Typer[], now = Date.now()): number | null {
  if (shown.length === 0) return null
  return Math.max(0, Math.min(...shown.map((x) => x.at + TYPING_SHOWN_MS - now)))
}

// The channels read on screen now (open, the newest message in view, the tab
// visible): a chat.message there does not refetch the counts, since its read
// mark follows within a second and its chat.read refetches them.
const reading = new Set<string>()

export function setReading(channelId: string, on: boolean) {
  if (on) reading.add(channelId)
  else reading.delete(channelId)
}

export const isReading = (channelId: string) => reading.has(channelId)

/** A badge's number: "99+" above 99 (the server counts up to 100). */
export const unreadText = (n: number) => (n > 99 ? '99+' : String(n))
