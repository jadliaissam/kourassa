// The student's answers (SV-T04; docs/specs/surveys.md §3 and §4): the
// values the form holds while it is filled, the checks the web mirrors (the
// server stays the authority and its refusals are shown too), the body of a
// draft or a submit, the starting values, and the public form's proof-of-work.
import { isApiError } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import type { QuestionType } from '../workspace/surveys-api'
import { allQuestions, shown, type DForm, type DOption, type DQuestion } from './survey-form'

/** What the controls hold, by question key (numbers as typed; a grid as {row: column}). */
export type Answers = Record<string, unknown>

/** One refused answer: the question's key, a grid's row, and the server's code. */
export interface Issue {
  key: string
  item?: string
  code: string
}

const MAX_TEXT = 10000
const MAX_OTHER = 500

const types = (d: DForm): Record<string, QuestionType> => Object.fromEntries(allQuestions(d).map((q) => [q.key, q.type]))

/** The questions a student sees now (a hidden page or question is neither asked nor sent). */
export function visibleQuestions(d: DForm, answers: Answers): DQuestion[] {
  const ty = types(d)
  return d.pages.flatMap((p) => (shown(p.logic, answers, ty) ? p.questions.filter((q) => shown(q.logic, answers, ty)) : []))
}

const chars = (s: string) => [...s].length

/** The answer is blank: nothing typed, nothing picked. */
export function blank(v: unknown): boolean {
  if (v === undefined || v === null) return true
  if (typeof v === 'string') return v.trim() === ''
  if (Array.isArray(v)) return v.length === 0
  if (typeof v === 'object') {
    const o = v as Record<string, unknown>
    if ('values' in o) return (o.values as unknown[]).length === 0 && o.other === undefined
    return Object.keys(o).length === 0
  }
  return false
}

/** The values the form starts with: the questions' defaults. */
export function defaults(d: DForm): Answers {
  const out: Answers = {}
  for (const q of allQuestions(d)) {
    const v = q.default_value
    if (v === null || v === '' || q.type === 'statement') continue
    if (q.type === 'yes_no') out[q.key] = v === 'yes'
    else if (q.type === 'rating' || q.type === 'slider') out[q.key] = Number(v)
    else if (q.type === 'multiple_choice') out[q.key] = [v]
    else out[q.key] = v
  }
  return out
}

/** A saved answer (the server's JSON) as the controls hold it. */
export function fromServer(d: DForm, saved: Record<string, unknown> | undefined): Answers {
  const out: Answers = {}
  const byKey = new Map(allQuestions(d).map((q) => [q.key, q]))
  for (const [k, v] of Object.entries(saved ?? {})) {
    const q = byKey.get(k)
    if (!q) continue
    out[k] = v
  }
  return out
}

// ---- exact decimals (a number's rules are compared exactly) ----

interface Dec {
  n: bigint
  scale: number
}

const DECIMAL = /^-?\d+(\.\d+)?$/

function dec(s: string): Dec | null {
  if (!DECIMAL.test(s)) return null
  const [i = '', f = ''] = s.replace('-', '').split('.')
  const n = BigInt(i + f) * (s.startsWith('-') ? -1n : 1n)
  return { n, scale: f.length }
}

const align = (a: Dec, b: Dec): [bigint, bigint, number] => {
  const sc = Math.max(a.scale, b.scale)
  return [a.n * 10n ** BigInt(sc - a.scale), b.n * 10n ** BigInt(sc - b.scale), sc]
}
const cmp = (a: Dec, b: Dec) => {
  const [x, y] = align(a, b)
  return x < y ? -1 : x > y ? 1 : 0
}

const setting = (v: unknown): Dec | null => (typeof v === 'number' || typeof v === 'string' ? dec(String(v)) : null)

/** The value typed in a number control, as the string the server reads ("" when blank). */
const literal = (v: unknown) => (typeof v === 'number' ? String(v) : typeof v === 'string' ? v.trim().replace(',', '.') : '')

// ---- the checks ----

