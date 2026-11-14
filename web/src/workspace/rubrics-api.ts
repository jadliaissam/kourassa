// Professor workspace: the professor's rubric library (M5-T03a; backend:
// internal/rubrics). Rubrics belong to the professor, not to an org: the same
// library in every org. Spec: docs/specs/rubrics.md.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export interface RubricLevel {
  /** Absent on a level added in the editor: the server gives one. */
  id?: string
  title: string
  description: string
  points: number
}

export interface RubricCriterion {
  id?: string
  title: string
  description: string
  levels: RubricLevel[]
}

export interface Rubric {
  id: string
  title: string
  description: string
  criteria: RubricCriterion[]
  total_points: number
  rev: number
  created_at: string
  updated_at: string
}

export interface RubricSummary {
  id: string
  title: string
  criteria_count: number
  total_points: number
  updated_at: string
}

export type RubricInput = Pick<Rubric, 'title' | 'description' | 'criteria'>

/** The server's bounds (docs/specs/rubrics.md). */
export const RUBRIC_LIMITS = {
  title: 200,
  description: 2000,
  criteria: 20,
  criterionTitle: 200,
  criterionDescription: 1000,
  levels: 10,
  levelTitle: 100,
  levelDescription: 1000,
  points: 1000,
} as const

export const rubricKeys = {
  all: ['rubrics'] as const,
  list: ['rubrics', 'list'] as const,
  detail: (id: string) => ['rubrics', 'detail', id] as const,
}

export const rubricsQuery = queryOptions({
  queryKey: rubricKeys.list,
  queryFn: async ({ signal }) => (await api.get<{ rubrics: RubricSummary[] }>('/app/rubrics', { signal })).rubrics,
})

export const rubricQuery = (id: string) =>
  queryOptions({
    queryKey: rubricKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ rubric: Rubric }>(`/app/rubrics/${encodeURIComponent(id)}`, { signal })).rubric,
  })

/** A criterion's most points: its highest level's. */
export const criterionMax = (c: RubricCriterion) => c.levels.reduce((m, l) => Math.max(m, Number.isFinite(l.points) ? l.points : 0), 0)

/** A rubric's most points: the sum of its criteria's, to the hundredth (the server's rule). */
export const rubricTotal = (cs: RubricCriterion[]) => Math.round(cs.reduce((t, c) => t + criterionMax(c), 0) * 100) / 100

/** A new rubric's start: one criterion with four levels, 0 to 3 points. */
export function rubricTemplate(labels: { criterion: string; levels: [string, string, string, string] }): RubricInput {
  return {
    title: '',
    description: '',
    criteria: [{ title: labels.criterion, description: '', levels: labels.levels.map((title, points) => ({ title, description: '', points })) }],
  }
}

/** The body the server takes: the editable fields only. */
export function inputOf(r: RubricInput): RubricInput {
  return {
    title: r.title,
    description: r.description,
    criteria: r.criteria.map((c) => ({
      ...(c.id ? { id: c.id } : {}),
      title: c.title,
      description: c.description,
      levels: c.levels.map((l) => ({ ...(l.id ? { id: l.id } : {}), title: l.title, description: l.description, points: l.points })),
    })),
  }
}

export async function createRubric(qc: QueryClient, input: RubricInput): Promise<Rubric> {
  const { rubric } = await api.post<{ rubric: Rubric }>('/app/rubrics', inputOf(input))
  qc.setQueryData(rubricKeys.detail(rubric.id), rubric)
  await qc.invalidateQueries({ queryKey: rubricKeys.list })
  return rubric
}

/** Saves the whole document over revision `rev`; a 409 rubric_changed carries the stored rubric (changedRubric). */
export async function updateRubric(qc: QueryClient, id: string, rev: number, input: RubricInput): Promise<Rubric> {
  const { rubric } = await api.put<{ rubric: Rubric }>(`/app/rubrics/${encodeURIComponent(id)}`, { rev, ...inputOf(input) })
  qc.setQueryData(rubricKeys.detail(id), rubric)
  await qc.invalidateQueries({ queryKey: rubricKeys.list })
  return rubric
}

export async function deleteRubric(qc: QueryClient, id: string): Promise<void> {
  await api.delete(`/app/rubrics/${encodeURIComponent(id)}`)
  qc.removeQueries({ queryKey: rubricKeys.detail(id) })
  await qc.invalidateQueries({ queryKey: rubricKeys.list })
}

export async function duplicateRubric(qc: QueryClient, id: string): Promise<Rubric> {
  const { rubric } = await api.post<{ rubric: Rubric }>(`/app/rubrics/${encodeURIComponent(id)}/duplicate`)
  qc.setQueryData(rubricKeys.detail(rubric.id), rubric)
  await qc.invalidateQueries({ queryKey: rubricKeys.list })
  return rubric
}

/** The stored rubric of a 409 rubric_changed; undefined for any other error. */
export function changedRubric(err: unknown): Rubric | undefined {
  if (!isApiError(err) || err.code !== 'rubric_changed') return undefined
  return (err.body as { rubric?: Rubric } | undefined)?.rubric
}

export const RUBRIC_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'rubric.error.title',
  invalid_description: 'rubric.error.description',
  invalid_criteria: 'rubric.error.criteria',
  invalid_criterion_title: 'rubric.error.criterionTitle',
  invalid_criterion_description: 'rubric.error.criterionDescription',
  invalid_levels: 'rubric.error.levels',
  invalid_level_title: 'rubric.error.levelTitle',
  invalid_level_description: 'rubric.error.levelDescription',
  invalid_points: 'rubric.error.points',
  duplicate_id: 'rubric.error.duplicateId',
  too_many_rubrics: 'rubric.error.tooMany',
  rubric_changed: 'rubric.error.changed',
  not_found: 'rubric.missing',
}

export const rubricErrorKey = (err: unknown): MessageKey => errorMessageKey(err, RUBRIC_ERRORS)
