import type { GradingRow } from './assignments-api'
import { bodyOf, evaluate, initialDraft, inMode, invalid, rebased, rowState, sameAsStored, shortcutOf, type GradeDraft } from './grader'
import type { AttachedRubric } from './rubrics-api'

// The speed grader's drafts (M5-T04b): what a save sends, and when.

const num = (n: number) => String(n).replace('.', ',')
const RUBRIC: AttachedRubric = {
  source_id: 'r1', source_rev: 1, title: 'Rapport', description: '', total_points: 20, attached_at: '2026-04-06T09:00:00.123Z', source: 'same',
  criteria: [
    { id: 'c1', title: 'Fond', description: '', levels: [{ id: 'l1', title: 'Faible', description: '', points: 0 }, { id: 'l2', title: 'Bien', description: '', points: 8 }] },
    { id: 'c2', title: 'Forme', description: '', levels: [{ id: 'l3', title: 'Faible', description: '', points: 0 }, { id: 'l4', title: 'Bien', description: '', points: 12 }] },
  ],
}
const ROW: GradingRow = {
  member_id: 'm1', name: 'Amal', submission: { id: 's1', rev: 1, text_md: 'x', files: [], updated_at: '' }, extension_until: null,
  value: null, graded_at: null, override: null, comment: '', rubric_scores: null, feedback_at: null, ungraded: true,
}
const scored = (over: Partial<GradeDraft> = {}): GradeDraft => ({ ...initialDraft(ROW, RUBRIC, num), touched: true, levels: { c1: 'l2', c2: 'l4' }, ...over })

test('a new draft: rubric mode with a rubric, points mode without; nothing to save until edited', () => {
  const d = initialDraft(ROW, RUBRIC, num)
  expect(d.mode).toBe('rubric')
  expect(initialDraft(ROW, null, num).mode).toBe('points')
  const e = evaluate(d, ROW, RUBRIC, 20)
  expect(e).toMatchObject({ grade: { kind: 'none' }, scored: 0, criteria: 2, total: null, incomplete: false })
  expect(sameAsStored(e, d, ROW)).toBe(true)
})

test('a stored grade comes back as it was: scores in rubric mode, plain points in points mode', () => {
  const scores = { source_id: 'r1', attached_at: RUBRIC.attached_at, criteria: [{ criterion_id: 'c1', level_id: 'l2', points: 7.5, comment: 'Bon' }, { criterion_id: 'c2', level_id: 'l3', points: null, comment: '' }] }
  const row = { ...ROW, value: 7.5, rubric_scores: scores, comment: 'Vu' }
  const d = initialDraft(row, RUBRIC, num)
  expect(d).toMatchObject({ mode: 'rubric', levels: { c1: 'l2', c2: 'l3' }, overrides: { c1: '7,5', c2: '' }, notes: { c1: 'Bon', c2: '' }, comment: 'Vu' })
  expect(sameAsStored(evaluate(d, row, RUBRIC, 20), d, row)).toBe(true)
  const plain = { ...ROW, value: 12.5 }
  expect(initialDraft(plain, RUBRIC, num)).toMatchObject({ mode: 'points', points: '12,5' })
})

test('a rubric is sent only once every criterion is scored; the snapshot is echoed as received', () => {
  const half = scored({ levels: { c1: 'l2' } })
  const e1 = evaluate(half, ROW, RUBRIC, 20)
  expect(e1).toMatchObject({ scored: 1, raw: 8, total: 8, incomplete: true, grade: { kind: 'none' } })
  expect(bodyOf(e1, half)).toEqual({ comment: '' })
  const full = scored({ notes: { c2: 'Soigné' }, comment: 'Bien' })
  const e2 = evaluate(full, ROW, RUBRIC, 20)
  expect(e2).toMatchObject({ scored: 2, total: 20, incomplete: false })
  expect(bodyOf(e2, full)).toEqual({
    comment: 'Bien',
    rubric_scores: { source_id: 'r1', attached_at: '2026-04-06T09:00:00.123Z', criteria: [{ criterion_id: 'c1', level_id: 'l2', points: null, comment: '' }, { criterion_id: 'c2', level_id: 'l4', points: null, comment: 'Soigné' }] },
  })
  expect(sameAsStored(e2, full, ROW)).toBe(false)
})

