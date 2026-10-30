import { createContext, useContext, useSyncExternalStore } from 'react'
import type { SocketClient, SocketState } from './socket'

export const SocketContext = createContext<SocketClient | null>(null)

/** The app's socket client, for `send` and `sendOptimistic`. */
export function useSocket(): SocketClient {
  const socket = useContext(SocketContext)
  if (!socket) throw new Error('useSocket must be used inside <RealtimeProvider>')
  return socket
}

/** The socket's status and number of unacked messages; re-renders on change. */
export function useSocketState(): SocketState {
  const socket = useSocket()
  return useSyncExternalStore(socket.subscribe, socket.getState)
}
