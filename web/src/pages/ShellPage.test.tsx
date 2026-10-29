import { screen } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

function mockFetch(response: Response) {
  const fn = vi.fn<typeof fetch>(async () => response)
  vi.stubGlobal('fetch', fn)
  return fn
}

test('shows the wordmark and the deployed revision', async () => {
  const fetchMock = mockFetch(new Response('abc123\n', { status: 200 }))
  const { container } = renderApp('/')

  expect(await screen.findByTestId('shell-wordmark')).toHaveTextContent('Kourassa')
  expect(await screen.findByText('abc123')).toHaveAttribute('data-testid', 'shell-revision-value')
  expect(fetchMock).toHaveBeenCalledWith('/revision.txt', expect.objectContaining({ cache: 'no-store' }))
  expect(screen.getByTestId('shell-page')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('says unavailable when the revision cannot be fetched', async () => {
  mockFetch(new Response('nope', { status: 502 }))
  renderApp('/')

  expect(await screen.findByText('unavailable')).toHaveAttribute('data-testid', 'shell-revision-value')
})
