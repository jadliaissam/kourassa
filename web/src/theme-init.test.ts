// public/theme-init.js is a classic script that runs before first paint, so it
// cannot import src/theme.ts or src/i18n/locale.ts. This test evaluates it
// against stubs and pins it to the same storage key, cookie name and decisions.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { detectLocale, LOCALE_COOKIE } from './i18n/locale'
import { THEME_STORAGE_KEY } from './theme'

const SCRIPT = readFileSync(join(process.cwd(), 'public', 'theme-init.js'), 'utf8')

interface Env {
  stored?: string | null
  systemDark: boolean
  storageThrows?: boolean
  cookie?: string
  cookieThrows?: boolean
  languages?: string[]
}

function run({ stored = null, systemDark, storageThrows = false, cookie = '', cookieThrows = false, languages = [] }: Env) {
  const keysRead: string[] = []
  const toggles: [string, boolean][] = []
  const style = { colorScheme: '' }
  const localStorage = {
    getItem(key: string) {
      keysRead.push(key)
      if (storageThrows) throw new Error('blocked')
      return stored
    },
  }
  const window = { matchMedia: (q: string) => ({ matches: q.includes('dark') && systemDark }) }
  const documentElement = {
    classList: { toggle: (name: string, on: boolean) => void toggles.push([name, on]) },
    style,
    lang: '',
    dir: '',
  }
  const document = {
    documentElement,
    get cookie(): string {
      if (cookieThrows) throw new Error('blocked')
      return cookie
    },
  }
  const navigator = { languages, language: languages[0] ?? 'en-US' }
  new Function('window', 'document', 'localStorage', 'navigator', SCRIPT)(window, document, localStorage, navigator)
  return { keysRead, toggles, colorScheme: style.colorScheme, lang: documentElement.lang, dir: documentElement.dir }
}

test('reads the same storage key as src/theme.ts', () => {
  expect(run({ systemDark: false }).keysRead).toEqual([THEME_STORAGE_KEY])
})

test.each([
  { stored: 'dark', systemDark: false, dark: true },
  { stored: 'dark', systemDark: true, dark: true },
  { stored: 'light', systemDark: true, dark: false },
  { stored: 'light', systemDark: false, dark: false },
  { stored: 'system', systemDark: true, dark: true },
  { stored: 'system', systemDark: false, dark: false },
  { stored: null, systemDark: true, dark: true },
  { stored: null, systemDark: false, dark: false },
  { stored: 'garbage', systemDark: true, dark: true },
])('stored $stored with system dark=$systemDark renders dark=$dark', ({ stored, systemDark, dark }) => {
  const r = run({ stored, systemDark })
  expect(r.toggles).toEqual([['dark', dark]])
  expect(r.colorScheme).toBe(dark ? 'dark' : 'light')
})

test('falls back to the system preference when storage is blocked', () => {
  expect(run({ storageThrows: true, systemDark: true }).toggles).toEqual([['dark', true]])
  expect(run({ storageThrows: true, systemDark: false }).toggles).toEqual([['dark', false]])
})

describe('lang and dir', () => {
  const cases = [
    { cookie: `${LOCALE_COOKIE}=ar`, languages: ['fr-FR'], lang: 'ar', dir: 'rtl' },
    { cookie: `theme=x; ${LOCALE_COOKIE}=fr; a=b`, languages: ['ar-MA'], lang: 'fr', dir: 'ltr' },
    { cookie: '', languages: ['en-US', 'ar-MA', 'fr'], lang: 'ar', dir: 'rtl' },
    { cookie: '', languages: ['en-US', 'fr-CA'], lang: 'fr', dir: 'ltr' },
    { cookie: `${LOCALE_COOKIE}=de`, languages: ['ar'], lang: 'ar', dir: 'rtl' },
    { cookie: '', languages: ['en-US', 'de'], lang: 'fr', dir: 'ltr' },
    { cookie: '', languages: [], lang: 'fr', dir: 'ltr' },
  ]

  test.each(cases)('cookie "$cookie" with languages $languages gives $lang/$dir', ({ cookie, languages, lang, dir }) => {
    const r = run({ systemDark: false, cookie, languages })
    expect([r.lang, r.dir]).toEqual([lang, dir])
  })

  test('blocked cookies fall back to the browser language, in the script and in detectLocale', () => {
    const r = run({ systemDark: false, cookieThrows: true, languages: ['ar-MA'] })
    expect([r.lang, r.dir]).toEqual(['ar', 'rtl'])
    expect(run({ systemDark: false, cookieThrows: true, languages: ['en-US'] }).lang).toBe('fr')

    vi.spyOn(document, 'cookie', 'get').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['ar-MA'])
    expect(detectLocale()).toBe('ar')
  })

  test.each(cases)('src/i18n/locale.ts agrees: cookie "$cookie" with languages $languages', ({ cookie, languages, lang }) => {
    document.cookie = `${LOCALE_COOKIE}=; Max-Age=0; Path=/`
    if (cookie) document.cookie = cookie.split(';').find((c) => c.includes(LOCALE_COOKIE))!.trim()
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
    expect(detectLocale()).toBe(lang)
  })
})
