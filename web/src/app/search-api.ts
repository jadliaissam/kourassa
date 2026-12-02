// The professor's global search (UX1-T02; backend: internal/search,
// docs/specs/search.md): one read in the path's org (it must be the session's
// active one, else the server answers 404 and the screen shows its generic
// error), the first five hits per kind among what the professor already reads.
import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'

/** The server's bounds, in code points (a shorter text is the "type more" state, not an error). */
export const SEARCH_MIN = 3
export const SEARCH_MAX = 100

export type SearchKind = 'students' | 'assignments' | 'quizzes' | 'labs' | 'materials' | 'classes'

/** The order of the groups in the answer and on screen. */
export const SEARCH_KINDS: SearchKind[] = ['students', 'assignments', 'quizzes', 'labs', 'materials', 'classes']

export interface StudentHit {
  /** The class member's id. */
  id: string
  name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name: string | null
  email: string
  institutional_id: string | null
  class_id: string
  class_title: string
  class_archived: boolean
}

export interface WorkHit {
  id: string
  title: string
  state: string
  class_id: string
  class_title: string
  class_archived: boolean
}

export interface LabHit extends WorkHit {
  kind: 'live' | 'normal'
}

export interface MaterialHit {
  /** The item's id. */
  id: string
  title: string
  kind: 'page' | 'link' | 'video'
  course_id: string
  course_title: string
  section_id: string
  section_title: string
}

export interface ClassHit {
  id: string
  title: string
  archived: boolean
  course_title: string | null
}

export interface SearchResult {
  q: string
  students: StudentHit[]
  assignments: WorkHit[]
  quizzes: WorkHit[]
  labs: LabHit[]
  materials: MaterialHit[]
  classes: ClassHit[]
}

export type SearchHit = StudentHit | WorkHit | LabHit | MaterialHit | ClassHit

/** Length in code points, as the server counts (an emoji or an astral letter is one). */
export function queryLength(text: string): number {
  return [...text.trim()].length
}

/** Whether `text` is long enough to search. */
export const searchable = (text: string): boolean => queryLength(text) >= SEARCH_MIN

/**
 * Where a hit opens: the router's own paths under `/workspace/$orgId`. A
 * material of kind link has no item page (it is edited in the course's
 * outline), so it opens its course.
 */
export function hitHref(orgId: string, kind: SearchKind, hit: SearchHit): string {
  const e = encodeURIComponent
  const base = `/workspace/${e(orgId)}`
  switch (kind) {
    case 'students': {
      const h = hit as StudentHit
      return `${base}/classes/${e(h.class_id)}/students/${e(h.id)}`
    }
    case 'assignments': {
      const h = hit as WorkHit
      return `${base}/classes/${e(h.class_id)}/assignments/${e(h.id)}`
    }
    case 'quizzes': {
      const h = hit as WorkHit
      return `${base}/classes/${e(h.class_id)}/quizzes/${e(h.id)}`
    }
    case 'labs': {
      const h = hit as LabHit
      return `${base}/classes/${e(h.class_id)}/labs/${e(h.id)}`
    }
    case 'materials': {
      const h = hit as MaterialHit
      return h.kind === 'link' ? `${base}/courses/${e(h.course_id)}` : `${base}/courses/${e(h.course_id)}/items/${e(h.id)}`
    }
    case 'classes':
      return `${base}/classes/${e((hit as ClassHit).id)}`
  }
}

/** Where the phone's search lives (and desktop users may open it too). */
export const searchPagePath = (orgId: string) => `/workspace/${encodeURIComponent(orgId)}/search`

/** One selectable row of the results, flattened across the groups. */
export interface SearchOption {
  kind: SearchKind
  hit: SearchHit
  href: string
}

/** The result's hits in display order (the keyboard walks this list). */
export function resultOptions(orgId: string, result: SearchResult | null | undefined): SearchOption[] {
  if (!result) return []
  return SEARCH_KINDS.flatMap((kind) => (result[kind] as SearchHit[]).map((hit) => ({ kind, hit, href: hitHref(orgId, kind, hit) })))
}

/**
 * The search of `q` (the text as typed: the server trims and normalises it).
 * `null` is the server's `q_too_short`: a state of the field, not a failure.
 * Under the professor's 'search' key: an org switch drops it with the other
 * org-scoped data. The request is aborted when its query loses its observer
 * (the text changed), so a stale answer never lands.
 */
export const searchQuery = (orgId: string, q: string) =>
  queryOptions({
    queryKey: ['search', orgId, q],
    queryFn: ({ signal }): Promise<SearchResult | null> =>
      api.get<SearchResult>(`/app/orgs/${encodeURIComponent(orgId)}/search?${new URLSearchParams({ q })}`, { signal }).catch((err: unknown) => {
        if (isApiError(err) && err.code === 'q_too_short') return null
        throw err
      }),
    // The previous answer stays on screen while the next one loads (no flicker).
    placeholderData: keepPreviousData,
    staleTime: 10_000,
    retry: false,
  })

/** The refused texts that retrying cannot change (too long, not text). */
export function isInvalidQuery(err: unknown): boolean {
  return isApiError(err) && (err.code === 'q_too_long' || err.code === 'invalid_q')
}
