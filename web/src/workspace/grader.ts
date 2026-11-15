// The speed grader's drafts (M5-T04b): what the professor has chosen for a
// student (a rubric's levels, overrides and comments, or points; the
// overall comment), the live total, and the body a save sends. Pure: the
// page keeps one draft per student, so leaving a student never drops what
// was chosen. The same drafts grade an assignment's students (M5-T04b) and
// the answers to a quiz's essay or code question (M5-T04c), whose grade is
// never cleared. Spec: docs/specs/rubrics.md (Speed grader: an assignment;
// Speed grader: a quiz question).
import type { AssignmentGradeInput, GradingRow } from './assignments-api'
import { entryOf } from './gradebook-api'
import { criterionMax, type AttachedRubric, type RubricScores } from './rubrics-api'

export type GradeMode = 'rubric' | 'points'

/** What is stored for a graded thing (an assignment's student, an answer): the points (null: none), the overall comment, the rubric scores (null: plain points). */
export interface Graded {
  value: number | null
  comment: string
  rubric_scores: RubricScores | null
}

export interface GradeDraft {
  mode: GradeMode
  /** Criterion id → the level chosen. */
  levels: Record<string, string>
  /** Criterion id → an override of its points as typed ('' none). */
  overrides: Record<string, string>
  /** Criterion id → its comment. */
  notes: Record<string, string>
  /** The points as typed (points mode; '' none). */
  points: string
  comment: string
  /** The grade (not only the comment) was edited: until then a save keeps the stored grade. */
  touched: boolean
}

/** The grade part of a save: none (the cell emptied), plain points, or rubric scores. */
export type GradePart = { kind: 'none' } | { kind: 'points'; points: number } | { kind: 'rubric'; scores: RubricScores }

export interface Evaluation {
  /** What a save sends for the grade. */
  grade: GradePart
  /** The points entry is not a grade (0 to the points, two decimals). */
  pointsInvalid: boolean
  /** The criteria whose override is not 0 to their most, two decimals. */
  overridesInvalid: string[]
  /** Criteria scored, of the rubric's. */
  scored: number
  criteria: number
  /** The rubric's sum (null: nothing scored) and the total capped at the assignment's points. */
  raw: number | null
  total: number | null
  /** Rubric mode, edited, not every criterion scored: the grade is not sent yet. */
  incomplete: boolean
  /** No grade to send where one cannot be cleared (an answer): a comment waits on the page for its grade. */
  held: boolean
  /** The points entry was emptied over a stored grade that cannot be cleared (pointsInvalid too). */
  cleared: boolean
}

const round2 = (n: number) => Math.round(n * 100) / 100

/** A comment as the server stores it: line ends normalized, trimmed. */
export const cleanComment = (s: string) => s.replace(/\r\n?/g, '\n').trim()

/** What is stored for the student, as a grade part. */
export function storedPart(row: Graded): GradePart {
  if (row.rubric_scores) return { kind: 'rubric', scores: row.rubric_scores }
  if (row.value !== null) return { kind: 'points', points: row.value }
  return { kind: 'none' }
}

/** A student's draft as stored: their scores (rubric mode), else their plain points; a rubric without a grade starts in rubric mode. */
export function initialDraft(row: Graded, rubric: AttachedRubric | null, num: (n: number) => string): GradeDraft {
  const d: GradeDraft = { mode: rubric ? 'rubric' : 'points', levels: {}, overrides: {}, notes: {}, points: '', comment: row.comment, touched: false }
  if (row.rubric_scores && rubric) {
    for (const c of row.rubric_scores.criteria) {
      d.levels[c.criterion_id] = c.level_id
      d.overrides[c.criterion_id] = c.points === null ? '' : num(c.points)
      d.notes[c.criterion_id] = c.comment
    }
  } else if (row.value !== null) {
    d.points = num(row.value)
    if (rubric) d.mode = 'points'
  }
  return d
}

/**
 * The draft weighed against the rubric and the item's points. clearable: an
 * emptied entry empties the grade (an assignment's cell); else a stored
 * grade cannot be removed (an answer's: the empty entry is no grade) and a
 * comment without a grade is held.
 */
