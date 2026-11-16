import { fireEvent, render, renderHook, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { LanguageToggle } from '../ui/LanguageToggle'
import { createFormatters, DEFAULT_TIME_ZONE, isValidTimeZone, PLACEHOLDER } from './format'
import { I18nProvider } from './I18nProvider'
import { TimeZoneProvider } from './TimeZoneProvider'
import { useFormat, useTimeZone } from './time-zone'

// Latin digits in both languages: no Arabic-Indic digit may ever appear.
const ARABIC_INDIC_DIGITS = /[٠-٩۰-۹]/

describe('the org time zone, not the browser one', () => {
  // Zones with fixed, long-stable rules, so the expectations hold on any ICU/tzdata build
  // (Morocco's rules differ between tzdata releases; see the Casablanca DST tests below).
  // 23:30 UTC on 30 Oct 2026 is already 31 Oct 05:00 in Asia/Kolkata (UTC+5:30, no DST).
  const instant = '2026-10-30T23:30:00Z'
  const originalTZ = process.env.TZ

  afterEach(() => {
    if (originalTZ === undefined) delete process.env.TZ
    else process.env.TZ = originalTZ
  })

  test.each(['UTC', 'America/Los_Angeles', 'Pacific/Kiritimati'])('browser zone %s changes nothing', (browserZone) => {
    process.env.TZ = browserZone
    const f = createFormatters('fr', 'Asia/Kolkata')
    expect(f.time(instant)).toBe('05:00')
    expect(f.date(instant, 'long')).toBe('31 octobre 2026')
    expect(f.date(instant, 'short')).toBe('31/10/2026')
  })

  test('the same instant reads differently in another org zone', () => {
    expect(createFormatters('fr', 'America/New_York').time(instant)).toBe('19:30')
    expect(createFormatters('fr', 'Asia/Tokyo').date(instant)).toBe('31 oct. 2026')
  })

  test('the default is Africa/Casablanca', () => {
    expect(DEFAULT_TIME_ZONE).toBe('Africa/Casablanca')
    expect(createFormatters('fr', DEFAULT_TIME_ZONE).timeZone).toBe('Africa/Casablanca')
  })

  test('no zone yet (null): every instant is a placeholder, a bare calendar date still reads', () => {
    const f = createFormatters('fr', null)
    expect(f.timeZone).toBeNull()
    for (const s of [f.time(instant), f.date(instant), f.dateTime(instant), f.dayMonth(instant), f.relative(instant)]) expect(s).toBe(PLACEHOLDER)
    expect(f.date('2026-10-30', 'long')).toBe('30 octobre 2026')
    expect(f.number(3)).toBe('3')
  })
})

describe('DST boundaries', () => {
  test('Europe/Paris spring forward 2026-03-29: 01:59 is followed by 03:00', () => {
    const f = createFormatters('fr', 'Europe/Paris')
    expect(f.time('2026-03-29T00:59:00Z')).toBe('01:59')
    expect(f.time('2026-03-29T01:00:00Z')).toBe('03:00')
  })

  test('Europe/Paris fall back 2026-10-25: the 02:xx hour happens twice', () => {
    const f = createFormatters('fr', 'Europe/Paris')
    expect(f.time('2026-10-25T00:30:00Z')).toBe('02:30')
    expect(f.time('2026-10-25T01:30:00Z')).toBe('02:30')
    expect(f.time('2026-10-25T02:00:00Z')).toBe('03:00')
  })

  // Morocco is on UTC+1 except during Ramadan, when it is UTC+0. Only the Ramadan 2026 transitions
  // are asserted: every tzdata release agrees on them, while later rules do not (tzdata 2026e, in
  // Node 22's ICU, puts Casablanca on UTC+0 from 2026-09-20; 2025b keeps UTC+1).
  test('Africa/Casablanca drops to UTC+0 for Ramadan 2026 (2026-02-15 02:00 UTC)', () => {
    const f = createFormatters('fr', 'Africa/Casablanca')
    expect(f.time('2026-02-15T01:59:00Z')).toBe('02:59')
    expect(f.time('2026-02-15T02:00:00Z')).toBe('02:00')
  })

  test('Africa/Casablanca returns to UTC+1 after Ramadan 2026 (2026-03-22 02:00 UTC)', () => {
    const f = createFormatters('fr', 'Africa/Casablanca')
    expect(f.time('2026-03-22T01:59:00Z')).toBe('01:59')
    expect(f.time('2026-03-22T02:00:00Z')).toBe('03:00')
  })

  test('a class at 08:00 local keeps its wall-clock time on both sides of the change', () => {
    const f = createFormatters('fr', 'Africa/Casablanca')
    expect(f.time('2026-02-14T07:00:00Z')).toBe('08:00') // UTC+1
    expect(f.time('2026-02-16T08:00:00Z')).toBe('08:00') // UTC+0
  })

  test('relative days are counted on the org calendar across a 23-hour day', () => {
    const f = createFormatters('fr', 'Europe/Paris')
    // Paris 2026-03-29 is 23 hours long: 23:30 on the 28th to 00:30 on the 30th is exactly 24 h
    // later, but two calendar days, not "demain".
    expect(f.relative('2026-03-29T22:30:00Z', '2026-03-28T22:30:00Z')).toBe('après-demain')
    expect(f.relative('2026-03-31T10:00:00Z', '2026-03-28T11:00:00Z')).toBe('dans 3 jours')
  })
})

describe('invalid input renders the placeholder instead of throwing', () => {
  const f = createFormatters('fr', 'Africa/Casablanca')
  const bad: [string, unknown][] = [
    ['garbage', 'not a date'],
    ['empty string', ''],
    ['undefined', undefined],
    ['null', null],
    ['NaN', NaN],
    ['Infinity', Infinity],
    ['Invalid Date', new Date('x')],
    ['out of range', 1e20],
    ['impossible calendar date', '2026-02-30'],
  ]

  test.each(bad)('%s', (_name, value) => {
    const v = value as string
    expect(f.date(v)).toBe(PLACEHOLDER)
    expect(f.date(v, 'long')).toBe(PLACEHOLDER)
    expect(f.time(v)).toBe(PLACEHOLDER)
    expect(f.dateTime(v)).toBe(PLACEHOLDER)
    expect(f.relative(v, '2026-10-30T13:05:00Z')).toBe(PLACEHOLDER)
  })

  // (an undefined `now` means "now", like leaving it out)
  test.each(bad.filter(([name]) => name !== 'undefined'))('relative with an invalid now: %s', (_name, value) => {
    expect(f.relative('2026-10-30T13:05:00Z', value as string)).toBe(PLACEHOLDER)
  })

  test('the Arabic formatters too', () => {
    const ar = createFormatters('ar', 'Africa/Casablanca')
    expect(ar.date(null as unknown as string)).toBe(PLACEHOLDER)
    expect(ar.relative('x')).toBe(PLACEHOLDER)
  })
})

describe('bare calendar dates (no time, no zone)', () => {
  test.each(['America/New_York', 'Pacific/Kiritimati', 'Africa/Casablanca', 'UTC'])('render as that date in %s', (zone) => {
    const f = createFormatters('fr', zone)
    expect(f.date('2026-10-30', 'long')).toBe('30 octobre 2026')
    expect(f.date('2026-10-30', 'short')).toBe('30/10/2026')
    expect(f.dateTime('2026-10-30')).toBe('30 oct. 2026')
  })

  test('have no time of day', () => {
    expect(createFormatters('fr', DEFAULT_TIME_ZONE).time('2026-10-30')).toBe(PLACEHOLDER)
  })

  test('relative counts calendar days against the org-zone today', () => {
    const f = createFormatters('fr', 'America/New_York')
    // 2026-10-30 03:00 UTC is still 29 Oct 23:00 in New York.
    const now = '2026-10-30T03:00:00Z'
    expect(f.relative('2026-10-29', now)).toBe('aujourd’hui')
    expect(f.relative('2026-10-30', now)).toBe('demain')
    expect(f.relative('2026-10-28', now)).toBe('hier')
    expect(f.relative('2026-12-25', now)).toBe('25 déc. 2026')
  })

  test('an instant with an offset is still an instant', () => {
    // 23:30 UTC on the 30th is the 31st in Kolkata.
    expect(createFormatters('fr', 'Asia/Kolkata').date('2026-10-30T23:30:00Z', 'long')).toBe('31 octobre 2026')
  })
})

describe('French', () => {
  const f = createFormatters('fr', 'Europe/Paris')
  const instant = '2026-10-30T13:05:00Z' // 14:05 in Paris (CET, UTC+1)

  test('dates and times', () => {
    expect(f.date(instant, 'short')).toBe('30/10/2026')
    expect(f.date(instant)).toBe('30 oct. 2026')
    expect(f.date(instant, 'long')).toBe('30 octobre 2026')
    expect(f.time(instant)).toBe('14:05')
    expect(f.dateTime(instant)).toMatch(/^30 oct\. 2026,? (à )?14:05$/)
  })

  test('accepts Date, epoch milliseconds and ISO strings alike', () => {
    const ms = Date.parse(instant)
    expect(f.time(new Date(ms))).toBe('14:05')
    expect(f.time(ms)).toBe('14:05')
    expect(f.time(instant)).toBe('14:05')
  })

  test('numbers', () => {
    expect(f.number(1234567.5)).toMatch(/^1\s234\s567,5$/)
    expect(f.decimal(14.5, 2)).toBe('14,50')
    expect(f.decimal(0.005, 2)).toBe('0,01')
    expect(f.percent(0.875, 1)).toMatch(/^87,5\s%$/)
  })

  test('relative times', () => {
    const now = '2026-10-30T13:05:00Z'
    expect(f.relative(now, now)).toBe('maintenant')
    expect(f.relative('2026-10-30T12:55:00Z', now)).toBe('il y a 10 minutes')
    expect(f.relative('2026-10-30T16:05:00Z', now)).toBe('dans 3 heures')
    expect(f.relative('2026-10-29T13:05:00Z', now)).toBe('hier')
    expect(f.relative('2026-10-31T13:05:00Z', now)).toBe('demain')
    expect(f.relative('2026-11-02T13:05:00Z', now)).toBe('dans 3 jours')
    expect(f.relative('2026-12-25T13:05:00Z', now)).toBe('25 déc. 2026')
  })

  test('days follow the org calendar, not 24-hour blocks', () => {
    // Paris is UTC+1 after 25 Oct: 21:00 on the 28th to 03:00 on the 30th is 30 hours but two calendar days.
    expect(f.relative('2026-10-28T20:00:00Z', '2026-10-30T02:00:00Z')).toBe('avant-hier')
    // 24 hours earlier is one calendar day (00:30 on the 29th and on the 30th).
    expect(f.relative('2026-10-28T23:30:00Z', '2026-10-29T23:30:00Z')).toBe('hier')
  })
})

describe('Arabic', () => {
  const f = createFormatters('ar', 'Europe/Paris')
  const instant = '2026-10-30T13:05:00Z' // 14:05 in Paris

  test('Gregorian dates with Moroccan month names and Latin digits', () => {
    expect(f.date(instant, 'long')).toBe('30 أكتوبر 2026')
    expect(f.time(instant)).toBe('14:05')
    expect(f.dateTime(instant, 'long')).toContain('14:05')
  })

  test('numbers use Latin digits', () => {
    expect(f.decimal(14.5, 2)).toBe('14,50')
    for (const s of [f.date(instant, 'short'), f.dateTime(instant), f.number(1234567.891), f.percent(0.5), f.relative(instant, instant)]) {
      expect(s).not.toMatch(ARABIC_INDIC_DIGITS)
    }
    expect(f.relative('2026-10-30T16:05:00Z', instant)).toBe('خلال 3 ساعات')
    expect(f.relative('2026-10-29T13:05:00Z', instant)).toBe('أمس')
  })
})

describe('time zone provider and useFormat', () => {
  const wrapper = (tz?: string) =>
    function Wrapper({ children }: { children: ReactNode }) {
      return (
        <I18nProvider initialLocale="fr">
          <TimeZoneProvider timeZone={tz}>{children}</TimeZoneProvider>
        </I18nProvider>
      )
    }

  test('outside any provider (signed-out pages): Africa/Casablanca', () => {
    const { result } = renderHook(() => useFormat(), {
      wrapper: ({ children }: { children: ReactNode }) => <I18nProvider initialLocale="fr">{children}</I18nProvider>,
    })
    expect(result.current.timeZone).toBe('Africa/Casablanca')
    expect(result.current.time('2026-02-15T02:00:00Z')).toBe('02:00')
  })

  test('a provider with no zone yet (M7-T09): no zone, instants wait, never the default', () => {
    const { result } = renderHook(() => useFormat(), { wrapper: wrapper() })
    expect(result.current.timeZone).toBeNull()
    expect(result.current.time('2026-02-15T02:00:00Z')).toBe(PLACEHOLDER)
  })

  test('an org zone from the provider is used', () => {
    const { result } = renderHook(() => useFormat(), { wrapper: wrapper('Asia/Tokyo') })
    expect(result.current.time('2026-10-30T13:05:00Z')).toBe('22:05')
  })

  test('an unknown zone is no zone: no fallback to the default', () => {
    const { result } = renderHook(() => useTimeZone(), { wrapper: wrapper('Mars/Olympus') })
    expect(result.current).toBeNull()
    expect(isValidTimeZone('Mars/Olympus')).toBe(false)
    expect(isValidTimeZone('Europe/Paris')).toBe(true)
  })

  test('formatters follow the locale switch', () => {
    function Time() {
      const f = useFormat()
      return <span data-testid="time">{f.date('2026-10-30T13:05:00Z', 'long')}</span>
    }
    render(
      <I18nProvider initialLocale="fr">
        <Time />
        <LanguageToggle testId="demo-language" labels={{ group: 'Langue', fr: 'Français', ar: 'العربية' }} />
      </I18nProvider>,
    )
    expect(screen.getByTestId('time')).toHaveTextContent('30 octobre 2026')
    fireEvent.click(screen.getByTestId('demo-language-ar'))
    expect(screen.getByTestId('time')).toHaveTextContent('30 أكتوبر 2026')
  })
})

test('dayMonth: day and month only, in both languages (never a cut short date)', () => {
  const at = '2026-11-15T09:00:00Z'
  expect(createFormatters('fr', DEFAULT_TIME_ZONE).dayMonth(at)).toBe('15/11')
  const ar = createFormatters('ar', DEFAULT_TIME_ZONE).dayMonth(at)
  expect(ar.replace(/[^\d/]/g, '')).toBe('15/11')
})
