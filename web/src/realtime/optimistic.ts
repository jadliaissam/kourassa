// Optimistic writes over the socket: the cache shows the change at once, the
// ack confirms it, a refusal puts the previous value back and refetches.
// `useSocketState().pending` says whether anything is still unconfirmed.
import type { QueryClient, QueryKey } from '@tanstack/react-query'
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

/** Applies `update` to the cache, sends the message and resolves with its ack data; on failure rolls back and rejects. */
export async function sendOptimistic<TData, TAck = unknown>(
  socket: SocketClient,
  queryClient: QueryClient,
  { queryKey, update, type, data, id, timeoutMs }: OptimisticWrite<TData>,
): Promise<TAck> {
  // A fetch in flight would overwrite the optimistic value with the old one.
  await queryClient.cancelQueries({ queryKey })
  const previous = queryClient.getQueryData<TData>(queryKey)
  queryClient.setQueryData<TData>(queryKey, update)
  try {
    return await socket.send<TAck>(type, data, { id, timeoutMs })
  } catch (err) {
    queryClient.setQueryData<TData>(queryKey, previous)
    // Events may have changed the value meanwhile: the server's copy wins.
    void queryClient.invalidateQueries({ queryKey })
    throw err
  }
}
