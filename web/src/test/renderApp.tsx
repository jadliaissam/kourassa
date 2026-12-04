import { render } from '@testing-library/react'
import { StrictMode } from 'react'
import { createMemoryHistory } from '@tanstack/react-router'
import { App } from '../App'
import { createApp } from '../router'
import { mockSockets } from './mockSocket'

/**
 * Renders the whole app (router + query client) at `path`; the socket is a
 * mock (`sockets`). `strict`: inside <StrictMode>, as main.tsx does. `retry`:
 * keep the app's retry of network errors and 5xx (off by default).
 */
export function renderApp(path = '/', { strict = false, retry = false } = {}) {
  const sockets = mockSockets()
  const app = createApp({
    history: createMemoryHistory({ initialEntries: [path] }),
    retry,
    socket: { createSocket: sockets.create, backoff: { baseMs: 10, maxMs: 10 } },
  })
  const ui = <App app={app} />
  return { app, sockets, ...render(strict ? <StrictMode>{ui}</StrictMode> : ui) }
}