test('an override replaces its level in the total; one out of the criterion is invalid and nothing is sent', () => {
  const d = scored({ overrides: { c1: '6,25' } })
  const e = evaluate(d, ROW, RUBRIC, 20)
  expect(e.total).toBe(18.25)
  expect(e.grade).toMatchObject({ kind: 'rubric', scores: { criteria: [{ points: 6.25 }, { points: null }] } })
  for (const text of ['9', '-1', '1,234', 'abc']) {
    const bad = evaluate(scored({ overrides: { c1: text } }), ROW, RUBRIC, 20)
    expect(bad.overridesInvalid).toEqual(['c1'])
    expect(invalid(bad)).toBe(true)
    expect(bad.grade).toEqual({ kind: 'none' })
  }
})

test('the total is capped at the assignment’s points; the rubric’s own sum is kept beside it', () => {
  expect(evaluate(scored(), ROW, RUBRIC, 10)).toMatchObject({ raw: 20, total: 10 })
})

test('points: a grade from 0 to the points with two decimals; emptied clears the cell; a comment alone keeps the stored grade', () => {
  const pts = (points: string, touched = true): GradeDraft => ({ ...initialDraft(ROW, null, num), points, touched })
  expect(bodyOf(evaluate(pts('12,5'), ROW, null, 20), pts('12,5'))).toEqual({ points: 12.5, comment: '' })
  for (const text of ['21', '-1', '1,234', 'x']) expect(invalid(evaluate(pts(text), ROW, null, 20))).toBe(true)
  const graded = { ...ROW, value: 14 }
  expect(evaluate(pts(''), graded, null, 20).grade).toEqual({ kind: 'none' })
  // The comment only: the grade sent is the stored one.
  const d = { ...initialDraft(graded, null, num), comment: 'Bien' }
  const e = evaluate(d, graded, null, 20)
  expect(bodyOf(e, d)).toEqual({ points: 14, comment: 'Bien' })
  expect(sameAsStored(e, d, graded)).toBe(false)
  expect(sameAsStored(e, { ...d, comment: '  ' }, graded)).toBe(true)
})

test('a comment only, over stored scores: the scores are sent again unchanged', () => {
  const scores = { source_id: 'r1', attached_at: RUBRIC.attached_at, criteria: [{ criterion_id: 'c1', level_id: 'l2', points: null, comment: '' }, { criterion_id: 'c2', level_id: 'l4', points: null, comment: '' }] }
  const row = { ...ROW, value: 20, rubric_scores: scores }
  const d = { ...initialDraft(row, RUBRIC, num), comment: 'Très bien' }
  expect(bodyOf(evaluate(d, row, RUBRIC, 20), d)).toEqual({ rubric_scores: scores, comment: 'Très bien' })
})

test('a student’s state: the override first, then the grade, then the submission', () => {
  expect(rowState(ROW)).toBe('submitted')
  expect(rowState({ ...ROW, submission: null })).toBe('missing')
  expect(rowState({ ...ROW, value: 12 })).toBe('graded')
  expect(rowState({ ...ROW, value: 12, override: { value: 15, excused: false } })).toBe('overridden')
  expect(rowState({ ...ROW, override: { value: null, excused: true } })).toBe('excused')
})

test('a draft with nothing pending follows the stored grade; one being typed is kept as it is', () => {
  const scores = { source_id: 'r1', attached_at: RUBRIC.attached_at, criteria: [{ criterion_id: 'c1', level_id: 'l2', points: null, comment: 'Bon' }, { criterion_id: 'c2', level_id: 'l4', points: null, comment: '' }] }
  const stored = { ...ROW, value: 20, rubric_scores: scores }
  // Saved: the same grade as typed (a trailing space in a comment is not a change).
  const saved = { ...scored({ notes: { c1: 'Bon ' } }), touched: false }
  expect(rebased(saved, stored, RUBRIC, 20, num)).toBe(saved)
  // The gradebook typed 16 over it (the scores dropped): the draft shows that, and sends nothing.
  const typed = { ...ROW, value: 16, rubric_scores: null }
  const d = rebased(saved, typed, RUBRIC, 20, num)
  expect(d).toMatchObject({ mode: 'rubric', levels: {}, points: '16', touched: false })
  expect(sameAsStored(evaluate(d, typed, RUBRIC, 20), d, typed)).toBe(true)
  // An edit pending is never replaced.
  const pending = scored()
  expect(rebased(pending, typed, RUBRIC, 20, num)).toBe(pending)
})

