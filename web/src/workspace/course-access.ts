// What the caller may do with a course (M10-T04c2): `owner`, or a share's role.
// The course answer carries `access` (docs/specs/courses.md, "Sharing"). While
// it loads, or when it cannot be read, the caller is taken for the owner: the
// server is the check (403 for a collaborator short of the role), the screens
// only stop offering what a role cannot do.
import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../auth/session'
import { canEditContent, courseQuery, isOwner, type Course } from './courses-api'

export interface CourseAccessInfo {
  course: Course | undefined
  /** The course's owner: settings, uploads, releases, uses, rubrics, AI drafts, sharing, copying into it. */
  owner: boolean
  /** The owner or an `edit` collaborator: the syllabus, outline, items and bank (never during an impersonation, which reads only). */
  canEdit: boolean
}

export function useCourseAccess(courseId: string): CourseAccessInfo {
  const course = useQuery(courseQuery(courseId)).data
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  return { course, owner: !course || isOwner(course), canEdit: (!course || canEditContent(course)) && !impersonating }
}
