import { QueryClient } from '@tanstack/react-query'
import { mockSockets } from '../test/mockSocket'
import { sendOptimistic } from './optimistic'
import { EventRegistry } from './registry'
import { SocketClient } from './socket'

function setup() {
  const sockets = mockSockets()
  const queryClient = new QueryClient()
  let n = 0
  const socket = new SocketClient({ queryClient, registry: new EventRegistry(), createSocket: sockets.create, newId: () => `m${++n}` })
  socket.start()
  sockets.last.accept(['user:1'])
  queryClient.setQueryData(['answers'], { q1: 'a' })
  return { socket, sockets, queryClient }
}

const write = (value: string) => ({
  queryKey: ['answers'],
  update: (old: Record<string, string> | undefined) => ({ ...old, q1: value }),
  type: 'answer.save',
  data: { q1: value },
})

test('the cache shows the write at once and keeps it once acked', async () => {
  const { socket, sockets, queryClient } = setup()
  const done = sendOptimistic(socket, queryClient, write('b'))
  await vi.waitFor(() => expect(sockets.last.sent).toHaveLength(1))
  expect(queryClient.getQueryData(['answers'])).toEqual({ q1: 'b' })
  expect(socket.getState().pending).toBe(1)

  sockets.last.receive({ type: 'ack', id: 'm1', ok: true, data: { rev: 2 } })
  await expect(done).resolves.toEqual({ rev: 2 })
  expect(queryClient.getQueryData(['answers'])).toEqual({ q1: 'b' })
  expect(socket.getState().pending).toBe(0)
})

test('a refused write puts the previous value back and refetches', async () => {
  const { socket, sockets, queryClient } = setup()
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
  const done = sendOptimistic(socket, queryClient, write('b')).catch((e: unknown) => e)
  await vi.waitFor(() => expect(sockets.last.sent).toHaveLength(1))

  sockets.last.receive({ type: 'ack', id: 'm1', ok: false, error: { code: 'forbidden', message: 'no' } })
  expect(await done).toMatchObject({ code: 'forbidden' })
  expect(queryClient.getQueryData(['answers'])).toEqual({ q1: 'a' })
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ['answers'] })
})
