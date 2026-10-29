// public/theme-init.js is a classic script that runs before first paint, so it
// cannot import src/theme.ts. This test evaluates it against stubs and pins
// the two to the same storage key and the same decision.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { THEME_STORAGE_KEY } from './theme'

const SCRIPT = readFileSync(join(process.cwd(), 'public', 'theme-init.js'), 'utf8')

interface Env {
  stored?: string | null
  systemDark: boolean
  storageThrows?: boolean
}

function run({ stored = null, systemDark, storageThrows = false }: Env) {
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
  const document = {
    documentElement: {
      classList: { toggle: (name: string, on: boolean) => void toggles.push([name, on]) },
      style,
    },
  }
  new Function('window', 'document', 'localStorage', SCRIPT)(window, document, localStorage)
  return { keysRead, toggles, colorScheme: style.colorScheme }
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