const LETTERS = /^[\p{L}\p{M} '’-]*$/u
const ALNUM = /^[\p{L}\p{M}\p{Nd} '’-]*$/u
// eslint-disable-next-line no-misleading-character-class
const EMOJI = /[\p{So}\p{Cs}\u{1F000}-\u{1FAFF}\u2600-\u27BF\u200D\uFE00-\uFE0F\u{E0020}-\u{E007F}]/u
// eslint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u0008\u000b-\u001f\u007f\ufffd]/
const PHONE = /^\+?[0-9 ().-]{6,29}$/
const EMAIL = /^[^\s@<>()[\],;:"\\]+@[^\s@<>()[\],;:"\\]+\.[^\s@<>()[\],;:"\\]+$/

const LAYOUT: Partial<Record<QuestionType, RegExp>> = {
  date: /^\d{4}-\d{2}-\d{2}$/,
  time: /^\d{2}:\d{2}$/,
  datetime: /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/,
}

function validDate(type: 'date' | 'time' | 'datetime', t: string): boolean {
  if (!LAYOUT[type]!.test(t)) return false
  const [d, h] = type === 'time' ? [undefined, t] : [t.slice(0, 10), t.slice(11)]
  if (d) {
    const [y, m, day] = d.split('-').map(Number) as [number, number, number]
    const x = new Date(Date.UTC(y, m - 1, day))
    if (x.getUTCFullYear() !== y || x.getUTCMonth() !== m - 1 || x.getUTCDate() !== day || y < 1900 || y > 2200) return false
  }
  if (h) {
    const [hh, mm] = h.split(':').map(Number) as [number, number]
    if (hh > 23 || mm > 59) return false
  }
  return true
}

/** Now, in the survey's zone, as `YYYY-MM-DD` and `HH:MM` (null: the zone is unknown, the server decides). */
export function nowIn(timeZone: string | undefined, at: Date = new Date()): { date: string; time: string } | null {
  if (!timeZone) return null
  try {
    const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).formatToParts(at).map((x) => [x.type, x.value]))
    return { date: `${p.year}-${p.month}-${p.day}`, time: `${p.hour}:${p.minute}` }
  } catch {
    return null
  }
}

function checkText(q: DQuestion, v: unknown): string {
  if (typeof v !== 'string') return 'not_a_string'
  let t = v.replace(/\r\n/g, '\n')
  if (q.settings.trim !== false) t = t.trim()
  if (t === '') return ''
  const n = chars(t)
  const s = q.settings
  const max = typeof s.max_length === 'number' ? s.max_length : undefined
  if (n > MAX_TEXT || (max !== undefined && n > max)) return 'too_long'
  if (typeof s.min_length === 'number' && n < s.min_length) return 'too_short'
  if (q.type === 'short_text' && /[\n\t]/.test(t)) return 'not_single_line'
  if (CONTROL.test(t.replace(/[\n\t]/g, ''))) return 'invalid_characters'
  if (s.charset === 'letters' && !LETTERS.test(t)) return 'invalid_characters'
  if (s.charset === 'alphanumeric' && !ALNUM.test(t)) return 'invalid_characters'
  if (s.charset === 'digits' && !/^[0-9]*$/.test(t)) return 'invalid_characters'
  if (s.charset === 'no_emoji' && EMOJI.test(t)) return 'invalid_characters'
  if (typeof s.pattern === 'string' && s.pattern) {
    try {
      if (!new RegExp(`^(?:${s.pattern})$`, 'u').test(t)) return 'pattern_mismatch'
    } catch {
      // The server's engine differs: it decides.
    }
  }
  return ''
}

function checkNumber(q: DQuestion, v: unknown): string {
  const lit = literal(v)
  const x = dec(lit)
  if (!x) return /^-?\d+([.,]\d+)?[eE]/.test(lit) ? 'out_of_range' : 'not_a_number'
  if (lit.replace('-', '').split('.')[0]!.length > 15) return 'out_of_range'
  const s = q.settings
  const frac = (lit.split('.')[1] ?? '').replace(/0+$/, '').length
  if ((s.integer === true || q.type === 'rating') && frac > 0) return 'not_an_integer'
  if (typeof s.decimals === 'number' && frac > s.decimals) return 'too_many_decimals'
  const min = q.type === 'rating' ? (dec(String(s.min ?? 1)) as Dec) : setting(s.min)
  const max = q.type === 'rating' ? (dec(String(s.max ?? 5)) as Dec) : setting(s.max)
  if (q.type === 'rating') {
    if (cmp(x, min!) < 0 || cmp(x, max!) > 0) return 'out_of_range'
  } else {
    if (min && cmp(x, min) < 0) return 'too_small'
    if (max && cmp(x, max) > 0) return 'too_large'
  }
  const step = setting(q.type === 'slider' ? (s.step ?? 1) : s.step)
  if (step && step.n > 0n) {
    const base = min ?? { n: 0n, scale: 0 }
    const [a, b, sc] = align(x, base)
    const [d, st] = align({ n: a - b, scale: sc }, step)
    if (d % st !== 0n) return 'step_mismatch'
  }
  return ''
}

function checkOther(t: string): string {
  const s = t.trim()
  if (chars(s) > MAX_OTHER) return 'too_long'
  if (CONTROL.test(s) || /[\n\t]/.test(s)) return 'invalid_characters'
  return s === '' ? 'other_required' : ''
}

const has = (opts: DOption[], v: unknown) => typeof v === 'string' && opts.some((o) => o.value === v)

/** The code the server would answer to this one non-blank answer ('' when valid). */
function checkOne(q: DQuestion, v: unknown, now: ReturnType<typeof nowIn>, submit: boolean): Issue[] {
  const fail = (code: string, item?: string): Issue[] => [{ key: q.key, code, item }]
  const s = q.settings
  switch (q.type) {
    case 'short_text':
    case 'long_text': {
      const c = checkText(q, v)
      return c ? fail(c) : []
    }
    case 'email': {
      const t = typeof v === 'string' ? v.trim() : ''
      return t.length > 254 || !EMAIL.test(t) ? fail('invalid_email') : []
    }
    case 'url': {
      const t = typeof v === 'string' ? v.trim() : ''
      try {
        const u = new URL(t)
        // eslint-disable-next-line no-control-regex
        if (t.length > 2048 || (u.protocol !== 'http:' && u.protocol !== 'https:') || u.host === '' || /[\s\u0000-\u001f\u007f]/.test(t)) return fail('invalid_url')
      } catch {
        return fail('invalid_url')
      }
      return []
    }
    case 'phone': {
      const t = typeof v === 'string' ? v.trim() : ''
      const digits = t.replace(/\D/g, '').length
      return !PHONE.test(t) || digits < 6 || digits > 15 ? fail('invalid_phone') : []
    }
    case 'number':
    case 'slider':
    case 'rating': {
      const c = checkNumber(q, v)
      return c ? fail(c) : []
    }
    case 'date':
    case 'time':
    case 'datetime': {
      const t = typeof v === 'string' ? v : ''
      if (!validDate(q.type, t)) return fail(`invalid_${q.type}`)
      if (typeof s.min === 'string' && s.min && t < s.min) return fail('too_early')
      if (typeof s.max === 'string' && s.max && t > s.max) return fail('too_late')
      if (now && (s.no_past === true || s.no_future === true)) {
        const ref = q.type === 'date' ? now.date : q.type === 'time' ? now.time : `${now.date}T${now.time}`
        if (s.no_past === true && t < ref) return fail('in_the_past')
        if (s.no_future === true && t > ref) return fail('in_the_future')
      }
      return []
    }
    case 'yes_no':
      return typeof v === 'boolean' ? [] : fail('not_a_boolean')
    case 'single_choice': {
      if (typeof v === 'string') return has(q.options, v) ? [] : fail('invalid_choice')
      const o = (v as { other?: unknown } | null)?.other
      if (s.allow_other !== true || typeof o !== 'string') return fail('invalid_choice')
      const c = checkOther(o)
      return c ? fail(c) : []
    }
    case 'multiple_choice': {
      let vals: unknown[]
      let other: string | undefined
      if (Array.isArray(v)) vals = v
      else if (v && typeof v === 'object' && s.allow_other === true) {
        vals = ((v as { values?: unknown[] }).values ?? []) as unknown[]
        other = (v as { other?: string }).other
      } else return fail('invalid_choice')
      if (new Set(vals).size !== vals.length || vals.some((x) => !has(q.options, x))) return fail('invalid_choice')
      if (other !== undefined) {
        const c = checkOther(other)
        if (c) return fail(c)
      }
      const n = vals.length + (other !== undefined ? 1 : 0)
      if (n === 0) return []
      if (n > 1 && vals.some((x) => q.options.find((o) => o.value === x)?.exclusive)) return fail('exclusive_conflict')
      if (typeof s.min_count === 'number' && n < s.min_count) return fail('too_few_choices')
      if (typeof s.max_count === 'number' && n > s.max_count) return fail('too_many_choices')
      return []
    }
    case 'likert': {
      const m = (v ?? {}) as Record<string, string>
      const out: Issue[] = []
      let given = 0
      for (const r of q.rows) {
        const c = m[r.value]
        if (!c) continue
        given++
        if (!has(q.options, c)) out.push({ key: q.key, item: r.value, code: 'invalid_choice' })
      }
      if (out.length > 0) return out
      return submit && q.required && given > 0 && given < q.rows.length ? fail('incomplete') : []
    }
    case 'ranking': {
      const vs = Array.isArray(v) ? v : []
      return vs.length !== q.options.length || new Set(vs).size !== vs.length || vs.some((x) => !has(q.options, x)) ? fail('invalid_ranking') : []
    }
  }
  return []
}

/**
 * The refusals the server would give: `submit` also asks for the required
 * questions; a draft checks only what is given. Hidden questions are skipped.
 * `now` is the survey's wall clock (for a date in the past or the future).
 */
export function check(d: DForm, answers: Answers, submit: boolean, now: ReturnType<typeof nowIn> = null): Issue[] {
  const out: Issue[] = []
  for (const q of visibleQuestions(d, answers)) {
    if (q.type === 'statement') continue
    const v = answers[q.key]
    if (blank(v)) {
      if (submit && q.required) out.push({ key: q.key, code: 'required' })
      continue
    }
    const issues = checkOne(q, v, now, submit)
    out.push(...issues)
  }
  return out
}

/** The body of a draft or a submit: the shown, non-blank answers, numbers as numbers. */
export function payload(d: DForm, answers: Answers): Answers {
  const out: Answers = {}
  for (const q of visibleQuestions(d, answers)) {
    const v = answers[q.key]
    if (q.type === 'statement' || blank(v)) continue
    switch (q.type) {
      case 'number':
      case 'slider':
      case 'rating': {
        const lit = literal(v)
        out[q.key] = dec(lit) ? Number(lit) : lit
        break
      }
      case 'likert': {
        const m = Object.fromEntries(Object.entries(v as Record<string, string>).filter(([, c]) => c))
        if (Object.keys(m).length > 0) out[q.key] = m
        break
      }
      default:
        out[q.key] = v
    }
  }
  return out
}

/** The refused answers of a 400 invalid_answers, or null for any other error. */
export function refused(err: unknown): Issue[] | null {
  if (!isApiError(err) || err.code !== 'invalid_answers') return null
  const f = (err.body as { error?: { fields?: Issue[] } } | undefined)?.error?.fields
  return Array.isArray(f) ? f : []
}

/** Issues by question key. */
export function byKey(issues: Issue[]): Record<string, Issue[]> {
  const out: Record<string, Issue[]> = {}
  for (const i of issues) (out[i.key] ??= []).push(i)
  return out
}

/** The message of a refusal. */
export const ANSWER_ERRORS: Record<string, MessageKey> = {
  unknown_question: 'surveys.answer.unknown_question',
  not_answerable: 'surveys.answer.not_answerable',
  required: 'surveys.answer.required',
  not_a_string: 'surveys.answer.not_a_string',
  not_a_number: 'surveys.answer.not_a_number',
  not_a_boolean: 'surveys.answer.not_a_boolean',
  too_short: 'surveys.answer.too_short',
  too_long: 'surveys.answer.too_long',
  not_single_line: 'surveys.answer.not_single_line',
  invalid_characters: 'surveys.answer.invalid_characters',
  pattern_mismatch: 'surveys.answer.pattern_mismatch',
  not_an_integer: 'surveys.answer.not_an_integer',
  too_many_decimals: 'surveys.answer.too_many_decimals',
  too_small: 'surveys.answer.too_small',
  too_large: 'surveys.answer.too_large',
  step_mismatch: 'surveys.answer.step_mismatch',
  out_of_range: 'surveys.answer.out_of_range',
  invalid_email: 'surveys.answer.invalid_email',
  invalid_url: 'surveys.answer.invalid_url',
  invalid_phone: 'surveys.answer.invalid_phone',
  invalid_date: 'surveys.answer.invalid_date',
  invalid_time: 'surveys.answer.invalid_time',
  invalid_datetime: 'surveys.answer.invalid_datetime',
  too_early: 'surveys.answer.too_early',
  too_late: 'surveys.answer.too_late',
  in_the_past: 'surveys.answer.in_the_past',
  in_the_future: 'surveys.answer.in_the_future',
  invalid_choice: 'surveys.answer.invalid_choice',
  other_required: 'surveys.answer.other_required',
  too_few_choices: 'surveys.answer.too_few_choices',
  too_many_choices: 'surveys.answer.too_many_choices',
  exclusive_conflict: 'surveys.answer.exclusive_conflict',
  incomplete: 'surveys.answer.incomplete',
  invalid_ranking: 'surveys.answer.invalid_ranking',
}

/** The values the message of a refusal names (a limit of the question). */
export function issueParams(q: DQuestion, code: string): Record<string, string | number> {
  const s = q.settings
  const pick = (k: string) => (s[k] === undefined || s[k] === null ? '' : String(s[k]))
  switch (code) {
    case 'too_short':
      return { n: pick('min_length') }
    case 'too_long':
      return { n: s.max_length === undefined ? MAX_TEXT : pick('max_length') }
    case 'too_small':
      return { n: pick('min') }
    case 'too_large':
      return { n: pick('max') }
    case 'step_mismatch':
      return { n: pick('step') }
    case 'too_many_decimals':
      return { n: pick('decimals') }
    case 'too_few_choices':
      return { n: pick('min_count') }
    case 'too_many_choices':
      return { n: pick('max_count') }
    case 'too_early':
      return { n: pick('min') }
    case 'too_late':
      return { n: pick('max') }
    case 'out_of_range':
      return { min: q.type === 'rating' ? String(s.min ?? 1) : pick('min'), max: q.type === 'rating' ? String(s.max ?? 5) : pick('max') }
  }
  return {}
}

// ---- the options' order ----

/** A stable shuffle (one seed per visit); the exclusive options stay where they are not (they follow the form). */
export function shuffled<T>(items: T[], seed: number): T[] {
  const out = [...items]
  let a = Math.floor(seed * 2 ** 32) >>> 0
  const rnd = () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 2 ** 32
  }
  for (let i = out.length - 1; i > 0; i--) {
    const j = Math.floor(rnd() * (i + 1))
    ;[out[i], out[j]] = [out[j]!, out[i]!]
  }
  return out
}

// ---- the public form's proof-of-work: SHA-256(token ":" nonce) with `bits` leading zero bits ----

const leadingZeros = (h: Uint8Array) => {
  let n = 0
  for (const b of h) {
    if (b === 0) {
      n += 8
      continue
    }
    n += Math.clz32(b) - 24
    break
  }
  return n
}

/** Finds a nonce for the form token; yields to the page now and then. 0 bits: none. */
export async function solvePow(token: string, bits: number, cancelled: () => boolean = () => false): Promise<string> {
  if (bits <= 0) return ''
  const enc = new TextEncoder()
  for (let i = 0; ; i++) {
    if (cancelled()) throw new Error('cancelled')
    const nonce = i.toString(36)
    const h = new Uint8Array(await crypto.subtle.digest('SHA-256', enc.encode(`${token}:${nonce}`)))
    if (leadingZeros(h) >= bits) return nonce
    if (i % 2000 === 1999) await new Promise((r) => setTimeout(r, 0))
  }
}
