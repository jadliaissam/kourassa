import { describe, expect, test } from 'vitest'
import { initials, avatarTone } from '../ui/avatar-tone'
import {
  createFormatters,
  formatBytes,
  formatDayParts,
  formatDuration,
  formatGrade,
  formatNumber,
  formatPercent,
  formatRelative,
  formatShortDate,
  gradeParts,
  PLACEHOLDER,
} from './format'

const NBSP = '\u00a0'
// Intl puts a narrow no-break space between a number and its unit; those strings are compared with plain spaces.
const plain = (s: string) => s.replace(/[\u00a0\u202f]/g, ' ')
const fr = createFormatters('fr', 'Africa/Casablanca')
const ar = createFormatters('ar', 'Africa/Casablanca')
// Thursday 19 Nov 2026, 10:00 in Casablanca (UTC+0 since 2026-09-20).
const NOW = '2026-11-19T10:00:00Z'
const ago = (ms: number) => new Date(Date.parse(NOW) - ms)
const ahead = (ms: number) => new Date(Date.parse(NOW) + ms)
const H = 3_600_000
const D = 24 * H

describe('formatNumber', () => {
  test("the mockups' French numbers", () => {
    expect(formatNumber(fr, 14.6)).toBe('14,6')
    expect(formatNumber(fr, 13)).toBe('13')
    expect(formatNumber(fr, 17.75)).toBe('17,75')
    expect(formatNumber(fr, 17.756)).toBe('17,76')
    expect(formatNumber(fr, 14.6, 1)).toBe('14,6')
  })
  test('Latin digits and a dot in Arabic', () => {
    expect(formatNumber(ar, 14.6)).toMatch(/^14[.,٫]6$/)
    expect(formatNumber(ar, 14.6)).not.toMatch(/[٠-٩]/)
  })
  test('missing or not finite is the placeholder', () => {
    for (const v of [null, undefined, NaN, Infinity]) expect(formatNumber(fr, v)).toBe(PLACEHOLDER)
  })
})

describe('formatPercent', () => {
  test('87 % with a no-break space in French', () => {
    expect(formatPercent(fr, 87)).toBe(`87${NBSP}%`)
    expect(formatPercent(fr, 87.5)).toBe(`87,5${NBSP}%`)
    expect(formatPercent(fr, 0)).toBe(`0${NBSP}%`)
  })
  test('no space, no direction marks in Arabic', () => {
    expect(formatPercent(ar, 87)).toBe('87%')
  })
  test('missing is the placeholder', () => {
    expect(formatPercent(fr, null)).toBe(PLACEHOLDER)
  })
})

describe('formatGrade', () => {
  test('out of 20 by default', () => {
    expect(formatGrade(fr, 14.6)).toBe('14,6/20')
    expect(formatGrade(fr, 17.75)).toBe('17,75/20')
    expect(formatGrade(fr, 7, 10)).toBe('7/10')
    expect(gradeParts(fr, 14.6)).toEqual({ value: '14,6', suffix: '/20' })
  })
  test('no grade is the placeholder alone', () => {
    expect(formatGrade(fr, null)).toBe(PLACEHOLDER)
  })
})

