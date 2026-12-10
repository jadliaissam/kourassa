import { describe, expect, test } from 'vitest'
import { ApiError } from '../api/client'
import type { FormQuestion, QuestionType, SurveyForm } from '../workspace/surveys-api'
import { blank, check, defaults, nowIn, payload, refused, shuffled, solvePow } from './survey-answers'
import { toDraft } from './survey-form'

const q = (key: string, type: QuestionType, extra: Partial<FormQuestion> = {}): FormQuestion => ({
  id: null, key, type, label: key, help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null, ...extra,
})
const opts = (...v: string[]) => v.map((value) => ({ id: null, value, label: value }))
const form = (...questions: FormQuestion[]) => toDraft({ pages: [{ id: null, title: '', description: '', logic: null, questions }] } satisfies SurveyForm)
const codes = (f: ReturnType<typeof form>, a: Record<string, unknown>, submit = true, now = null as ReturnType<typeof nowIn>) => check(f, a, submit, now).map((i) => `${i.key}:${i.item ? i.item + ':' : ''}${i.code}`)

describe('the checks mirror the server', () => {
  test('required only on a submit, blank is blank', () => {
    const f = form(q('a', 'short_text', { required: true }))
    expect(codes(f, {})).toEqual(['a:required'])
    expect(codes(f, { a: '   ' })).toEqual(['a:required'])
    expect(codes(f, {}, false)).toEqual([])
    expect(blank({ values: [] })).toBe(true)
  })

  test('text: length, single line, charset, pattern', () => {
    const f = form(q('t', 'short_text', { settings: { min_length: 3, max_length: 5, charset: 'letters', pattern: '[a-z]+' } }))
    expect(codes(f, { t: 'ab' })).toEqual(['t:too_short'])
    expect(codes(f, { t: 'abcdef' })).toEqual(['t:too_long'])
    expect(codes(f, { t: 'ab1' })).toEqual(['t:invalid_characters'])
    expect(codes(f, { t: 'ABC' })).toEqual(['t:pattern_mismatch'])
    expect(codes(f, { t: 'abc' })).toEqual([])
    expect(codes(form(q('t', 'short_text')), { t: 'a\nb' })).toEqual(['t:not_single_line'])
    expect(codes(form(q('t', 'long_text')), { t: 'a\nb' })).toEqual([])
  })

  test('numbers are exact: integer, decimals, bounds, step from the minimum', () => {
    const f = form(q('n', 'number', { settings: { min: 1, max: 10, step: 0.5, decimals: 1 } }))
    expect(codes(f, { n: 'x' })).toEqual(['n:not_a_number'])
    expect(codes(f, { n: '0.5' })).toEqual(['n:too_small'])
    expect(codes(f, { n: '11' })).toEqual(['n:too_large'])
    expect(codes(f, { n: '1.25' })).toEqual(['n:too_many_decimals'])
    expect(codes(f, { n: '1.5' })).toEqual([])
    expect(codes(form(q('n', 'number', { settings: { min: 1, step: 2 } })), { n: '4' })).toEqual(['n:step_mismatch'])
    expect(codes(form(q('n', 'number', { settings: { integer: true } })), { n: '1.2' })).toEqual(['n:not_an_integer'])
    expect(codes(form(q('n', 'number')), { n: '1234567890123456' })).toEqual(['n:out_of_range'])
    expect(codes(form(q('r', 'rating', { settings: { min: 1, max: 5 } })), { r: 6 })).toEqual(['r:out_of_range'])
    expect(codes(form(q('s', 'slider', { settings: { min: 0, max: 100, step: 10 } })), { s: 15 })).toEqual(['s:step_mismatch'])
  })

  test('email, url, phone, dates', () => {
    expect(codes(form(q('e', 'email')), { e: 'a@b' })).toEqual(['e:invalid_email'])
    expect(codes(form(q('e', 'email')), { e: 'a@b.ma' })).toEqual([])
    expect(codes(form(q('u', 'url')), { u: 'ftp://x.org' })).toEqual(['u:invalid_url'])
    expect(codes(form(q('u', 'url')), { u: 'https://x.org/p' })).toEqual([])
    expect(codes(form(q('p', 'phone')), { p: '12' })).toEqual(['p:invalid_phone'])
    expect(codes(form(q('p', 'phone')), { p: '+212 6 12 34 56 78' })).toEqual([])
    const d = form(q('d', 'date', { settings: { min: '2026-01-10', max: '2026-12-31', no_past: true } }))
    expect(codes(d, { d: '2026-02-30' })).toEqual(['d:invalid_date'])
    expect(codes(d, { d: '2026-01-01' })).toEqual(['d:too_early'])
    expect(codes(d, { d: '2027-01-01' })).toEqual(['d:too_late'])
    expect(codes(d, { d: '2026-06-01' }, true, { date: '2026-07-01', time: '10:00' })).toEqual(['d:in_the_past'])
    expect(codes(d, { d: '2026-06-01' }, true, null)).toEqual([])
    expect(codes(form(q('t', 'time')), { t: '25:00' })).toEqual(['t:invalid_time'])
    expect(codes(form(q('t', 'datetime')), { t: '2026-01-01T10:00' })).toEqual([])
  })

  test('choices: values, other, counts, exclusive; grids; ranking', () => {
    const single = form(q('c', 'single_choice', { options: opts('a', 'b'), settings: { allow_other: true } }))
    expect(codes(single, { c: 'z' })).toEqual(['c:invalid_choice'])
    expect(codes(single, { c: { other: ' ' } })).toEqual(['c:other_required'])
    expect(codes(single, { c: { other: 'x' } })).toEqual([])
    const multi = form(q('m', 'multiple_choice', { options: [...opts('a', 'b'), { id: null, value: 'none', label: 'none', exclusive: true }], settings: { min_count: 2, max_count: 2 } }))
    expect(codes(multi, { m: ['a'] })).toEqual(['m:too_few_choices'])
    expect(codes(multi, { m: ['a', 'b', 'none'] })).toEqual(['m:exclusive_conflict'])
    expect(codes(multi, { m: ['a', 'b'] })).toEqual([])
    const grid = form(q('g', 'likert', { required: true, options: opts('1', '2'), rows: opts('r1', 'r2') }))
    expect(codes(grid, { g: { r1: '1' } })).toEqual(['g:incomplete'])
    expect(codes(grid, { g: { r1: '9', r2: '1' } })).toEqual(['g:r1:invalid_choice'])
    expect(codes(grid, { g: { r1: '1', r2: '2' } })).toEqual([])
    const rank = form(q('k', 'ranking', { options: opts('a', 'b') }))
    expect(codes(rank, { k: ['a'] })).toEqual(['k:invalid_ranking'])
    expect(codes(rank, { k: ['b', 'a'] })).toEqual([])
  })

  test('a hidden question is neither required nor checked nor sent', () => {
    const f = toDraft({
      pages: [
        {
          id: null, title: '', description: '', logic: null,
          questions: [
            q('go', 'yes_no'),
            q('why', 'short_text', { required: true, logic: { action: 'show', when: { question: 'go', op: 'equals', value: true } } }),
          ],
        },
      ],
    })
    expect(codes(f, { go: false, why: 'x'.repeat(20000) })).toEqual([])
    expect(payload(f, { go: false, why: 'kept?' })).toEqual({ go: false })
    expect(codes(f, { go: true })).toEqual(['why:required'])
  })
})

