// Theme preference (system | light | dark). The class on <html> is first set
// before paint by public/theme-init.js, which reads the same storage key.
import { useCallback, useSyncExternalStore } from 'react'

export type ThemePref = 'system' | 'light' | 'dark'

export const THEME_STORAGE_KEY = 'kourassa-theme'
const CHANGE_EVENT = 'kourassa-theme-change'
const DARK_QUERY = '(prefers-color-scheme: dark)'

export function isThemePref(v: unknown): v is ThemePref {
  return v === 'system' || v === 'light' || v === 'dark'
}

export function readThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(THEME_STORAGE_KEY)
    return isThemePref(v) ? v : 'system'
  } catch {
    return 'system'
  }
}

export function prefersDark(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia(DARK_QUERY).matches
}

/** Whether `pref` renders dark right now. */
export function isDark(pref: ThemePref): boolean {
  return pref === 'dark' || (pref === 'system' && prefersDark())
}

/** Puts the resolved theme on <html> (class and color-scheme). */
export function applyTheme(pref: ThemePref) {
  const dark = isDark(pref)
  const root = document.documentElement
  root.classList.toggle('dark', dark)
  root.style.colorScheme = dark ? 'dark' : 'light'
}

/** Stores and applies a preference, and tells subscribed components. */
export function setThemePref(pref: ThemePref) {
  try {
    localStorage.setItem(THEME_STORAGE_KEY, pref)
  } catch {
    // storage blocked: the choice still applies until reload
  }
  applyTheme(pref)
  window.dispatchEvent(new Event(CHANGE_EVENT))
}

let stopThemeSync: (() => void) | null = null

/**
 * Applies the stored preference and keeps <html> in step with it for the life
 * of the page, whether or not a ThemeToggle is mounted: the system color scheme
 * changing (while the preference is "system") and another tab changing the
 * stored preference. Call once at startup (main.tsx); calling again replaces
 * the previous registration. Returns a function that unregisters.
 */
export function initTheme(): () => void {
  stopThemeSync?.()
  const mq = typeof window.matchMedia === 'function' ? window.matchMedia(DARK_QUERY) : null
  const onSystemChange = () => {
    if (readThemePref() === 'system') applyTheme('system')
  }
  const onStorage = (e: StorageEvent) => {
    if (e.key === null || e.key === THEME_STORAGE_KEY) applyTheme(readThemePref())
  }
  applyTheme(readThemePref())
  mq?.addEventListener('change', onSystemChange)
  window.addEventListener('storage', onStorage)
  const stop = () => {
    mq?.removeEventListener('change', onSystemChange)
    window.removeEventListener('storage', onStorage)
    if (stopThemeSync === stop) stopThemeSync = null
  }
  stopThemeSync = stop
  return stop
}

// Components re-render when the preference changes here or in another tab; the
// class on <html> is initTheme's job.
function subscribe(onChange: () => void) {
  window.addEventListener(CHANGE_EVENT, onChange)
  window.addEventListener('storage', onChange)
  return () => {
    window.removeEventListener(CHANGE_EVENT, onChange)
    window.removeEventListener('storage', onChange)
  }
}

/** The stored preference and a setter; re-renders when it changes anywhere. */
export function useThemePref(): [ThemePref, (pref: ThemePref) => void] {
  const pref = useSyncExternalStore(subscribe, readThemePref, () => 'system' as const)
  const set = useCallback((p: ThemePref) => setThemePref(p), [])
  return [pref, set]
}
