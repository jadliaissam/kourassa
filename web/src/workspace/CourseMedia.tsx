// The course's logo and banner (MD-T02): the owner sets them; collaborators of
// any role see them.
import { useQueryClient } from '@tanstack/react-query'
import { removeCourseMedia, setCourseMedia } from '../api/media'
import { useI18n } from '../i18n/i18n-context'
import { MediaCard } from '../ui/MediaCard'
import { isOwner, type Course } from './courses-api'

export function CourseMedia({ course }: { course: Course }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const owner = isOwner(course)
  return (
    <div data-testid="course-media" className="mt-6 grid items-start gap-6 xl:grid-cols-2">
      {(['logo', 'banner'] as const).map((slot) => (
        <MediaCard
          key={slot}
          testId={`course-${slot}`}
          slot={slot}
          name={course.title}
          url={course[`${slot}_url`] ?? null}
          onUpload={owner ? (file) => setCourseMedia(qc, course.id, slot, file) : undefined}
          onRemove={owner ? () => removeCourseMedia(qc, course.id, slot) : undefined}
          note={owner ? undefined : t('media.ownerOnly')}
        />
      ))}
    </div>
  )
}
