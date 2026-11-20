// A cloze question's blanks, read as the server reads them (M10-T03b; backend:
// internal/questions/cloze.go and normalize.go, docs/specs/questions.md "Cloze").
// The form shows each blank before any request and names a malformed one; the
// reviews mark a typed answer right or wrong with the server's comparison.

/** The server's limits (questions.MaxClozeBlanks, MaxWrongOptions, MaxOptionLen). */
export const CLOZE_BLANKS_MAX = 20
export const WRONG_OPTIONS_MAX = 9
export const OPTION_MAX = 100
/** A blank's typed answers (questions.MaxAccepted, MaxAnswerText). */
export const CLOZE_ACCEPTED_MAX = 10
export const CLOZE_ANSWER_MAX = 200

const ARABIC_LETTERS: Record<string, string> = { 'ٱ': 'ا', 'ى': 'ي', 'ی': 'ي', 'ة': 'ه', 'ک': 'ك' }
const TRAILING = /[ .!،؛;:]+$/

/**
 * The form in which two typed answers are compared (backend: questions.Normalize): case, accents, Arabic
 * diacritics and letter variants, apostrophes, dashes, spaces and the punctuation closing an answer are ignored.
 */
export function normalizeAnswer(s: string): string {
  const before = s.replace(/[´′]/g, "'").replace(/[œŒ]/g, 'oe').replace(/[æÆ]/g, 'ae').replace(/[ßẞ]/g, 'ss')
  let out = ''
  let space = false
  let base = '' // the last character written, '' after a space or at the start
  for (const ch of before.normalize('NFKD')) {
    if (/\p{Mn}/u.test(ch)) {
      // A mark on a letter is an accent, a vowel sign or a hamza: gone. On anything else it is part of a symbol.
      if (base !== '' && !/[\p{L}\p{Nd}]/u.test(base)) out += ch
      continue
    }
    if (/\p{Cf}/u.test(ch) || ch === 'ـ') continue
    if (/\s/u.test(ch) || /\p{Cc}/u.test(ch)) {
      space = true
      base = ''
      continue
    }
    if (space && out.length > 0) out += ' '
    space = false
    let r = ARABIC_LETTERS[ch] ?? ch
    if (r >= '٠' && r <= '٩') r = String.fromCharCode(48 + r.charCodeAt(0) - 0x660)
    else if (r >= '۰' && r <= '۹') r = String.fromCharCode(48 + r.charCodeAt(0) - 0x6f0)
    else if ('’‘ʼ`'.includes(r)) r = "'"
    else if ('‐‑‒–—−'.includes(r)) r = '-'
    r = r.toLowerCase()
    out += r
    base = r
  }
  return out.replace(TRAILING, '')
}

/** What is wrong inside one blank (the server's invalid_blanks, or invalid_answer for answerLength and manyAnswers). */
export type BlankError =
  | 'empty' // an empty blank or an empty part ("{{a|}}")
  | 'braces' // a { or } inside
  | 'hidden' // a control or invisible character
  | 'noRight' // a list without a right option (every part starts with ~)
  | 'twoRight' // a list with two options without ~
  | 'noWrong' // a list with no ~ option
  | 'manyWrong' // more than 9 wrong options
  | 'option' // an option of 0 or over 100 characters
  | 'optionTwice' // two options equal once normalized
  | 'answerLength' // a typed answer of nothing once normalized, or over 200 characters
  | 'manyAnswers' // more than 10 typed answers

export interface ClozeBlankInfo {
  /** 1-based, in the order of the prompt. */
  n: number
  kind: 'text' | 'list'
  /** As written, between the braces. */
  raw: string
  /** text: the accepted answers (equal ones once). */
  accepted: string[]
  /** list: the right option and the wrong ones, as written. */
  right: string
  wrong: string[]
  error: BlankError | null
}

export type ClozeProblem =
  | { code: 'unclosed'; near: string }
  | { code: 'none' }
  | { code: 'tooMany' }
  | { code: BlankError; n: number }

export interface ClozeDraft {
  /** The prompt with numbered markers ({{1}} … {{n}}), as the server stores it and sends it to a student. */
  prompt: string
  blanks: ClozeBlankInfo[]
  /** The first thing the server would refuse, in the order it checks. */
  problem: ClozeProblem | null
}

interface Segment {
  text: string
  blank: boolean
}

/**
 * Cuts a prompt at its {{…}} blanks (backend: segments). A backslash escapes a "{" or a backslash after it;
 * a blank ends at the first "}}" of its line. `unclosed` is the text from the first "{{" with none, or null.
 */
function segments(s: string): { segs: Segment[]; unclosed: string | null } {
  const segs: Segment[] = []
  let start = 0
  let i = 0
  while (i < s.length) {
    const c = s[i]
    if (c === '\\' && i + 1 < s.length && (s[i + 1] === '{' || s[i + 1] === '\\')) {
      i += 2
    } else if (s.startsWith('{{', i)) {
      const rest = s.slice(i + 2)
      const end = rest.indexOf('}}')
      const nl = rest.indexOf('\n')
      if (end < 0 || (nl >= 0 && nl < end)) {
        if (i > start) segs.push({ text: s.slice(start, i), blank: false })
        return { segs, unclosed: s.slice(i, i + 24) }
      }
      if (i > start) segs.push({ text: s.slice(start, i), blank: false })
      segs.push({ text: rest.slice(0, end), blank: true })
      i += 2 + end + 2
      start = i
    } else {
      i++
    }
  }
  if (start < s.length) segs.push({ text: s.slice(start), blank: false })
  return { segs, unclosed: null }
}

