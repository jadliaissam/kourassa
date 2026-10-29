import { render } from '@testing-library/react'
import { createMemoryHistory } from '@tanstack/react-router'
import { App } from '../App'
import { createApp } from '../router'

/** Renders the whole app (router + query client) at `path`. */
export function renderApp(path = '/') {
  const app = createApp({ history: createMemoryHistory({ initialEntries: [path] }), retry: false })
  return { app, ...render(<App app={app} />) }
}
