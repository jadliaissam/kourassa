// A student's grades in a class (M3-T17; backend: internal/grading,
// docs/specs/gradebook.md, Student grades): the published columns only, the
// student's own cells, and each column's numbers over the class; an
// assignment's feedback (M5-T05, docs/specs/rubrics.md).
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { myClassesKey } from './student-classes-api'
import './student-quizzes-api'

/** A column's numbers over the class, on 20; the buckets are [0,5), [5,10), [10,15), [15,20]. */
export interface GradeStats {
  count: number
  mean: number
  median: number
  distribution: [number, number, number, number]
}

export interface MyGradeCell {
  /** The category's drop-lowest left this cell out of its average (sent once the category is complete). */
  dropped?: boolean
  status: 'graded' | 'missing' | 'excused' | 'pending'
  /** On 20: the grade (the professor's when overridden), 0 when missing, null when pending or excused. */
  value: number | null
  /** A manual cell's entry in the column's points. */
  points?: number
  overridden?: boolean
  /** On an overridden quiz: the student's own result, on 20. */
  raw?: number
  /** What the cell counts for with the rattrapage grade, once both are published. */
  counts?: number
}

export interface MyGradeColumn {
  id: string
  kind: 'quiz' | 'manual'
  title: string
  category_id: string | null
  /** The published column this one is the rattrapage of. */
  replaces_id: string | null
  max_points: number
  published_at: string
  /** Published but not counted yet (GF-T01): shown, left out of the averages and the final. */
  provisional?: boolean
  cell: MyGradeCell
  /** Null under five counted grades. */
  stats: GradeStats | null
  /** The professor's feedback on an assignment (M5-T05); absent without any. */
  feedback?: GradeFeedback
  /** A written exam (WE-T01): the scans of the student's copy, by page. */
  written_exam?: boolean
  copies?: MyExamCopy[]
}

/** A page of the student's scanned copy; url redirects to a signed URL. */
export interface MyExamCopy {
  id: string
  name: string
  mime: string
  size: number
  created_at: string
  url: string
}

/** A criterion of a rubric grade as its student reads it: the level chosen, its points over the criterion's most, the comment. */
export interface CriterionFeedback {
  title: string
  description: string
  level: string
  level_description: string
  points: number
  max_points: number
  comment: string
}

/**
 * The professor's feedback on a published assignment (M5-T05): the overall
 * comment, and the rubric's detail when the professor shows it ("Montrer la
 * grille"; null otherwise). total is the criteria's sum; capped: the grade
 * is the assignment's points, under that sum.
 */
export interface GradeFeedback {
  comment: string
  rubric: { title: string; criteria: CriterionFeedback[]; total: number; capped: boolean } | null
}

export interface MyGrades {
  rules: { scale: number; pass_mark: number; rattrapage_rule: string; final_rounding: number }
  /** The categories that have a published column; the average once all of its columns are published. */
  categories: { id: string; name: string; weight: number; complete: boolean; average: number | null }[]
  columns: MyGradeColumn[]
  /** Every column that counts in the final is published. */
  final_ready: boolean
  final: number | null
  passed: boolean | null
  server_time: string
}

export const myGradesQuery = (classId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId, 'grades'],
    queryFn: async ({ signal }) => await api.get<MyGrades>(`/app/me/classes/${encodeURIComponent(classId)}/grades`, { signal }),
  })

// Live: grade.published and grade.unpublished ({class}) read that class's
// grades again; the one handler of these events is in student-quizzes-api
// (it reads the quiz results too), imported above so it is always there.