describe('the body sent', () => {
  test('numbers become numbers, blanks and statements are dropped, defaults seed the form', () => {
    const f = form(q('n', 'number'), q('s', 'statement'), q('t', 'short_text'), q('y', 'yes_no', { default_value: 'yes' }), q('l', 'likert', { options: opts('1'), rows: opts('r1', 'r2') }))
    expect(defaults(f)).toEqual({ y: true })
    expect(payload(f, { n: '1,5', t: ' ', y: true, l: { r1: '1', r2: '' } })).toEqual({ n: 1.5, y: true, l: { r1: '1' } })
  })

  test('refusals of the server are read from the body', () => {
    const err = new ApiError(400, 'invalid_answers', 'x', undefined, { error: { fields: [{ key: 'a', code: 'required' }] } })
    expect(refused(err)).toEqual([{ key: 'a', code: 'required' }])
    expect(refused(new ApiError(409, 'already_answered', 'x'))).toBeNull()
  })
})

describe('helpers', () => {
  test('the zone gives the wall clock; the shuffle keeps every item', () => {
    expect(nowIn('Africa/Casablanca', new Date('2026-12-01T10:30:00Z'))).toEqual({ date: '2026-12-01', time: '11:30' })
    expect(nowIn(undefined)).toBeNull()
    expect(shuffled([1, 2, 3, 4, 5], 0.3).sort()).toEqual([1, 2, 3, 4, 5])
    expect(shuffled([1, 2, 3, 4, 5], 0.3)).toEqual(shuffled([1, 2, 3, 4, 5], 0.3))
  })

  test('the proof-of-work finds a nonce whose hash has the leading zero bits', async () => {
    const nonce = await solvePow('token.sig', 8)
    const h = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(`token.sig:${nonce}`)))
    expect(h[0]).toBe(0)
    expect(await solvePow('x', 0)).toBe('')
  })
})
