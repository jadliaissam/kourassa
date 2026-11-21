import { useSyncExternalStore } from 'react'

/**
 * The phone/desktop split of the redesign (UX decision 5, design-spec §3):
 * below 768px (Tailwind `md`, 48rem) the phone patterns (bottom nav, app
 * header with back, bottom sheets, sticky action bars), from 768px the
 * desktop ones. CSS should use `md:` / `max-md:`; this hook is for the
 * places where the markup itself differs (a Dialog or a BottomSheet).
 */
export const DESKTOP_QUERY = '(min-width: 48rem)'

function subscribe(onChange: () => void): () => void {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {}
  const mq = window.matchMedia(DESKTOP_QUERY)
  mq.addEventListener('change', onChange)
  return () => mq.removeEventListener('change', onChange)
}

function isPhone(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  return !window.matchMedia(DESKTOP_QUERY).matches
}

/**
 * True below 768px. Follows the window as it resizes (or a device rotates).
 * Server rendering and engines without matchMedia get the desktop layout.
 */
export function useIsPhone(): boolean {
  return useSyncExternalStore(subscribe, isPhone, () => false)
}
