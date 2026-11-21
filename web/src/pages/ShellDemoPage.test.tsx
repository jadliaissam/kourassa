import { screen } from '@testing-library/react'
import { afterEach, beforeEach } from 'vitest'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { DESKTOP_QUERY } from '../ui/useIsPhone'

describe('/dev/shell', () => {
  const original = window.matchMedia
  let desktop = true
  beforeEach(() => {
    window.matchMedia = ((query: string) => ({
      matches: query === DESKTOP_QUERY ? desktop : false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia
  })
  afterEach(() => {
    window.matchMedia = original
  })

  test('desktop: the page and the framed phone page, one <main> and one <h1>, unique test ids', async () => {
    desktop = true
    const { container } = renderApp('/dev/shell')
    expect(await screen.findByTestId('shell-demo')).toBeInTheDocument()
    expect(screen.getByTestId('shell-desktop')).toBeInTheDocument()
    expect(screen.getByTestId('shell-phone')).toBeInTheDocument()
    expect(container.querySelectorAll('main')).toHaveLength(1)
    expect(container.querySelectorAll('h1')).toHaveLength(1)
    expect(screen.getByTestId('shell-phone-header-title').tagName).toBe('H2')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('phone: only the phone page, with its own <main> and <h1>, unique test ids', async () => {
    desktop = false
    const { container } = renderApp('/dev/shell')
    expect(await screen.findByTestId('shell-phone')).toBeInTheDocument()
    expect(screen.queryByTestId('shell-desktop')).not.toBeInTheDocument()
    expect(container.querySelectorAll('main')).toHaveLength(1)
    expect(screen.getByTestId('shell-phone-header-title').tagName).toBe('H1')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
})