export function evaluate(d: GradeDraft, row: Graded, rubric: AttachedRubric | null, max: number, clearable = true): Evaluation {
  const out: Evaluation = { grade: storedPart(row), pointsInvalid: false, overridesInvalid: [], scored: 0, criteria: rubric?.criteria.length ?? 0, raw: null, total: null, incomplete: false, held: false, cleared: false }
  if (d.mode === 'rubric' && rubric) {
    let sum = 0
    const criteria = []
    for (const c of rubric.criteria) {
      const text = d.overrides[c.id] ?? ''
      const override = text.trim() === '' ? null : entryOf(text, criterionMax(c))
      if (override === undefined) out.overridesInvalid.push(c.id)
      const level = c.levels.find((l) => l.id === d.levels[c.id])
      if (!level) continue
      out.scored++
      sum += override ?? level.points
      criteria.push({ criterion_id: c.id, level_id: level.id, points: override ?? null, comment: d.notes[c.id] ?? '' })
    }
    if (out.scored > 0) {
      out.raw = round2(sum)
      out.total = Math.min(out.raw, max)
    }
    const complete = out.scored === out.criteria
    out.incomplete = d.touched && !complete
    // The snapshot's identity is echoed exactly as received (never through a Date).
    if (d.touched && complete && out.overridesInvalid.length === 0) out.grade = { kind: 'rubric', scores: { source_id: rubric.source_id, attached_at: rubric.attached_at, criteria } }
    out.held = !clearable && out.grade.kind === 'none'
    return out
  }
  const p = entryOf(d.points, max)
  out.cleared = !clearable && d.touched && p === null && row.value !== null
  out.pointsInvalid = p === undefined || out.cleared
  if (p !== undefined && p !== null) out.raw = out.total = p
  if (d.touched && !out.pointsInvalid) out.grade = p === null || p === undefined ? { kind: 'none' } : { kind: 'points', points: p }
  out.held = !clearable && out.grade.kind === 'none'
  return out
}

/** The draft cannot be saved as it is: an entry that is not a grade. */
export const invalid = (e: Evaluation) => e.pointsInvalid || e.overridesInvalid.length > 0

/** The body of PUT …/grades/{memberId}. */
export function bodyOf(e: Evaluation, d: GradeDraft): AssignmentGradeInput {
  if (e.grade.kind === 'rubric') return { rubric_scores: e.grade.scores, comment: d.comment }
  if (e.grade.kind === 'points') return { points: e.grade.points, comment: d.comment }
  return { comment: d.comment }
}

function gradeKey(g: GradePart): string {
  if (g.kind === 'none') return 'none'
  if (g.kind === 'points') return `points:${round2(g.points)}`
  const cs = [...g.scores.criteria].sort((a, b) => (a.criterion_id < b.criterion_id ? -1 : a.criterion_id > b.criterion_id ? 1 : 0))
  return JSON.stringify(cs.map((c) => [c.criterion_id, c.level_id, c.points === null ? null : round2(c.points), cleanComment(c.comment)]))
}

/** The draft saves what is already stored: nothing to send. */
export const sameAsStored = (e: Evaluation, d: GradeDraft, row: Graded) => gradeKey(e.grade) === gradeKey(storedPart(row)) && cleanComment(d.comment) === cleanComment(row.comment)

/** A draft opened in the other mode with nothing pending: what is stored, shown in that mode (never an older entry). */
export function inMode(d: GradeDraft, mode: GradeMode, row: Graded, rubric: AttachedRubric | null, num: (n: number) => string): GradeDraft {
  if (d.touched) return { ...d, mode, points: mode === 'points' && d.points === '' && row.value !== null ? num(row.value) : d.points }
  return { ...initialDraft(row, rubric, num), mode: rubric ? mode : 'points', points: row.value !== null ? num(row.value) : '', comment: d.comment }
}

/**
 * A draft with no grade edit pending follows the stored grade: when the
 * row changed under it (a grade typed in the gradebook, the rubric
 * replaced), it shows the row's, so an older choice is never sent again.
 * While it still shows what is stored it is kept as typed (a comment being
 * written is not trimmed under the cursor).
 */
export function rebased(d: GradeDraft, row: Graded, rubric: AttachedRubric | null, max: number, num: (n: number) => string, clearable = true): GradeDraft {
  if (d.touched) return d
  const shown = evaluate({ ...d, touched: true }, row, rubric, max, clearable)
  if (!invalid(shown) && gradeKey(shown.grade) === gradeKey(storedPart(row))) return d
  return inMode(d, d.mode, row, rubric, num)
}

/** A student's state in the list. */
export type RowState = 'excused' | 'overridden' | 'graded' | 'submitted' | 'missing'

export function rowState(r: GradingRow): RowState {
  if (r.override) return r.override.excused ? 'excused' : 'overridden'
  if (r.value !== null) return 'graded'
  return r.submission ? 'submitted' : 'missing'
}

/** Images a browser shows in place from a file's link (the server serves them inline). */
export const PREVIEWED = ['image/png', 'image/jpeg', 'image/gif', 'image/webp']

/**
 * The shortcut a keystroke means: its character when that is a Latin
 * letter, a digit or "?"; else the key's place on the keyboard, so the
 * digits work unshifted on an AZERTY layout ("&", "é", …) and the letters
 * on an Arabic one.
 */
export function shortcutOf(e: { key: string; code?: string; shiftKey?: boolean }): string {
  if (/^[a-zA-Z0-9?]$/.test(e.key)) return e.key.toLowerCase()
  const code = e.code ?? ''
  const letter = /^Key([A-Z])$/.exec(code)
  if (letter) return letter[1]!.toLowerCase()
  const digit = /^(?:Digit|Numpad)([1-9])$/.exec(code)
  return digit && !e.shiftKey ? digit[1]! : ''
}