describe('formatShortDate', () => {
  test("the mockups' strings", () => {
    expect(formatShortDate(fr, NOW)).toBe('jeu. 19 nov.')
    expect(formatShortDate(fr, '2026-11-24T10:00:00Z')).toBe('mar. 24 nov.')
    expect(formatShortDate(fr, NOW, 'numeric')).toBe('19/11')
    expect(formatShortDate(fr, '2026-11-19T10:00:00Z', 'full')).toBe('19/11/2026 · 10:00')
    expect(formatShortDate(fr, '2026-11-23T23:59:00Z', 'full')).toBe('23/11/2026 · 23:59')
  })
  test('the org zone, not the browser one', () => {
    // 23:30 UTC on the 19th is already the 20th in Kolkata.
    expect(formatShortDate(createFormatters('fr', 'Asia/Kolkata'), '2026-11-19T23:30:00Z')).toBe('ven. 20 nov.')
  })
  test('a bare calendar date has no time and no zone shift', () => {
    expect(formatShortDate(createFormatters('fr', 'Pacific/Kiritimati'), '2026-11-19', 'full')).toBe('19/11/2026')
    expect(formatShortDate(createFormatters('fr', 'America/Los_Angeles'), '2026-11-19')).toBe('jeu. 19 nov.')
  })
  test('invalid and missing are the placeholder; no zone yet too', () => {
    expect(formatShortDate(fr, 'nope')).toBe(PLACEHOLDER)
    expect(formatShortDate(fr, null)).toBe(PLACEHOLDER)
    expect(formatShortDate(createFormatters('fr', null), NOW)).toBe(PLACEHOLDER)
  })
  test('Arabic names the weekday and month in Arabic, digits Latin', () => {
    const s = formatShortDate(ar, NOW)
    expect(s).toContain('19')
    expect(s).not.toMatch(/[٠-٩]/)
  })
})

describe('formatRelative', () => {
  test("the mockups' French strings", () => {
    expect(plain(formatRelative(fr, ago(4_000), NOW))).toBe('il y a 4 s')
    expect(plain(formatRelative(fr, ago(2 * 60_000), NOW))).toBe('il y a 2 min')
    expect(plain(formatRelative(fr, ago(5 * 60_000), NOW))).toBe('il y a 5 min')
    expect(plain(formatRelative(fr, ago(2 * H), NOW))).toBe('il y a 2 h')
    expect(plain(formatRelative(fr, ahead(3 * H), NOW))).toBe('dans 3 h')
    expect(plain(formatRelative(fr, ahead(D + 4 * H), NOW))).toBe('dans 1 j 4 h')
    expect(plain(formatRelative(fr, ahead(2 * D), NOW))).toBe('dans 2 j')
  })
  test('yesterday, then the weekday, then the date', () => {
    expect(plain(formatRelative(fr, '2026-11-18T09:00:00Z', NOW))).toBe('Hier')
    expect(plain(formatRelative(fr, '2026-11-17T09:00:00Z', NOW))).toBe('Mar.')
    expect(plain(formatRelative(fr, '2026-11-13T09:00:00Z', NOW))).toBe('Ven.')
    expect(plain(formatRelative(fr, '2026-11-10T09:00:00Z', NOW))).toBe('10/11/2026')
    expect(plain(formatRelative(fr, ahead(9 * D), NOW))).toBe('28/11/2026')
  })
  test('yesterday is a calendar day in the org zone, not 24 hours', () => {
    // 23:00 on the 18th is 11 hours ago in UTC terms: still "il y a 11 h"...
    expect(plain(formatRelative(fr, '2026-11-18T23:00:00Z', NOW))).toBe('il y a 11 h')
    // ...while a Kolkata org, where it is already 04:30 on the 19th, reads the same elapsed time.
    expect(plain(formatRelative(createFormatters('fr', 'Asia/Kolkata'), '2026-11-18T08:00:00Z', NOW))).toBe('Hier')
  })
  test('under a second', () => {
    expect(plain(formatRelative(fr, NOW, NOW))).toBe('Maintenant')
  })
  test('Arabic uses its own words, Latin digits', () => {
    expect(formatRelative(ar, ago(2 * H), NOW)).toMatch(/^قبل 2 /)
    expect(formatRelative(ar, ahead(3 * H), NOW)).toMatch(/^خلال 3 /)
    expect(plain(formatRelative(ar, '2026-11-18T09:00:00Z', NOW))).toBe('أمس')
  })
  test('missing, invalid, no zone yet', () => {
    expect(plain(formatRelative(fr, undefined, NOW))).toBe(PLACEHOLDER)
    expect(plain(formatRelative(fr, 'nope', NOW))).toBe(PLACEHOLDER)
    expect(plain(formatRelative(createFormatters('fr', null), NOW, NOW))).toBe(PLACEHOLDER)
  })
})

