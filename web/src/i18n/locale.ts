// Locale preference for the anonymous visitor: a client-set cookie, so a later
// server-rendered or emailed page can read it too. Signed-in users keep the
// cookie too until account settings can save `accounts.locale` (see
// docs/specs/web-app.md). public/theme-init.js reads the same cookie
// before first paint to set <html lang dir>; keep the two in sync.
import { loadArabicFont } from './arabic-font'
import { DEFAULT_LOCALE, DIRECTION, isLocale, type Locale } from './messages'

export const LOCALE_COOKIE = 'kourassa-locale'
const ONE_YEAR_S = 365 * 24 * 60 * 60

export function readLocaleCookie(): Locale | null {
  let jar = ''
  try {
    jar = document.cookie
  } catch {
    // cookies blocked (sandboxed frame): treat as none saved
  }
  for (const part of jar.split(';')) {
    const eq = part.indexOf('=')
    if (eq !== -1 && part.slice(0, eq).trim() === LOCALE_COOKIE) {
      const v = part.slice(eq + 1).trim()
      return isLocale(v) ? v : null
    }
  }
  return null
}

/** SameSite=Lax, Path=/, one year; not HttpOnly (the SPA sets it); Secure on https. */
export function writeLocaleCookie(locale: Locale) {
  const secure = window.location.protocol === 'https:' ? '; Secure' : ''
  try {
    document.cookie = `${LOCALE_COOKIE}=${locale}; Path=/; Max-Age=${ONE_YEAR_S}; SameSite=Lax${secure}`
  } catch {
    // cookies blocked: the choice still applies until reload
  }
}

/** First supported language in the browser's preference list (`ar-MA` counts as `ar`). */
export function localeFromNavigator(): Locale | null {
  const langs = navigator.languages.length > 0 ? navigator.languages : [navigator.language]
  for (const tag of langs) {
    const primary = tag.toLowerCase().split('-')[0]
    if (isLocale(primary)) return primary
  }
  return null
}

/** Saved cookie, then the browser's languages, then French. */
export function detectLocale(): Locale {
  return readLocaleCookie() ?? localeFromNavigator() ?? DEFAULT_LOCALE
}

/** Puts `lang` and `dir` on <html> and, for Arabic, starts loading its font. */
export function applyDocumentLocale(locale: Locale) {
  const root = document.documentElement
  root.lang = locale
  root.dir = DIRECTION[locale]
  if (locale === 'ar') loadArabicFont()
}
