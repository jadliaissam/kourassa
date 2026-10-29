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

function subscribe(onChange: () => void) {
  const mq = typeof window.matchMedia === 'function' ? window.matchMedia(DARK_QUERY) : null
  const onSystem = () => {
    if (readThemePref() === 'system') applyTheme('system')
    onChange()
  }
  window.addEventListener(CHANGE_EVENT, onChange)
  window.addEventListener('storage', onChange)
  mq?.addEventListener('change', onSystem)
  return () => {
    window.removeEventListener(CHANGE_EVENT, onChange)
    window.removeEventListener('storage', onChange)
    mq?.removeEventListener('change', onSystem)
  }
}

/** The stored preference and a setter; re-renders when it changes anywhere. */
export function useThemePref(): [ThemePref, (pref: ThemePref) => void] {
  const pref = useSyncExternalStore(subscribe, readThemePref, () => 'system' as const)
  const set = useCallback((p: ThemePref) => setThemePref(p), [])
  return [pref, set]
}