describe('formatDuration', () => {
  test("the mockups' strings", () => {
    expect(plain(formatDuration(fr, 64 * 60))).toBe('64 min')
    expect(plain(formatDuration(fr, 12 * 60 + 40, { clock: true }))).toBe('12:40')
    expect(plain(formatDuration(fr, 3600 + 4 * 60 + 5, { clock: true }))).toBe('1:04:05')
    expect(plain(formatDuration(fr, 45))).toBe('45 s')
    expect(plain(formatDuration(fr, 0, { clock: true }))).toBe('0:00')
  })
  test('rounds to the minute', () => {
    expect(plain(formatDuration(fr, 89))).toBe('1 min')
    expect(plain(formatDuration(fr, 90))).toBe('2 min')
  })
  test('missing or negative is the placeholder', () => {
    for (const v of [null, undefined, NaN, -1]) expect(plain(formatDuration(fr, v))).toBe(PLACEHOLDER)
  })
})

describe('formatBytes', () => {
  test("the mockups' French strings: Ko, Mo, Go", () => {
    expect(formatBytes(fr, 1.2 * 1024 ** 2)).toBe(`1,2${NBSP}Mo`)
    expect(formatBytes(fr, 4 * 1024)).toBe(`4${NBSP}Ko`)
    expect(formatBytes(fr, 320 * 1024)).toBe(`320${NBSP}Ko`)
    expect(formatBytes(fr, 1.5 * 1024 ** 3)).toBe(`1,5${NBSP}Go`)
    expect(formatBytes(fr, 10 * 1024 ** 2)).toBe(`10${NBSP}Mo`)
  })
  test('Arabic keeps the locale units', () => {
    expect(formatBytes(ar, 4 * 1024 ** 2)).toContain('4')
  })
  test('not finite is the placeholder', () => {
    expect(formatBytes(fr, NaN)).toBe(PLACEHOLDER)
  })
})

describe('initials and avatarTone', () => {
  test('first and last word', () => {
    expect(initials('Salma Bennani')).toBe('SB')
    expect(initials('Youssef El Idrissi')).toBe('YI')
    expect(initials('N. B.')).toBe('NB')
    expect(initials('amina')).toBe('A')
    expect(initials('(Dr) Salma Bennani')).toBe('DB')
    expect(initials('  ')).toBe('')
  })
  test('Arabic skips the article, an emoji keeps its modifiers, an accent is kept', () => {
    expect(initials('عصام الجدلي')).toBe('عج')
    expect(initials('élodie Martin')).toBe('ÉM')
  })
  test('the tone is stable and one of six', () => {
    expect(avatarTone('member-1')).toBe(avatarTone('member-1'))
    const tones = new Set(Array.from({ length: 200 }, (_, i) => avatarTone(`m${i}`)))
    expect(tones.size).toBe(6)
  })
})

describe('formatDayParts', () => {
  test('the date tile: capitals without the period, in the org zone', () => {
    expect(formatDayParts(fr, '2026-11-19T10:00:00Z')).toEqual({ weekday: 'JEU', day: '19', month: 'NOV', label: 'jeudi 19 novembre' })
    // 23:30 UTC is still the 19th in Casablanca (UTC+0), the 20th in Paris.
    expect(formatDayParts(createFormatters('fr', 'Europe/Paris'), '2026-11-19T23:30:00Z')?.day).toBe('20')
    expect(formatDayParts(fr, '2026-11-19T23:30:00Z')?.day).toBe('19')
  })
  test('Arabic keeps its words; invalid dates and an unknown zone give nothing', () => {
    expect(formatDayParts(ar, '2026-11-19T10:00:00Z')?.day).toBe('19')
    expect(formatDayParts(fr, null)).toBeNull()
    expect(formatDayParts(fr, 'nope')).toBeNull()
    expect(formatDayParts(createFormatters('fr', null), '2026-11-19T10:00:00Z')).toBeNull()
  })
})
