// Optimistic writes over the socket: the cache shows the change at once, the
// ack confirms it, a refusal puts the previous value back and refetches.
// `useSocketState().pending` says whether anything is still unconfirmed.
import { hashKey, type QueryClient, type QueryKey } from '@tanstack/react-query'
import type { SocketClient } from './socket'

export interface OptimisticWrite<TData> {
  queryKey: QueryKey
  /** The cached value as it will be once the server accepts the write. */
  update: (old: TData | undefined) => TData | undefined
  type: string
  data: unknown
  /** See SocketClient.send. */
  id?: string
  timeoutMs?: number
}

/** Writes in flight per query key (per cache), so a refusal does not undo another write's value. */
const inFlight = new WeakMap<QueryClient, Map<string, number>>()

function track(queryClient: QueryClient, key: string, delta: 1 | -1) {
  let counts = inFlight.get(queryClient)
  if (!counts) inFlight.set(queryClient, (counts = new Map()))
  const n = (counts.get(key) ?? 0) + delta
  if (n === 0) counts.delete(key)
  else counts.set(key, n)
}

/**
 * Applies `update` to the cache, sends the message and resolves with its ack
 * data. On failure it rejects and refetches the key; it also puts the
 * previous value back, unless another write on the key is still pending
 * (that value would include the other write's change, or undo it).
 */
export async function sendOptimistic<TData, TAck = unknown>(
  socket: SocketClient,
  queryClient: QueryClient,
  { queryKey, update, type, data, id, timeoutMs }: OptimisticWrite<TData>,
): Promise<TAck> {
  // A fetch in flight would overwrite the optimistic value with the old one.
  await queryClient.cancelQueries({ queryKey })
  const key = hashKey(queryKey)
  const previous = queryClient.getQueryData<TData>(queryKey)
  queryClient.setQueryData<TData>(queryKey, update)
  track(queryClient, key, 1)
  try {
    return await socket.send<TAck>(type, data, { id, timeoutMs })
  } catch (err) {
    // Only this write is in flight: its snapshot is still the right value to restore.
    if (inFlight.get(queryClient)?.get(key) === 1) queryClient.setQueryData<TData>(queryKey, previous)
    // Events may have changed the value meanwhile: the server's copy wins.
    void queryClient.invalidateQueries({ queryKey })
    throw err
  } finally {
    track(queryClient, key, -1)
  }
}
