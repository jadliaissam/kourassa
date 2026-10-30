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

  expect(await screen.findByText('indisponible')).toHaveAttribute('data-testid', 'shell-revision-api')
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

describe('language', () => {
  afterEach(() => {
    document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
  })

  test('the shell starts in French and the toggle switches it to Arabic (rtl) and back', async () => {
    mockFetch(new Response('nope', { status: 502 }))
    const { container } = renderApp('/')

    expect(await screen.findByText('indisponible')).toBeInTheDocument()
    expect(screen.getByTestId('shell-theme-dark')).toHaveAccessibleName('Sombre')
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')

    fireEvent.click(screen.getByTestId('shell-language-ar'))
    expect(screen.getByTestId('shell-revision-api')).toHaveTextContent('غير متاح')
    expect(screen.getByTestId('shell-theme-dark')).toHaveAccessibleName('داكن')
    expect(screen.getByRole('group', { name: 'المظهر' })).toBeInTheDocument()
    expect(document.documentElement).toHaveAttribute('lang', 'ar')
    expect(document.documentElement).toHaveAttribute('dir', 'rtl')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)

    fireEvent.click(screen.getByTestId('shell-language-fr'))
    expect(screen.getByTestId('shell-revision-api')).toHaveTextContent('indisponible')
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')
  })
})
