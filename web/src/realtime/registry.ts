// Event → TanStack Query cache registry. Features register, at import time,
// how a server event patches the cache (`on`) and how a topic's data is
// refetched when the socket cannot replay it (`onRefetch`). Payloads hold IDs
// and kinds only (realtime.md), so most patches invalidate the queries the
// event touches rather than writing values.
import type { QueryClient } from '@tanstack/react-query'

/** A server message with a topic: a stored event (with `seq`) or an ephemeral one. */
export interface SocketEvent {
  type: string
  topic: string
  /** Per-topic sequence of a stored event (`user:`, `class:`); absent on ephemeral ones. */
  seq?: number
  id?: string
  ts: string
  data?: unknown
}

export type EventPatch = (event: SocketEvent, queryClient: QueryClient) => void
export type TopicRefetch = (topics: string[], queryClient: QueryClient) => void

/** Refetch fallback: every active query. Correct for any topic, if broader than needed. */
const refetchEverything: TopicRefetch = (_topics, queryClient) => {
  void queryClient.invalidateQueries()
}

export class EventRegistry {
  private patches = new Map<string, EventPatch>()
  private refetches = new Map<string, TopicRefetch>()

  /** Patches the cache for events of `type`; returns the unregister function. */
  on(type: string, patch: EventPatch): () => void {
    if (this.patches.has(type)) throw new Error(`event type ${type} already registered`)
    this.patches.set(type, patch)
    return () => this.patches.delete(type)
  }

  /** Refetches the data of topics starting with `prefix` (`class:`, `session:`…). */
  onRefetch(prefix: string, refetch: TopicRefetch): () => void {
    if (this.refetches.has(prefix)) throw new Error(`topic prefix ${prefix} already registered`)
    this.refetches.set(prefix, refetch)
    return () => this.refetches.delete(prefix)
  }

  /**
   * Applies one event; a type nobody registered is ignored (its seq still
   * counts). A handler that throws is logged: one bad patch must not stop the
   * socket from following the other events.
   */
  apply(event: SocketEvent, queryClient: QueryClient) {
    const patch = this.patches.get(event.type)
    if (patch) guarded(`event ${event.type}`, () => patch(event, queryClient))
  }

  /** Refetches topics, one call per handler (the fallback runs once for all unclaimed topics). */
  refetch(topics: string[], queryClient: QueryClient) {
    if (topics.length === 0) return
    const byHandler = new Map<TopicRefetch, string[]>()
    for (const topic of topics) {
      let handler = refetchEverything
      for (const [prefix, fn] of this.refetches) if (topic.startsWith(prefix)) handler = fn
      byHandler.set(handler, [...(byHandler.get(handler) ?? []), topic])
    }
    for (const [handler, group] of byHandler) guarded(`refetch ${group.join(',')}`, () => handler(group, queryClient))
  }
}

function guarded(what: string, fn: () => void) {
  try {
    fn()
  } catch (err) {
    console.error(`realtime: ${what} failed`, err)
  }
}

/** The app's registry; feature modules register into it. */
export const events = new EventRegistry()
