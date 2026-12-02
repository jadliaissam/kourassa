// A class's grading rules and grade categories (M3-T04; backend:
// internal/grading, docs/specs/grading.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { numberOf } from './questions-api'
import { classKeys } from './classes-api'

export type RattrapageRule = 'best_of_two' | 'replace_exam' | 'capped_at_pass' | 'average_of_two'
export const RATTRAPAGE_RULES: RattrapageRule[] = ['best_of_two', 'replace_exam', 'capped_at_pass', 'average_of_two']
/** The steps a grade may be rounded to; 0 is two decimals, the default. */
export const ROUNDINGS = [0, 0.25, 0.5, 1] as const
export type GradeRelease = 'manual' | 'auto'

export interface GradingRules {
  scale: number
  pass_mark: number
  rattrapage_rule: RattrapageRule
  final_rounding: number
  grade_release: GradeRelease
}

export interface GradeCategory {
  id: string
  name: string
  /** Relative: the share is the weight over the sum of the weights. */
  weight: number
  /** The part of the final grade when every category counts, 0 to 1. */
  share: number
  position: number
  /** How many of a student's lowest counted cells the average leaves out (0: none). */
  drop_lowest: number
  updated_at: string
}

export interface Grading {
  rules: GradingRules
  categories: GradeCategory[]
}

export type RulesInput = Omit<GradingRules, 'scale'>

/** The server's limits. */
export const CATEGORIES_MAX = 12
export const CATEGORY_NAME_MAX = 60
export const WEIGHT_MAX = 1000
export const DROP_LOWEST_MAX = 499
export const SCALE = 20

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

export const gradingKey = (classId: string) => ['classes', 'grading', classId] as const

export const gradingQuery = (classId: string) =>
  queryOptions({
    queryKey: gradingKey(classId),
    queryFn: ({ signal }) => api.get<Grading>(`${root(classId)}/grading`, { signal }),
  })

/** The class's gradebook (gradebook-api.ts); its categories and rules are these. */
export const gradebookKey = (classId: string) => ['classes', 'gradebook', classId] as const

const store = (qc: QueryClient, classId: string, g: Grading) => {
  qc.setQueryData(gradingKey(classId), g)
  // The gradebook is computed with the categories and the rules.
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return g
}

export async function saveRules(qc: QueryClient, classId: string, input: RulesInput) {
  const g = store(qc, classId, await api.put<Grading>(`${root(classId)}/grading`, input))
  // The class's settings show the release mode too.
  await qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
  return g
}

export const createCategory = async (qc: QueryClient, classId: string, input: { name: string; weight: number }) =>
  store(qc, classId, await api.post<Grading>(`${root(classId)}/grade-categories`, input))

export const updateCategory = async (qc: QueryClient, classId: string, id: string, input: { name: string; weight: number; drop_lowest?: number }) =>
  store(qc, classId, await api.put<Grading>(`${root(classId)}/grade-categories/${encodeURIComponent(id)}`, input))

export const deleteCategory = async (qc: QueryClient, classId: string, id: string) =>
  store(qc, classId, await api.delete<Grading>(`${root(classId)}/grade-categories/${encodeURIComponent(id)}`))

/** Moves one category up or down: the whole order is sent, as the server wants exactly the class's categories. */
export async function moveCategory(qc: QueryClient, classId: string, categories: GradeCategory[], id: string, by: -1 | 1) {
  const ids = categories.map((c) => c.id)
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  store(qc, classId, await api.put<Grading>(`${root(classId)}/grade-categories/order`, { ids }))
}

/** A weight as typed (decimal comma or point): more than 0, at most WEIGHT_MAX, two decimals at most; null otherwise. */
export function weightOf(text: string): number | null {
  const n = numberOf(text)
  return n !== null && n > 0 && n <= WEIGHT_MAX && Math.abs(n * 100 - Math.round(n * 100)) < 1e-6 ? n : null
}

/** A number of dropped cells as typed (empty: 0): a whole number from 0 to DROP_LOWEST_MAX; null otherwise. */
export function dropLowestOf(text: string): number | null {
  const s = text.trim()
  if (s === '') return 0
  return /^\d{1,3}$/.test(s) && Number(s) <= DROP_LOWEST_MAX ? Number(s) : null
}

/** A pass mark as typed: more than 0, at most 20, two decimals at most; null otherwise. */
export function passMarkOf(text: string): number | null {
  const n = numberOf(text)
  return n !== null && n > 0 && n <= SCALE && Math.abs(n * 100 - Math.round(n * 100)) < 1e-6 ? n : null
}

/** The messages for the grading routes' error codes. */
export const GRADING_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_name: 'grading.error.name',
  invalid_weight: 'grading.error.weight',
  invalid_drop_lowest: 'grading.error.dropLowest',
  name_taken: 'grading.error.nameTaken',
  too_many: 'grading.error.tooMany',
  invalid_order: 'grading.error.order',
  invalid_pass_mark: 'grading.error.passMark',
  not_found: 'grading.error.gone',
  category_in_use: 'grading.error.inUse',
  class_read_only: 'class.error.readOnly',
}
