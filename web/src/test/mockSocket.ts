import type { WebSocketLike } from '../realtime/socket'

/** One fake WebSocket: the client's side through WebSocketLike, the server's through the helpers. */
export class MockSocket implements WebSocketLike {
  readonly url: string
  /** Client messages, decoded. */
  readonly sent: { id: string; type: string; data: unknown }[] = []
  closed: { code?: number; reason?: string } | null = null
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null

  constructor(url: string) {
    this.url = url
  }

  send(data: string) {
    if (this.closed) throw new Error('send on a closed socket')
    this.sent.push(JSON.parse(data) as MockSocket['sent'][number])
  }

  /** The client closed it. */
  close(code?: number, reason?: string) {
    this.closed = { code, reason }
  }

  // --- server side ---

  open() {
    this.onopen?.(new Event('open'))
  }

  /** Delivers one server message (`v` and `ts` added). */
  receive(msg: Record<string, unknown>) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify({ v: 1, ts: '2026-10-30T10:00:00Z', ...msg }) }))
  }

  /** Opens and sends `subscribed`, as the server does on connect. */
  accept(topics: string[]) {
    this.open()
    this.receive({ type: 'subscribed', data: { topics } })
  }

  /** The connection drops (or the server closes it with `code`). */
  drop(code = 1006) {
    this.closed ??= { code }
    this.onclose?.(new CloseEvent('close', { code }))
  }

  /** The last client message of `type`. */
  lastSent(type: string) {
    return this.sent.findLast((m) => m.type === type)
  }
}

/** A socket factory that keeps every socket it made. */
export function mockSockets() {
  const sockets: MockSocket[] = []
  return {
    sockets,
    create: (url: string) => {
      const s = new MockSocket(url)
      sockets.push(s)
      return s
    },
    /** The most recent socket. */
    get last(): MockSocket {
      const s = sockets.at(-1)
      if (!s) throw new Error('no socket was opened')
      return s
    },
  }
}
