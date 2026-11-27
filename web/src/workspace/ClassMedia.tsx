// The class's own logo and banner (MD-T02), in its settings. Without one, the
// course's shows with a link to where it is changed. A read-only class only
// lets an image be removed.
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { removeClassMedia, setClassMedia } from '../api/media'
import { useI18n } from '../i18n/i18n-context'
import { MediaCard } from '../ui/MediaCard'
import type { SchoolClass } from './classes-api'

export function ClassMedia({ cls, orgId, readOnly }: { cls: SchoolClass; orgId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  return (
    <>
      {(['logo', 'banner'] as const).map((slot) => {
        const fromCourse = cls.media?.[`${slot}_from`] === 'course' ? cls.media[`${slot}_url`] : null
        return (
          <MediaCard
            key={slot}
            testId={`class-${slot}`}
            slot={slot}
            name={cls.title}
            url={cls[`${slot}_url`] ?? null}
            inherited={
              fromCourse
                ? {
                    url: fromCourse,
                    name: cls.course_title,
                    link: (
                      <Link
                        data-testid={`class-${slot}-course-link`}
                        to="/workspace/$orgId/courses/$courseId"
                        params={{ orgId, courseId: cls.course_id }}
                        className="font-semibold text-link hover:text-link-hover"
                      >
                        {t('media.inherited.link')}
                      </Link>
                    ),
                  }
                : undefined
            }
            onUpload={(file) => setClassMedia(qc, cls.id, slot, file)}
            onRemove={() => removeClassMedia(qc, cls.id, slot)}
            locked={readOnly}
            note={readOnly ? t('media.classReadOnly') : undefined}
          />
        )
      })}
    </>
  )
}
