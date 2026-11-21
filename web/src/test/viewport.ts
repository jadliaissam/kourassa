import { afterEach, beforeEach, vi } from 'vitest'
import { DESKTOP_QUERY } from '../ui/useIsPhone'

/**
 * jsdom's matchMedia (test/setup.ts) matches nothing, which reads as a phone.
 * A test file about the desktop layout calls this at its top level to run at
 * a desktop width.
 */
export function stubDesktopViewport() {
  beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === DESKTOP_QUERY, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })
}
