import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { useI18n } from '../i18n/i18n-context'
import { SocketClient } from '../realtime/socket'
import { SocketContext } from '../realtime/socket-context'
import { mockSockets } from '../test/mockSocket'
import { LocaleQueryReset } from './LocaleQueryReset'

let calls = 0

function Probe() {
  const { locale, setLocale } = useI18n()
  const list = useQuery({ queryKey: ['members'], queryFn: () => Promise.resolve(`fetch-${++calls}`) })
  return (
    <>
      <button data-testid="switch" onClick={() => setLocale(locale === 'fr' ? 'ar' : 'fr')} />
      <span data-testid="data">{list.data ?? 'loading'}</span>
    </>
  )
}

function setup() {
  calls = 0
  const qc = new QueryClient()
  qc.setQueryData(['me'], { id: 'a1' })
  const reset = vi.spyOn(qc, 'resetQueries')
  render(
    <I18nProvider initialLocale="fr">
      <QueryClientProvider client={qc}>
        <LocaleQueryReset />
        <Probe />
      </QueryClientProvider>
    </I18nProvider>,
  )
  return { qc, reset }
}

test('a language switch resets the queries (the server picks names per language) but not the account', async () => {
  const { qc, reset } = setup()
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-1'))
  expect(reset).not.toHaveBeenCalled() // mounting is not a switch
  act(() => screen.getByTestId('switch').click())
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-2'))
  expect(reset).toHaveBeenCalledTimes(1)
  expect(qc.getQueryData(['me'])).toEqual({ id: 'a1' })
})

test('a query marked the same in every language keeps its data through a switch', async () => {
  const { qc } = setup()
  qc.getQueryCache().build(qc, { queryKey: ['keys'], meta: { sameInEveryLanguage: true } })
  qc.setQueryData(['keys'], ['openai'])
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-1'))
  act(() => screen.getByTestId('switch').click())
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-2'))
  expect(qc.getQueryData(['keys'])).toEqual(['openai'])
})

function SocketProbe({ socket }: { socket: SocketClient }) {
  const { locale, setLocale } = useI18n()
  const roster = useQuery({ queryKey: ['roster'], queryFn: () => socket.send<string>('roster.ask', {}), staleTime: Infinity })
  return (
    <>
      <button data-testid="socket-switch" onClick={() => setLocale(locale === 'fr' ? 'ar' : 'fr')} />
      <span data-testid="socket-data">{roster.data ?? 'loading'}</span>
    </>
  )
}

test('a language switch reconnects the socket first: the reset query is asked again over the new connection', async () => {
  const sockets = mockSockets()
  const qc = new QueryClient()
  let n = 0
  const socket = new SocketClient({ queryClient: qc, createSocket: sockets.create, url: () => 'ws://test/app/ws?v=1', newId: () => `m${++n}` })
  socket.start()
  act(() => sockets.last.accept(['user:1']))
  render(
    <I18nProvider initialLocale="fr">
      <QueryClientProvider client={qc}>
        <SocketContext value={socket}>
          <LocaleQueryReset />
          <SocketProbe socket={socket} />
        </SocketContext>
      </QueryClientProvider>
    </I18nProvider>,
  )
  const first = sockets.last
  await waitFor(() => expect(first.lastSent('roster.ask')).toBeDefined())
  act(() => first.receive({ type: 'ack', id: first.lastSent('roster.ask')!.id, ok: true, data: 'Amina Benali' }))
  await waitFor(() => expect(screen.getByTestId('socket-data')).toHaveTextContent('Amina Benali'))

  act(() => screen.getByTestId('socket-switch').click())
  // The old connection closes before anything is asked again on it.
  expect(sockets.sockets).toHaveLength(2)
  expect(first.closed).toEqual({ code: 1000, reason: 'reconnect' })
  expect(first.sent.filter((m) => m.type === 'roster.ask')).toHaveLength(1)
  const next = sockets.last
  act(() => next.accept(['user:1']))
  await waitFor(() => expect(next.lastSent('roster.ask')).toBeDefined())
  act(() => next.receive({ type: 'ack', id: next.lastSent('roster.ask')!.id, ok: true, data: 'أمينة بنعلي' }))
  await waitFor(() => expect(screen.getByTestId('socket-data')).toHaveTextContent('أمينة بنعلي'))
  socket.stop()
})
