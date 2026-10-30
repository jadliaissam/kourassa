import { render } from '@testing-library/react'
import { createMemoryHistory } from '@tanstack/react-router'
import { App } from '../App'
import { createApp } from '../router'
import { mockSockets } from './mockSocket'

/** Renders the whole app (router + query client) at `path`; the socket is a mock (`sockets`). */
export function renderApp(path = '/') {
  const sockets = mockSockets()
  const app = createApp({
    history: createMemoryHistory({ initialEntries: [path] }),
    retry: false,
    socket: { createSocket: sockets.create, backoff: { baseMs: 10, maxMs: 10 } },
  })
  return { app, sockets, ...render(<App app={app} />) }
}
