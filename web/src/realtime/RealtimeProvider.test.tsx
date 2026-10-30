import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { ADMIN, fakeApi } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId } from '../test/testids'
import { OFFLINE_BANNER_DELAY_MS } from './RealtimeProvider'
import { events } from './registry'
import { CLOSE_SESSION_ENDED } from './socket'

const TOPIC = `user:${ADMIN.id}`

test('anonymous visitors get no socket', async () => {
  fakeApi()
  const { sockets } = renderApp('/login')
  await screen.findByTestId('login-form')
  expect(sockets.sockets).toHaveLength(0)
})

test('a dropped connection shows the offline banner; the reconnect hides it and resumes', async () => {
  fakeApi({ account: ADMIN })
  const seen: number[] = []
  const off = events.on('test.changed', (e) => seen.push(e.seq!))
  try {
    const { sockets } = renderApp('/admin')
    await screen.findByTestId('admin-shell')
    await waitFor(() => expect(sockets.sockets).toHaveLength(1))
    expect(sockets.last.url).toBe('ws://localhost:3000/app/ws?v=1')
    act(() => {
      sockets.last.accept([TOPIC])
      sockets.last.receive({ type: 'test.changed', topic: TOPIC, seq: 5 })
    })

    act(() => sockets.last.drop())
    // Not at once: a deploy's quick reconnect does not flash it.
    expect(screen.queryByTestId('offline-banner')).not.toBeInTheDocument()
    // The server stays away: the retries fail before opening.
    await waitFor(() => expect(sockets.sockets.length).toBeGreaterThan(1))
    act(() => sockets.last.drop())
    const banner = await screen.findByTestId('offline-banner', {}, { timeout: OFFLINE_BANNER_DELAY_MS + 1000 })
    const region = screen.getByTestId('offline-status')
    expect(region).toHaveAttribute('role', 'status')
    expect(region).toContainElement(banner)
    expect(banner).toHaveTextContent('Hors ligne — reconnexion…')
    expectEveryElementHasTestId(region)

    // The server is back for the retry in flight.
    const ws = sockets.last
    expect(ws.closed).toBeNull()
    act(() => ws.accept([TOPIC]))
    expect(screen.queryByTestId('offline-banner')).not.toBeInTheDocument()
    expect(screen.getByTestId('offline-status')).toBeEmptyDOMElement()
    const resume = ws.lastSent('resume')!
    expect(resume.data).toEqual({ topics: { [TOPIC]: 5 } })
    act(() => {
      ws.receive({ type: 'ack', id: resume.id, ok: true, data: { resync: [], ignored: [] } })
      ws.receive({ type: 'test.changed', topic: TOPIC, seq: 6 })
    })
    expect(seen).toEqual([5, 6])
  } finally {
    off()
  }
})

test('close 4401 sends the visitor to login with the expired notice', async () => {
  fakeApi({ account: ADMIN })
  const { sockets } = renderApp('/admin')
  await screen.findByTestId('admin-shell')
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => {
    sockets.last.accept([TOPIC])
    sockets.last.drop(CLOSE_SESSION_ENDED)
  })
  expect(await screen.findByTestId('login-expired')).toBeInTheDocument()
  await new Promise((r) => setTimeout(r, 50))
  expect(sockets.sockets).toHaveLength(1)
})

test('signing out closes the socket', async () => {
  fakeApi({ account: ADMIN })
  const { sockets } = renderApp('/admin')
  await screen.findByTestId('admin-shell')
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept([TOPIC]))
  fireEvent.click(screen.getByTestId('admin-shell-topbar-user'))
  fireEvent.click(await screen.findByTestId('admin-shell-topbar-user-logout'))
  await screen.findByTestId('login-form')
  expect(sockets.last.closed).toEqual({ code: 1000, reason: 'stopped' })
  expect(sockets.sockets).toHaveLength(1)
})

test('under StrictMode exactly one socket stays open', async () => {
  fakeApi({ account: ADMIN })
  const { sockets } = renderApp('/admin', { strict: true })
  await screen.findByTestId('admin-shell')
  await waitFor(() => expect(sockets.sockets.length).toBeGreaterThan(0))
  expect(sockets.sockets.filter((s) => !s.closed)).toHaveLength(1)
})
