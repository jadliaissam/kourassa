// The builder's layout of a quiz (M10-T01c): hand-picked questions and draws
// in one ordered list, as the professor edits it before the save replaces the
// stored layout as a whole (backend: PUT …/items).
import type { QuestionKind } from './questions-api'
import { numberOf } from './questions-api'
import { POOL_QUESTIONS_MAX, POOLS_MAX, QUIZ_ITEMS_MAX, type LayoutEntry, type Quiz } from './quizzes-api'

export interface ItemEntry {
  type: 'item'
  /** The question's id: stable, and unique in the quiz. */
  key: string
  question_id: string
  kind: QuestionKind
  excerpt: string
  points: string
}

export interface Candidate {
  question_id: string
  kind: QuestionKind
  excerpt: string
}

export interface PoolEntry {
  type: 'pool'
  /** The stored draw's id, or a local one for a new draw. */
  key: string
  title: string
  /** What an attempt draws, as typed. */
  pick: string
  /** The points of each drawn question, as typed. */
  points: string
  candidates: Candidate[]
}

export type Entry = ItemEntry | PoolEntry

/** The stored layout: items and draws merged by position. */
export function layoutOf(quiz: Quiz): Entry[] {
  const all: { position: number; entry: Entry }[] = [
    ...quiz.items.map((i) => ({
      position: i.position,
      entry: { type: 'item', key: i.question_id, question_id: i.question_id, kind: i.kind, excerpt: i.excerpt, points: String(i.points) } satisfies ItemEntry as Entry,
    })),
    ...quiz.pools.map((p) => ({
      position: p.position,
      entry: {
        type: 'pool',
        key: p.id,
        title: p.title,
        pick: String(p.pick_count),
        points: String(p.points),
        candidates: p.questions.map((q) => ({ question_id: q.question_id, kind: q.kind, excerpt: q.excerpt })),
      } satisfies PoolEntry as Entry,
    })),
  ]
  return all.sort((a, b) => a.position - b.position).map((x) => x.entry)
}

export function pointsOk(text: string): boolean {
  const p = numberOf(text)
  return p !== null && p > 0 && p <= 100 && Math.abs(p * 100 - Math.round(p * 100)) < 1e-6
}

/** A draw's size: a whole number from 1 to 100; null when it is not one. */
export function pickOf(text: string): number | null {
  const n = numberOf(text)
  return n !== null && Number.isInteger(n) && n >= 1 && n <= 100 ? n : null
}

/** A draw that can be saved: a size within its candidates, valid points, a title of 60 characters at most. */
export type PoolProblem = 'empty' | 'pick' | 'points' | 'title' | null

export function poolProblem(p: PoolEntry): PoolProblem {
  if (p.candidates.length === 0) return 'empty'
  const n = pickOf(p.pick)
  if (n === null || n > p.candidates.length) return 'pick'
  if (!pointsOk(p.points)) return 'points'
  if ([...p.title.trim()].length > 60) return 'title'
  return null
}

/** The advice: fewer candidates than twice the draw, so two attempts would barely differ. */
export function poolAdvice(p: PoolEntry): boolean {
  const n = pickOf(p.pick)
  return n !== null && p.candidates.length > 0 && p.candidates.length < 2 * n
}

/** What an attempt holds: the hand-picked questions plus each draw's size (an invalid size counts as 0). */
export function perAttempt(entries: Entry[]): number {
  return entries.reduce((s, e) => s + (e.type === 'item' ? 1 : (pickOf(e.pick) ?? 0)), 0)
}

/** The quiz's total in points (an invalid number counts as 0), to two decimals. */
export function totalPoints(entries: Entry[]): number {
  const sum = entries.reduce((s, e) => s + (e.type === 'item' ? (numberOf(e.points) ?? 0) : (pickOf(e.pick) ?? 0) * (numberOf(e.points) ?? 0)), 0)
  return Math.round(sum * 100) / 100
}

/** The question ids anywhere in the layout: none is offered again. */
export function takenIds(entries: Entry[]): string[] {
  return entries.flatMap((e) => (e.type === 'item' ? [e.question_id] : e.candidates.map((c) => c.question_id)))
}

export const poolCount = (entries: Entry[]) => entries.filter((e) => e.type === 'pool').length

/** Whether the layout may be saved, and why not. */
export function layoutProblem(entries: Entry[]): 'points' | 'pool' | 'tooMany' | null {
  for (const e of entries) {
    if (e.type === 'item' ? !pointsOk(e.points) : poolProblem(e) !== null) return e.type === 'item' || poolProblem(e) === 'points' ? 'points' : 'pool'
  }
  if (perAttempt(entries) > QUIZ_ITEMS_MAX || poolCount(entries) > POOLS_MAX) return 'tooMany'
  return null
}

/** The body of the save, in order. Call only when `layoutProblem` is null. */
export function requestOf(entries: Entry[]): LayoutEntry[] {
  return entries.map((e) =>
    e.type === 'item'
      ? { question_id: e.question_id, points: numberOf(e.points)! }
      : { pool: { title: e.title.trim(), pick_count: pickOf(e.pick)!, points: numberOf(e.points)!, question_ids: e.candidates.map((c) => c.question_id) } },
  )
}

export const candidatesFull = (p: PoolEntry) => p.candidates.length >= POOL_QUESTIONS_MAX