const collapse = (s: string) => s.trim().split(/\s+/).filter(Boolean).join(' ')
/** Control and format characters: the server refuses them inside a blank (invalidText on one line). */
const hidden = (s: string) => /[\p{Cc}\p{Cf}]/u.test(s)

/** Reads the inside of one blank (backend: parseBlank). */
function parseBlank(n: number, raw: string): ClozeBlankInfo {
  const info: ClozeBlankInfo = { n, kind: 'text', raw, accepted: [], right: '', wrong: [], error: null }
  if (hidden(raw)) return { ...info, error: 'hidden' }
  if (/[{}]/.test(raw)) return { ...info, error: 'braces' }
  const parts = raw.split('|').map(collapse)
  if (parts.some((p) => p === '')) return { ...info, error: 'empty' }
  const isList = parts.some((p) => p.startsWith('~'))
  if (!isList) {
    const seen = new Set<string>()
    for (const a of parts) {
      const norm = normalizeAnswer(a)
      if ([...a].length > CLOZE_ANSWER_MAX || norm === '') return { ...info, error: 'answerLength' }
      if (!seen.has(norm)) {
        seen.add(norm)
        info.accepted.push(a)
      }
    }
    if (info.accepted.length > CLOZE_ACCEPTED_MAX) info.error = 'manyAnswers'
    return info
  }
  info.kind = 'list'
  const seen = new Set<string>()
  for (const part of parts) {
    const wrong = part.startsWith('~')
    const p = wrong ? collapse(part.slice(1)) : part
    const norm = normalizeAnswer(p)
    if (p === '' || norm === '' || [...p].length > OPTION_MAX) return { ...info, error: 'option' }
    if (seen.has(norm)) return { ...info, error: 'optionTwice' }
    seen.add(norm)
    if (wrong) info.wrong.push(p)
    else if (info.right !== '') return { ...info, error: 'twoRight' }
    else info.right = p
  }
  if (info.right === '') info.error = 'noRight'
  else if (info.wrong.length < 1) info.error = 'noWrong'
  else if (info.wrong.length > WRONG_OPTIONS_MAX) info.error = 'manyWrong'
  return info
}

/** Reads a cloze prompt as written (backend: BuildCloze): its blanks, the stored prompt, and what the server would refuse. */
export function parseCloze(authored: string): ClozeDraft {
  const { segs, unclosed } = segments(authored.replace(/\r\n?/g, '\n'))
  const blanks: ClozeBlankInfo[] = []
  let stored = ''
  let problem: ClozeProblem | null = null
  let over = false
  for (const sg of segs) {
    if (!sg.blank) {
      stored += sg.text
      continue
    }
    if (blanks.length === CLOZE_BLANKS_MAX) {
      over = true
      break
    }
    const info = parseBlank(blanks.length + 1, sg.text)
    blanks.push(info)
    stored += `{{${info.n}}}`
    problem ??= info.error ? { code: info.error, n: info.n } : null
  }
  // The server cuts the prompt before it reads a blank: an unclosed "{{" is reported first.
  if (unclosed !== null) problem = { code: 'unclosed', near: unclosed }
  else if (over) problem ??= { code: 'tooMany' }
  else if (blanks.length === 0) problem = { code: 'none' }
  return { prompt: stored, blanks, problem }
}

/** A blank as a student sees it, with the ids of a preview (the options by text, as the server stores them). */
export interface PreviewBlank {
  kind: 'text' | 'list'
  options?: { id: string; text: string }[]
}

/** The student preview of a cloze question: the blanks, and the key of each by its own ids. */
export function previewOf(blanks: ClozeBlankInfo[]): { view: PreviewBlank[]; key: { accepted: string[]; correct: string }[] } {
  const view: PreviewBlank[] = []
  const key: { accepted: string[]; correct: string }[] = []
  blanks.forEach((b, i) => {
    if (b.kind === 'text') {
      view.push({ kind: 'text' })
      key.push({ accepted: b.accepted, correct: '' })
      return
    }
    const texts = [b.right, ...b.wrong].sort((x, y) => (x < y ? -1 : x > y ? 1 : 0))
    const options = texts.map((text, j) => ({ id: `o${i}-${j}`, text }))
    view.push({ kind: 'list', options })
    key.push({ accepted: [], correct: options.find((o) => o.text === b.right)!.id })
  })
  return { view, key }
}

/** Whether an answer to a blank is right, as the server scores it: a typed text equal to an accepted answer once normalized; a list option's id. */
export function blankRight(kind: 'text' | 'list', given: string, key: { accepted?: string[]; correct?: string } | undefined): boolean {
  if (!key) return false
  if (kind === 'list') return given !== '' && given === key.correct
  const n = normalizeAnswer(given)
  return n !== '' && (key.accepted ?? []).some((a) => normalizeAnswer(a) === n)
}
