// fr.json is the source of truth; ar.json must have exactly the same keys, the
// same {placeholders} in each message, and every plural form its language needs.
import ar from './ar.json'
import fr from './fr.json'
import { INTL_TAG, type Locale, type Message } from './messages'

type Raw = Record<string, Message>

const placeholders = (text: string) => [...new Set([...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]!))].sort()
const texts = (m: Message) => (typeof m === 'string' ? [m] : Object.values(m))
const placeholdersOf = (m: Message) => placeholders(texts(m).join(' '))

/** Plural categories a language uses for whole numbers (fr: one/other, ar: all six). */
function requiredForms(locale: Locale): string[] {
  const rules = new Intl.PluralRules(INTL_TAG[locale])
  return [...new Set(Array.from({ length: 1001 }, (_, n) => rules.select(n)))].sort()
}

/** Every way `other` differs from `base`; an empty list means the dictionaries agree. */
export function compareDictionaries(base: Raw, other: Raw, locale: Locale): string[] {
  const problems: string[] = []
  for (const key of Object.keys(base)) {
    const b = base[key]!
    const o = other[key]
    if (o === undefined) {
      problems.push(`${locale}: missing key "${key}"`)
      continue
    }
    // Compared over all forms of a message: Arabic "one" may say "a class" with no {count}.
    const want = placeholdersOf(b)
    const got = placeholdersOf(o)
    if (want.join() !== got.join()) {
      problems.push(`${locale}: "${key}" has placeholders {${got.join(',')}} but fr has {${want.join(',')}}`)
    }
    if (typeof o !== 'string') {
      for (const form of requiredForms(locale)) {
        if (!o[form as keyof typeof o]) problems.push(`${locale}: "${key}" lacks the plural form "${form}"`)
      }
    }
  }
  for (const key of Object.keys(other)) if (!(key in base)) problems.push(`${locale}: extra key "${key}" (not in fr)`)
  for (const [key, m] of Object.entries(other)) {
    if (texts(m).some((t) => t.trim() === '')) problems.push(`${locale}: "${key}" is empty`)
  }
  return problems
}

test('ar.json has every key of fr.json, the same placeholders and all plural forms', () => {
  expect(compareDictionaries(fr as Raw, ar as Raw, 'ar')).toEqual([])
})

test('fr.json has every key of ar.json (no orphan translations)', () => {
  expect(Object.keys(ar).sort()).toEqual(Object.keys(fr).sort())
})

test('fr.json messages with plural forms provide the forms French needs', () => {
  for (const [key, m] of Object.entries(fr as Raw)) {
    if (typeof m === 'string') continue
    for (const form of requiredForms('fr')) expect(m[form as keyof typeof m], `${key}.${form}`).toBeTruthy()
  }
})

describe('compareDictionaries catches drift', () => {
  const base: Raw = { 'a.title': 'Titre', 'a.hello': 'Bonjour {name}', 'a.count': { one: '{count} classe', other: '{count} classes' } }
  const ok: Raw = {
    'a.title': 'عنوان',
    'a.hello': 'مرحبا {name}',
    'a.count': { zero: 'لا أقسام', one: 'قسم', two: 'قسمان', few: '{count} أقسام', many: '{count} قسما', other: '{count} قسم' },
  }

  test('a complete translation passes', () => {
    expect(compareDictionaries(base, ok, 'ar')).toEqual([])
  })

  test('a missing key fails', () => {
    const rest = Object.fromEntries(Object.entries(ok).filter(([key]) => key !== 'a.title'))
    expect(compareDictionaries(base, rest, 'ar')).toEqual(['ar: missing key "a.title"'])
  })

  test('an extra key fails', () => {
    expect(compareDictionaries(base, { ...ok, 'a.extra': 'x' }, 'ar')).toEqual(['ar: extra key "a.extra" (not in fr)'])
  })

  test('a different placeholder fails', () => {
    const problems = compareDictionaries(base, { ...ok, 'a.hello': 'مرحبا {user}' }, 'ar')
    expect(problems).toHaveLength(1)
    expect(problems[0]).toContain('"a.hello" has placeholders {user}')
  })

  test('an Arabic plural without all six forms fails', () => {
    const problems = compareDictionaries(base, { ...ok, 'a.count': { one: 'قسم', other: '{count} قسم' } }, 'ar')
    expect(problems).toEqual(['few', 'many', 'two', 'zero'].map((f) => `ar: "a.count" lacks the plural form "${f}"`))
  })

  test('an empty translation fails', () => {
    expect(compareDictionaries(base, { ...ok, 'a.title': ' ' }, 'ar')).toEqual(['ar: "a.title" is empty'])
  })
})
