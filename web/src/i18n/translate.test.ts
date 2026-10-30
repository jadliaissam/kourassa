import { formatMessage, translate } from './translate'
import { dictionaries } from './messages'

describe('interpolation', () => {
  test('fills named placeholders, repeated ones included', () => {
    expect(formatMessage('Bonjour {name}, {name}!', 'fr', { name: 'Sara' })).toBe('Bonjour Sara, Sara!')
  })

  test('leaves a placeholder without a value visible', () => {
    expect(formatMessage('Bonjour {name}', 'fr', {})).toBe('Bonjour {name}')
  })

  test('formats numbers for the locale with Latin digits', () => {
    expect(formatMessage('{n} points', 'fr', { n: 1234.5 })).toMatch(/^1\s234,5 points$/)
    expect(formatMessage('{n} نقطة', 'ar-MA', { n: 1234.5 })).toBe('1.234,5 نقطة')
  })

  test('does not touch strings passed as values', () => {
    expect(formatMessage('Année {y}', 'fr', { y: '2026' })).toBe('Année 2026')
  })
})

describe('plurals', () => {
  const classes = { one: '{count} classe', other: '{count} classes' }

  test('French: 0 and 1 are singular, the rest plural', () => {
    expect(formatMessage(classes, 'fr', { count: 0 })).toBe('0 classe')
    expect(formatMessage(classes, 'fr', { count: 1 })).toBe('1 classe')
    expect(formatMessage(classes, 'fr', { count: 2 })).toBe('2 classes')
  })

  test('French million falls back to "other" when "many" is missing', () => {
    expect(formatMessage(classes, 'fr', { count: 1_000_000 })).toMatch(/classes$/)
  })

  test('Arabic uses all six forms', () => {
    const m = { zero: 'لا أقسام', one: 'قسم واحد', two: 'قسمان', few: '{count} أقسام', many: '{count} قسما', other: '{count} قسم' }
    const out = (count: number) => formatMessage(m, 'ar-MA', { count })
    expect([0, 1, 2, 3, 10, 11, 99, 100].map(out)).toEqual([
      'لا أقسام',
      'قسم واحد',
      'قسمان',
      '3 أقسام',
      '10 أقسام',
      '11 قسما',
      '99 قسما',
      '100 قسم',
    ])
  })

  test('a plural message needs a numeric count', () => {
    expect(() => formatMessage(classes, 'fr', {})).toThrow(/count/)
    expect(() => formatMessage(classes, 'fr', { count: '2' })).toThrow(/count/)
  })
})

describe('translate', () => {
  test('looks the key up in the locale dictionary', () => {
    expect(translate('fr', 'theme.dark')).toBe(dictionaries.fr['theme.dark'])
    expect(translate('ar', 'theme.dark')).toBe(dictionaries.ar['theme.dark'])
    expect(translate('ar', 'theme.dark')).not.toBe(translate('fr', 'theme.dark'))
  })
})
