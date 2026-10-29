import { fireEvent, render, screen } from '@testing-library/react'
import { act } from '@testing-library/react'
import { applyTheme, initTheme, readThemePref, setThemePref, THEME_STORAGE_KEY } from './theme'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from './test/testids'
import { ThemeToggle } from './ui/ThemeToggle'

const LABELS = { group: 'Theme', light: 'Light', dark: 'Dark', system: 'System' }

function mockSystemDark(dark: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: dark,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    })),
  )
}

beforeEach(() => {
  localStorage.clear()
  document.documentElement.className = ''
  document.documentElement.style.colorScheme = ''
})

test('light and dark set the class and color-scheme on <html>', () => {
  applyTheme('dark')
  expect(document.documentElement).toHaveClass('dark')
  expect(document.documentElement.style.colorScheme).toBe('dark')
  applyTheme('light')
  expect(document.documentElement).not.toHaveClass('dark')
  expect(document.documentElement.style.colorScheme).toBe('light')
})

test('system follows prefers-color-scheme', () => {
  mockSystemDark(true)
  applyTheme('system')
  expect(document.documentElement).toHaveClass('dark')
  mockSystemDark(false)
  applyTheme('system')
  expect(document.documentElement).not.toHaveClass('dark')
})

test('the preference is stored, and garbage in storage reads as system', () => {
  setThemePref('dark')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
  expect(readThemePref()).toBe('dark')
  localStorage.setItem(THEME_STORAGE_KEY, 'purple')
  expect(readThemePref()).toBe('system')
})

test('the toggle switches the theme and marks the active choice', () => {
  const { container } = render(<ThemeToggle testId="demo-theme" labels={LABELS} />)
  expect(screen.getByTestId('demo-theme-system')).toHaveAttribute('aria-pressed', 'true')

  fireEvent.click(screen.getByTestId('demo-theme-dark'))
  expect(document.documentElement).toHaveClass('dark')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
  expect(screen.getByTestId('demo-theme-dark')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('demo-theme-system')).toHaveAttribute('aria-pressed', 'false')

  fireEvent.click(screen.getByTestId('demo-theme-light'))
  expect(document.documentElement).not.toHaveClass('dark')
  expect(screen.getByRole('group', { name: 'Theme' })).toBe(screen.getByTestId('demo-theme'))
  expect(screen.getByRole('button', { name: 'Light' })).toHaveAttribute('aria-pressed', 'true')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('two toggles stay in sync', () => {
  render(
    <>
      <ThemeToggle testId="demo-theme-a" labels={LABELS} />
      <ThemeToggle testId="demo-theme-b" labels={LABELS} />
    </>,
  )
  fireEvent.click(screen.getByTestId('demo-theme-a-dark'))
  expect(screen.getByTestId('demo-theme-b-dark')).toHaveAttribute('aria-pressed', 'true')
})

// A matchMedia whose "dark" state the test flips and whose listeners it can fire.
function controllableSystem(initialDark: boolean) {
  const listeners = new Set<() => void>()
  const state = { dark: initialDark }
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      get matches() {
        return state.dark
      },
      media: query,
      addEventListener: (_: string, fn: () => void) => listeners.add(fn),
      removeEventListener: (_: string, fn: () => void) => listeners.delete(fn),
    })),
  )
  return {
    listeners,
    setDark(dark: boolean) {
      state.dark = dark
      for (const fn of [...listeners]) fn()
    },
  }
}

describe('initTheme (app-wide, no ThemeToggle mounted)', () => {
  test('applies the stored preference at startup', () => {
    controllableSystem(false)
    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    const stop = initTheme()
    expect(document.documentElement).toHaveClass('dark')
    stop()
  })

  test('follows the system color scheme while the preference is system', () => {
    const system = controllableSystem(false)
    const stop = initTheme()
    expect(document.documentElement).not.toHaveClass('dark')
    act(() => system.setDark(true))
    expect(document.documentElement).toHaveClass('dark')
    act(() => system.setDark(false))
    expect(document.documentElement).not.toHaveClass('dark')
    stop()
  })

  test('ignores system changes when the user picked light or dark', () => {
    const system = controllableSystem(false)
    localStorage.setItem(THEME_STORAGE_KEY, 'light')
    const stop = initTheme()
    act(() => system.setDark(true))
    expect(document.documentElement).not.toHaveClass('dark')
    stop()
  })

  test('applies a preference changed in another tab (storage event)', () => {
    controllableSystem(false)
    const stop = initTheme()
    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: 'dark' }))
    })
    expect(document.documentElement).toHaveClass('dark')
    // Unrelated keys are ignored.
    localStorage.setItem(THEME_STORAGE_KEY, 'light')
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: 'something-else' }))
    })
    expect(document.documentElement).toHaveClass('dark')
    stop()
  })

  test('registers once: a second call replaces the first, and stop unregisters', () => {
    const system = controllableSystem(false)
    initTheme()
    const stop = initTheme()
    expect(system.listeners.size).toBe(1)
    stop()
    expect(system.listeners.size).toBe(0)
  })
})
