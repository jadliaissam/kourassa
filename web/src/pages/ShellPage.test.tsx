import { fireEvent, screen } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

function mockFetch(response: Response) {
  const fn = vi.fn<typeof fetch>(async () => response)
  vi.stubGlobal('fetch', fn)
  return fn
}

test('shows the wordmark and the web and API revisions', async () => {
  vi.stubEnv('VITE_REVISION', 'web456')
  const fetchMock = mockFetch(new Response('abc123\n', { status: 200 }))
  const { container } = renderApp('/')

  expect(await screen.findByTestId('shell-wordmark')).toHaveTextContent('Kourassa')
  expect(await screen.findByText('abc123')).toHaveAttribute('data-testid', 'shell-revision-api')
  expect(screen.getByTestId('shell-revision-web')).toHaveTextContent('web456')
  expect(fetchMock).toHaveBeenCalledWith('/revision.txt', expect.objectContaining({ cache: 'no-store' }))
  expect(screen.getByTestId('shell-page')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('falls back to dev when the web build has no revision', async () => {
  vi.stubEnv('VITE_REVISION', '')
  mockFetch(new Response('abc123\n', { status: 200 }))
  renderApp('/')

  expect(await screen.findByTestId('shell-revision-web')).toHaveTextContent(/^dev$/)
})

test('says unavailable when the API revision cannot be fetched', async () => {
  mockFetch(new Response('nope', { status: 502 }))
  renderApp('/')

  expect(await screen.findByText('unavailable')).toHaveAttribute('data-testid', 'shell-revision-api')
  expect(screen.getByTestId('shell-revision-web')).toBeInTheDocument()
})

test('the theme toggle on the shell switches light and dark', async () => {
  mockFetch(new Response('abc123\n', { status: 200 }))
  renderApp('/')

  fireEvent.click(await screen.findByTestId('shell-theme-dark'))
  expect(document.documentElement).toHaveClass('dark')
  fireEvent.click(screen.getByTestId('shell-theme-light'))
  expect(document.documentElement).not.toHaveClass('dark')
})
