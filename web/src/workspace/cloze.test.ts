// The client's reading of a cloze prompt (M10-T03b) must agree with the
// server's (backend/internal/questions/cloze_test.go, TestBuildCloze): the
// same tables, so the form names before a request what the server refuses.
import { expect, test } from 'vitest'
import { blankRight, normalizeAnswer, parseCloze, previewOf, type ClozeProblem } from './cloze'

/** The server's error code for what the form finds. */
const serverCode = (p: ClozeProblem | null) => (p === null ? '' : p.code === 'answerLength' || p.code === 'manyAnswers' ? 'invalid_answer' : 'invalid_blanks')

const rep = (s: string, n: number) => s.repeat(n)

// [name, in, stored, kinds (t typed, l list), error code ('' = accepted)]
const TABLE: [string, string, string, string, string][] = [
  ['typed', 'La capitale est {{Rabat}}.', 'La capitale est {{1}}.', 't', ''],
  ['alternatives', '{{Rabat|الرباط}} et {{ Fès | Fez }}', '{{1}} et {{2}}', 'tt', ''],
  ['list', 'Capitale : {{Rabat|~Fès|~Tanger}}', 'Capitale : {{1}}', 'l', ''],
  ['list, right last', '{{~Fès|Rabat|~Tanger}}', '{{1}}', 'l', ''],
  ['mixed', '{{a}} {{b|~c}} {{d|e}}', '{{1}} {{2}} {{3}}', 'tlt', ''],
  ['equal answers once', '{{Épée|epee|ÉPÉE.}}', '{{1}}', 't', ''],
  ['escaped braces', 'Écrire \\{\\{x}} et {{a}}', 'Écrire \\{\\{x}} et {{1}}', 't', ''],
  ['escaped backslash', '\\\\{{a}}', '\\\\{{1}}', 't', ''],
  ['a marker in code', '```\nx = {{2}}\n```\n{{y}}', '```\nx = {{1}}\n```\n{{2}}', 'tt', ''],
  ['in a link', '[{{a}}](https://x.y)', '[{{1}}](https://x.y)', 't', ''],
  ['in an image alt', '![{{a}}](https://x.y/i.png)', '![{{1}}](https://x.y/i.png)', 't', ''],
  ['a word bag stays', '{{a}} [[b]]', '{{1}} [[b]]', 't', ''],
  ['arabic', 'عاصمة المغرب {{الرِّباط|الرباط}}', 'عاصمة المغرب {{1}}', 't', ''],
  ['twenty blanks', rep('{{a}} ', 20), Array.from({ length: 20 }, (_, i) => `{{${i + 1}}} `).join(''), rep('t', 20), ''],
  ['none', 'No blank [[x]]', '', '', 'invalid_blanks'],
  ['only escaped', '\\{\\{x}}', '', '', 'invalid_blanks'],
  ['twenty-one', rep('{{a}} ', 21), '', '', 'invalid_blanks'],
  ['empty', '{{}}', '', '', 'invalid_blanks'],
  ['blank spaces', '{{   }}', '', '', 'invalid_blanks'],
  ['empty alternative', '{{a|}}', '', '', 'invalid_blanks'],
  ['unclosed', 'x {{a', '', '', 'invalid_blanks'],
  ['unclosed on a line', 'x {{a\nb}}', '', '', 'invalid_blanks'],
  ['a brace inside', '{{a}b}}', '', '', 'invalid_blanks'],
  ['nested', '{{a {{b}}', '', '', 'invalid_blanks'],
  ['a control character', '{{a\tb}}', '', '', 'invalid_blanks'],
  ['a bidi override', '{{a‮b}}', '', '', 'invalid_blanks'],
  ['list, no wrong', '{{~a}}', '', '', 'invalid_blanks'],
  ['list, no right', '{{~a|~b}}', '', '', 'invalid_blanks'],
  ['list, two right', '{{a|b|~c}}', '', '', 'invalid_blanks'],
  ['list, empty wrong', '{{a|~}}', '', '', 'invalid_blanks'],
  ['list, twice', '{{a|~A}}', '', '', 'invalid_blanks'],
  ['list, ten wrong', '{{a|~1|~2|~3|~4|~5|~6|~7|~8|~9|~10}}', '', '', 'invalid_blanks'],
  ['list, nine wrong', '{{a|~1|~2|~3|~4|~5|~6|~7|~8|~9}}', '{{1}}', 'l', ''],
  ['option too long', `{{a|~${rep('x', 101)}}}`, '', '', 'invalid_blanks'],
  ['option 100', `{{a|~${rep('x', 100)}}}`, '{{1}}', 'l', ''],
  ['answer too long', `{{${rep('x', 201)}}}`, '', '', 'invalid_answer'],
  ['answer 200', `{{${rep('x', 200)}}}`, '{{1}}', 't', ''],
  ['eleven answers', '{{1|2|3|4|5|6|7|8|9|10|11}}', '', '', 'invalid_answer'],
  ['ten answers', '{{1|2|3|4|5|6|7|8|9|10}}', '{{1}}', 't', ''],
  ['an answer of marks', '{{..|a}}', '', '', 'invalid_answer'],
]

