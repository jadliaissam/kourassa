// The editor of the selected section or chapter (UX6-T03): where it sits, its
// title (renamed in place, saved on blur or Enter), the classes that use it,
// the previous and next ones, delete; then its items.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { IconButton } from '../ui/IconButton'
import { useCourseAccess } from '../workspace/course-access'
import { renameSection, sectionReleasesQuery } from '../workspace/sections-api'
import { CourseItems } from './CourseItems'
import { ImportSectionsDialog } from './ImportSectionsDialog'
import { SectionAi } from './SectionAi'
import { OUTLINE_ERRORS, type OutlineNode } from '../workspace/outline'

export function CourseChapter({ courseId, node, prev, next, onSelect, onDelete }: { courseId: string; node: OutlineNode; prev: OutlineNode | undefined; next: OutlineNode | undefined; onSelect: (id: string) => void; onDelete: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { owner, canEdit } = useCourseAccess(courseId)
  const { section, parent, number } = node
  const chapter = parent !== null
  const [title, setTitle] = useState(section.title)
  const [importing, setImporting] = useState(false)
  // The server's title when it changes (another tab, a save): the field follows unless it is being edited.
  const [seen, setSeen] = useState(section.title)
  if (seen !== section.title) {
    setSeen(section.title)
    setTitle(section.title)
  }
  const rename = useMutation({ mutationFn: (value: string) => renameSection(qc, courseId, section.id, value) })
  const commit = () => {
    const value = title.trim()
    if (!value) return setTitle(section.title)
    if (value !== section.title && !rename.isPending) rename.mutate(value, { onError: () => undefined })
  }
  // The classes of the owner's that show it (owner only: the classes are the owner's).
  const classes = useQuery({ ...sectionReleasesQuery(courseId, section.id), enabled: owner }).data ?? []
  const id = 'chapter'
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex min-w-0 flex-col gap-3">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-3xl border border-border bg-surface px-5 py-4 max-md:rounded-2xl max-md:px-4">
        <div data-testid={`${id}-heading`} className="min-w-0 flex-1 basis-60">
          <p data-testid={`${id}-where`} dir="auto" className="truncate text-caption text-fg-muted">
            {chapter ? t('courseContent.where', { n: number, title: parent.title }) : t('courseContent.whereSection', { n: number })}
          </p>
          {canEdit ? (
            <input
              data-testid={`${id}-title`}
              id={`${id}-title`}
              aria-label={t(chapter ? 'courseContent.chapterTitle' : 'courseContent.sectionTitle')}
              dir="auto"
              value={title}
              maxLength={200}
              onChange={(e) => setTitle(e.target.value)}
              onBlur={commit}
              onKeyDown={(e) => {
                if (e.key === 'Enter') e.currentTarget.blur()
                if (e.key === 'Escape') setTitle(section.title)
              }}
              className="w-full min-w-0 rounded-md border border-transparent bg-transparent px-0 font-display text-title-2 hover:border-border focus:border-border-input-strong focus:px-2 focus-visible:outline-2 focus-visible:outline-ring"
            />
          ) : (
            <h2 data-testid={`${id}-title`} id={`${id}-title`} dir="auto" className="font-display text-title-2">
              {section.title}
            </h2>
          )}
        </div>
        {owner && classes.length > 0 && (
          <div data-testid={`${id}-classes`} className="flex flex-wrap items-center gap-1.5 text-caption text-fg-muted">
            <span data-testid={`${id}-classes-label`}>{t('courseContent.usedBy')}</span>
            {classes.map((c) => (
              <span key={c.class_id} data-testid={`${id}-class-${c.class_id}`} dir="auto" className="rounded-pill bg-accent-subtle px-2.5 py-0.5 text-micro font-semibold text-accent">
                {c.title}
              </span>
            ))}
          </div>
        )}
        {canEdit && !chapter && (
          <Button testId={`${id}-import`} variant="secondary" size="sm" onClick={() => setImporting(true)}>
            {t('import.openChapters')}
          </Button>
        )}
        <div data-testid={`${id}-nav`} className="flex shrink-0 items-center gap-1">
          <IconButton testId={`${id}-prev`} label={t('courseContent.prev')} icon="chevronLeft" mirror disabled={!prev} onClick={() => prev && onSelect(prev.section.id)} />
          <IconButton testId={`${id}-next`} label={t('courseContent.next')} icon="chevronRight" mirror disabled={!next} onClick={() => next && onSelect(next.section.id)} />
          {canEdit && <IconButton testId={`outline-item-${section.id}-delete`} label={t('outline.deleteOf', { title: section.title })} icon="trash" onClick={onDelete} />}
        </div>
        {rename.isError && (
          <div data-testid={`${id}-rename-error-cell`} className="basis-full">
            <FormError testId={`outline-item-${section.id}-error`} message={t(errorMessageKey(rename.error, OUTLINE_ERRORS))} />
          </div>
        )}
      </div>
      {importing && <ImportSectionsDialog courseId={courseId} parentId={section.id} onClose={() => setImporting(false)} />}
      <SectionAi key={`ai-${section.id}`} courseId={courseId} sectionId={section.id} />
      <CourseItems key={section.id} courseId={courseId} sectionId={section.id} chapter={chapter} />
    </section>
  )
}
