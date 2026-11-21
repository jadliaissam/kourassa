import { describe, expect, it } from 'vitest'
import { countText, findMatches, highlightParts, partialSince, partsOf, periodRange, zonedToday } from './discussion-search'

describe('partsOf / highlightParts', () => {
  it('cuts at the spans, in UTF-16 units, around an emoji', () => {
    const text = 'Un 😀 tri fusion ici'
    const start = text.indexOf('tri')
    expect(partsOf(text, [{ start, end: start + 10 }])).toEqual([
      { text: 'Un 😀 ', mark: false },
      { text: 'tri fusion', mark: true },
      { text: ' ici', mark: false },
    ])
  })
  it('keeps Arabic text and its marks whole', () => {
    const text = 'شرح الخَوارزمية الآن'
    const start = text.indexOf('الخَوارزمية')
    const parts = highlightParts({ text, cut_start: false, cut_end: false, matches: [{ start, end: start + 'الخَوارزمية'.length }] })
    expect(parts.filter((p) => p.mark).map((p) => p.text)).toEqual(['الخَوارزمية'])
    expect(parts.map((p) => p.text).join('')).toBe(text)
  })
  it('clamps, sorts and merges bad or overlapping spans', () => {
    expect(partsOf('abcdef', [{ start: 4, end: 99 }, { start: 1, end: 3 }, { start: 2, end: 5 }, { start: 7, end: 9 }, { start: 3, end: 3 }])).toEqual([
      { text: 'a', mark: false },
      { text: 'bc', mark: true },
      { text: 'de', mark: true },
      { text: 'f', mark: true },
    ])
    expect(partsOf('abc', [])).toEqual([{ text: 'abc', mark: false }])
    expect(partsOf('', [{ start: 0, end: 2 }])).toEqual([])
  })
})

describe('findMatches', () => {
  it('ignores case and accents and returns original offsets', () => {
    expect(findMatches('Où est le Théâtre ? le THEATRE', 'theatre')).toEqual([
      { start: 10, end: 17 },
      { start: 23, end: 30 },
    ])
  })
  it('matches Arabic ignoring diacritics, and takes the marks after the match', () => {
    const text = 'الخَوارِزمية'
    const m = findMatches(text, 'الخوارزم')
    expect(m).toHaveLength(1)
    expect(m[0]!.start).toBe(0)
    // The trailing mark (none here) never splits a letter from its mark.
    expect(findMatches('كَتَبَ', 'كتب')).toEqual([{ start: 0, end: 'كَتَبَ'.length }])
  })
  it('folds like the server: ligatures, runs of white space, marks before case', () => {
    expect(findMatches('Mon cœur  bat', 'coeur')).toEqual([{ start: 4, end: 8 }])
    expect(findMatches('de l’Æther', 'aether')).toEqual([{ start: 5, end: 10 }])
    expect(findMatches('tri \n  fusion', 'tri fusion')).toEqual([{ start: 0, end: 13 }])
    expect(findMatches('Straße', 'strasse')).toEqual([{ start: 0, end: 6 }])
    expect(findMatches('ﬁnale', 'finale')).toEqual([{ start: 0, end: 5 }])
    expect(findMatches('مــرحبا', 'مرحبا')).toHaveLength(1)
  })
  it('finds nothing for a blank query', () => {
    expect(findMatches('abc', '  ')).toEqual([])
  })
})

describe('periodRange (the org time zone)', () => {
  const now = new Date('2026-11-20T23:30:00Z') // 21 Nov 00:30 in Paris (+01), still 20 Nov in UTC
  it('computes the days in the org zone, not the browser’s', () => {
    expect(zonedToday(now, 'Europe/Paris')).toBe('2026-11-21')
    expect(zonedToday(now, 'UTC')).toBe('2026-11-20')
    // Morocco is on UTC+0 from 20 Sep 2026 (whatever the engine's data says): the same day as UTC.
    expect(zonedToday(now, 'Africa/Casablanca')).toBe('2026-11-20')
    expect(zonedToday(new Date('2026-11-21T00:30:00Z'), 'Africa/Casablanca')).toBe(zonedToday(new Date('2026-11-21T00:30:00Z'), 'UTC'))
    expect(periodRange('today', 'Africa/Casablanca', now)).toEqual({ since: '2026-11-20T00:00:00.000Z' })
    expect(periodRange('today', 'Europe/Paris', now)).toEqual({ since: '2026-11-20T23:00:00.000Z' })
    expect(periodRange('week', 'Europe/Paris', now)).toEqual({ since: '2026-11-14T23:00:00.000Z' })
    expect(periodRange('month', 'UTC', now)).toEqual({ since: '2026-10-22T00:00:00.000Z' })
  })
  it('takes a custom range whole: since inclusive, until the next midnight', () => {
    expect(periodRange('custom', 'Europe/Paris', now, { from: '2026-11-05', to: '2026-11-06' })).toEqual({ since: '2026-11-04T23:00:00.000Z', until: '2026-11-06T23:00:00.000Z' })
    expect(periodRange('custom', 'UTC', now, { from: '', to: '2026-11-06' })).toEqual({ until: '2026-11-07T00:00:00.000Z' })
  })
  it('refuses an end before the start and a malformed day; all is no filter', () => {
    expect(periodRange('custom', 'UTC', now, { from: '2026-11-06', to: '2026-11-05' })).toBeUndefined()
    expect(periodRange('custom', 'UTC', now, { from: '06/11/2026', to: '' })).toBeUndefined()
    expect(periodRange('all', 'UTC', now)).toEqual({})
  })
})

describe('coverage and counts', () => {
  const ch = (partial: boolean, searched_from: string | null) => ({ id: 'c', kind: 'class' as const, matches: 1, partial, searched_from })
  it('tells where a partial search starts, null when complete', () => {
    expect(partialSince([ch(false, '2026-01-01T00:00:00Z')])).toBeNull()
    expect(partialSince([ch(true, '2026-09-01T00:00:00Z'), ch(true, '2026-10-01T00:00:00Z'), ch(false, null)])).toBe('2026-10-01T00:00:00Z')
    expect(partialSince([])).toBeNull()
  })
  it('writes 1000+ only for a capped list', () => {
    expect(countText(1000, true)).toBe('1000+')
    expect(countText(1000, false)).toBe('1000')
    expect(countText(7, true)).toBe('7')
  })
})