test.each(TABLE)('the parser agrees with the server: %s', (_name, input, stored, kinds, code) => {
  const d = parseCloze(input)
  expect(serverCode(d.problem)).toBe(code)
  if (code === '') {
    expect(d.prompt).toBe(stored)
    expect(d.blanks.map((b) => (b.kind === 'text' ? 't' : 'l')).join('')).toBe(kinds)
  }
})

test('a blank is read as the form will summarize it: answers kept once, the right option first, the wrong ones after', () => {
  const d = parseCloze('{{Épée|epee|ÉPÉE.}} {{~Fès|Rabat|~Tanger}} {{ Rabat | الرباط }}')
  expect(d.problem).toBeNull()
  expect(d.blanks[0]).toMatchObject({ n: 1, kind: 'text', accepted: ['Épée'] })
  expect(d.blanks[1]).toMatchObject({ n: 2, kind: 'list', right: 'Rabat', wrong: ['Fès', 'Tanger'] })
  expect(d.blanks[2]).toMatchObject({ n: 3, kind: 'text', accepted: ['Rabat', 'الرباط'] })
})

test('a malformed blank is named by its number, the unclosed one first (as the server reads the whole prompt first)', () => {
  expect(parseCloze('{{a}} {{b|}} {{c|d').problem).toEqual({ code: 'unclosed', near: '{{c|d' })
  expect(parseCloze('{{a}} {{b|}} {{c|~d}}').problem).toEqual({ code: 'empty', n: 2 })
  expect(parseCloze('{{a}} {{b|~c|d}}').problem).toEqual({ code: 'twoRight', n: 2 })
  expect(parseCloze('{{a}} {{~b|~c}}').problem).toEqual({ code: 'noRight', n: 2 })
  expect(parseCloze('{{a|~b|~c}} {{d|~d}}').problem).toEqual({ code: 'optionTwice', n: 2 })
  expect(parseCloze('{{a‏b}}').problem).toEqual({ code: 'hidden', n: 1 })
  expect(parseCloze('{{a}b}}').problem).toEqual({ code: 'braces', n: 1 })
  expect(parseCloze('rien').problem).toEqual({ code: 'none' })
  expect(parseCloze(rep('{{a}}', 21)).problem).toEqual({ code: 'tooMany' })
  // An earlier malformed blank is reported before the 21st blank.
  expect(parseCloze('{{}}' + rep('{{a}}', 21)).problem).toEqual({ code: 'empty', n: 1 })
  // The blanks before a problem stay in the summary.
  expect(parseCloze('{{a}} {{b').blanks).toHaveLength(1)
})

test('Windows line ends are one line end: a blank cannot span two lines either way', () => {
  expect(parseCloze('{{a\r\nb}}').problem).toEqual({ code: 'unclosed', near: '{{a\nb}}' })
  expect(parseCloze('{{a}}\r\n{{b}}').prompt).toBe('{{1}}\n{{2}}')
})

// The server's normalization (backend/internal/questions/normalize_test.go) for the cases the reviews rely on.
test.each([
  ['Épée', 'epee'],
  [' rabat. ', 'rabat'],
  ['EPEE', 'epee'],
  ['الرِّبَاط', 'الرباط'],
  ['مدرسة', 'مدرسه'],
  ['cœur', 'coeur'],
  ['l’été', "l'ete"],
  ['٣٤', '34'],
  ['a  b', 'a b'],
  ['a‏b', 'ab'],
  ['≠', '=\u0338'], // a mark on a symbol is kept, so "≠" is not "="
  ['..', ''],
])('normalizeAnswer(%j) = %j', (input, want) => {
  expect(normalizeAnswer(input)).toBe(want)
})

test('a typed answer is right when it equals an accepted one once normalized, a list answer by its option id; an empty one never', () => {
  const key = { accepted: ['Rabat', 'الرباط'] }
  expect(blankRight('text', ' RABAT. ', key)).toBe(true)
  expect(blankRight('text', 'الرِّباط', key)).toBe(true)
  expect(blankRight('text', 'Fès', key)).toBe(false)
  expect(blankRight('text', '', key)).toBe(false)
  expect(blankRight('text', '..', { accepted: ['..'] })).toBe(false)
  expect(blankRight('list', 'o1', { correct: 'o1' })).toBe(true)
  expect(blankRight('list', 'o2', { correct: 'o1' })).toBe(false)
  expect(blankRight('list', '', { correct: '' })).toBe(false)
  expect(blankRight('text', 'x', undefined)).toBe(false)
})

test('the preview has the options ordered by text with ids local to it, and the key by those ids', () => {
  const d = parseCloze('{{Rabat|الرباط}} {{Rabat|~Tanger|~Fès}}')
  const { view, key } = previewOf(d.blanks)
  expect(view[0]).toEqual({ kind: 'text' })
  expect(view[1]!.options!.map((o) => o.text)).toEqual(['Fès', 'Rabat', 'Tanger'])
  expect(key[0]).toEqual({ accepted: ['Rabat', 'الرباط'], correct: '' })
  expect(view[1]!.options!.find((o) => o.id === key[1]!.correct)!.text).toBe('Rabat')
})