test('the other mode, nothing pending: what is stored, never an older entry; nothing to save', () => {
  const scores = { source_id: 'r1', attached_at: RUBRIC.attached_at, criteria: [{ criterion_id: 'c1', level_id: 'l2', points: null, comment: 'Bon' }, { criterion_id: 'c2', level_id: 'l3', points: null, comment: '' }] }
  const row = { ...ROW, value: 8, rubric_scores: scores }
  const saved: GradeDraft = { ...initialDraft(row, RUBRIC, num), points: '15' }
  const pts = inMode(saved, 'points', row, RUBRIC, num)
  expect(pts).toMatchObject({ mode: 'points', points: '8', touched: false })
  expect(sameAsStored(evaluate(pts, row, RUBRIC, 20), pts, row)).toBe(true)
  const back = inMode(pts, 'rubric', row, RUBRIC, num)
  expect(back).toMatchObject({ mode: 'rubric', levels: { c1: 'l2', c2: 'l3' }, notes: { c1: 'Bon' } })
  // An entry being typed goes with the switch.
  expect(inMode({ ...saved, touched: true }, 'points', row, RUBRIC, num).points).toBe('15')
})

test('shortcuts by character, else by the key’s place: AZERTY digits unshifted, an Arabic layout’s letters', () => {
  expect(shortcutOf({ key: 'j', code: 'KeyJ' })).toBe('j')
  expect(shortcutOf({ key: 'J', code: 'KeyJ' })).toBe('j')
  expect(shortcutOf({ key: '?', code: 'Slash', shiftKey: true })).toBe('?')
  expect(shortcutOf({ key: '&', code: 'Digit1' })).toBe('1')
  expect(shortcutOf({ key: 'é', code: 'Digit2' })).toBe('2')
  expect(shortcutOf({ key: '1', code: 'Digit1', shiftKey: true })).toBe('1')
  expect(shortcutOf({ key: '!', code: 'Digit1', shiftKey: true })).toBe('')
  expect(shortcutOf({ key: '3', code: 'Numpad3' })).toBe('3')
  expect(shortcutOf({ key: 'ت', code: 'KeyJ' })).toBe('j')
  // A Latin letter elsewhere on the board is that letter (AZERTY's "a" is on KeyQ).
  expect(shortcutOf({ key: 'a', code: 'KeyQ' })).toBe('a')
  expect(shortcutOf({ key: 'Enter', code: 'Enter' })).toBe('')
})

test('a grade that cannot be cleared (an answer’s, M5-T04c): an emptied entry is no grade; a comment without a grade is held', () => {
  const plain = { value: null, comment: '', rubric_scores: null }
  // Nothing stored: a comment alone has no grade to go with, so nothing is sent.
  const typed: GradeDraft = { ...initialDraft(plain, null, num), comment: 'Trop court.' }
  const e = evaluate(typed, plain, null, 5, false)
  expect(e).toMatchObject({ grade: { kind: 'none' }, held: true, pointsInvalid: false })
  expect(sameAsStored(e, typed, plain)).toBe(false)
  // The same draft over an assignment's cell is sent (the comment alone).
  expect(evaluate(typed, plain, null, 5).held).toBe(false)
  // With points it is a grade.
  const graded = evaluate({ ...typed, points: '4,5', touched: true }, plain, null, 5, false)
  expect(graded).toMatchObject({ grade: { kind: 'points', points: 4.5 }, held: false })
  // A stored grade emptied: not a grade, where an assignment's cell would be cleared.
  const stored = { value: 3, comment: '', rubric_scores: null }
  const emptied: GradeDraft = { ...initialDraft(stored, null, num), points: '', touched: true }
  expect(invalid(evaluate(emptied, stored, null, 5, false))).toBe(true)
  expect(evaluate(emptied, stored, null, 5)).toMatchObject({ grade: { kind: 'none' }, pointsInvalid: false })
  // A comment edited over a stored grade goes with that grade.
  const commented: GradeDraft = { ...initialDraft(stored, null, num), comment: 'Vu' }
  const ce = evaluate(commented, stored, null, 5, false)
  expect(ce.held).toBe(false)
  expect(bodyOf(ce, commented)).toEqual({ points: 3, comment: 'Vu' })
  // A rubric partly scored is incomplete, complete it is sent; untouched with a comment it is held.
  expect(evaluate({ ...initialDraft(plain, RUBRIC, num), touched: true, levels: { c1: 'l2' } }, plain, RUBRIC, 5, false)).toMatchObject({ incomplete: true, held: true })
  expect(evaluate({ ...initialDraft(plain, RUBRIC, num), touched: true, levels: { c1: 'l2', c2: 'l4' } }, plain, RUBRIC, 5, false)).toMatchObject({ held: false, raw: 20, total: 5 })
  // An untouched draft over a stored grade follows it (never read as an emptied entry).
  expect(rebased({ ...initialDraft(plain, null, num) }, stored, null, 5, num, false).points).toBe('3')
})
