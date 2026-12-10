// The student class page's tabs (docs/specs/web-app.md, "Student class page
// tabs"): their ids, the URL's `?tab=` and the anchors that lead to them. Kept
// apart from the page: the router reads it.

/** In the page's order; `overview` is the default and is not written in the URL. */
export const STUDENT_CLASS_TABS = ['overview', 'discussion', 'course', 'quizzes', 'assignments', 'labs', 'presentations', 'surveys', 'attendance', 'grades'] as const
export type StudentClassTab = (typeof STUDENT_CLASS_TABS)[number]

/** The `?tab=` search value: a known tab other than the default, else nothing. */
export function studentClassTabParam(value: unknown): StudentClassTab | undefined {
  return value !== 'overview' && (STUDENT_CLASS_TABS as readonly unknown[]).includes(value) ? (value as StudentClassTab) : undefined
}

const HASH_TABS: Record<string, StudentClassTab> = {
  announcements: 'overview',
  discussion: 'discussion',
  private: 'discussion',
  materials: 'course',
  syllabus: 'course',
  quizzes: 'quizzes',
  assignments: 'assignments',
  labs: 'labs',
  presentations: 'presentations',
  surveys: 'surveys',
  attendance: 'attendance',
  grades: 'grades',
}

/** The tab an anchor (the bell's links, an old bookmark) belongs to. */
export function studentClassTabOfHash(hash: string): StudentClassTab | undefined {
  return Object.hasOwn(HASH_TABS, hash) ? HASH_TABS[hash] : undefined
}
