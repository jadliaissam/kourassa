// The body of a section's or chapter's own page (UX6-T08, from the editor of
// UX6-T03): where it sits, its title (renamed in place, saved on blur or
// Enter), the classes that use it, the previous and next ones, delete; then
// its items, and for a section its chapters as links.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { useCourseAccess } from '../workspace/course-access'
import { renameSection, sectionReleasesQuery } from '../workspace/sections-api'
import { AddForm } from './CourseOutline'
import { CopySectionsDialog } from './CopySectionsDialog'
import { CourseItems } from './CourseItems'
import { ImportSectionsDialog } from './ImportSectionsDialog'
import { SectionAi } from './SectionAi'
import { OUTLINE_ERRORS, type OutlineNode } from '../workspace/outline'

const route = getRouteApi('/workspace/$orgId/courses/$courseId/sections/$sectionId')

export function CourseChapter({
  courseId,
  node,
  sectionCount,
  prev,
  next,
  onSelect,
  onDelete,
}: {
  courseId: string
  node: OutlineNode
  /** How many sections the course has (the header says "Section 1 sur 2"). */
  sectionCount: number
  prev: OutlineNode | undefined
  next: OutlineNode | undefined
  onSelect: (id: string) => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { owner, canEdit } = useCourseAccess(courseId)
  const { section, parent, number } = node
  const chapter = parent !== null
  const [title, setTitle] = useState(section.title)
  const [copying, setCopying] = useState(false)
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
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex min-w-0 flex-col gap-4">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-3xl border border-border bg-surface px-5 py-4 max-md:rounded-2xl max-md:px-4">
        <div data-testid={`${id}-heading`} className="min-w-0 flex-1 basis-60">
          <p data-testid={`${id}-where`} dir="auto" className="truncate text-caption text-fg-muted">
            {chapter ? t('courseContent.where', { n: number, title: parent.title }) : t('section.position', { n: number, total: sectionCount })}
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
            <h1 data-testid={`${id}-title`} id={`${id}-title`} dir="auto" className="font-display text-title-2">
              {section.title}
            </h1>
          )}
          <div data-testid={`${id}-facts`} className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-fg-muted">
            <span data-testid={`${id}-count`}>{t('outline.items', { count: section.items })}</span>
            {owner && classes.length > 0 && (
              <>
                <span data-testid={`${id}-sep`} aria-hidden="true">·</span>
                <span data-testid={`${id}-classes-label`}>{t('courseContent.usedBy')}</span>
                {classes.map((c) => (
                  <span key={c.class_id} data-testid={`${id}-class-${c.class_id}`} dir="auto" className="rounded-pill bg-accent-subtle px-2.5 py-0.5 text-micro font-semibold text-accent">
                    {c.title}
                  </span>
                ))}
              </>
            )}
          </div>
        </div>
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
      <SectionAi key={`ai-${section.id}`} courseId={courseId} sectionId={section.id} />
      <CourseItems key={section.id} courseId={courseId} sectionId={section.id} chapter={chapter} onCopy={owner ? () => setCopying(true) : undefined} />
      {!chapter && <Chapters courseId={courseId} node={node} canEdit={canEdit} />}
      <CopySectionsDialog courseId={courseId} open={copying} onClose={() => setCopying(false)} />
    </section>
  )
}

/** A section's chapters as links, with "Ajouter un chapitre" and the import of chapters from pasted text. */
function Chapters({ courseId, node, canEdit }: { courseId: string; node: OutlineNode; canEdit: boolean }) {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const [adding, setAdding] = useState(false)
  const [importing, setImporting] = useState(false)
  const section = node.section
  const list = section.chapters ?? []
  if (list.length === 0 && !canEdit) return null
  return (
    <section data-testid="chapter-chapters" aria-labelledby="chapter-chapters-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-3.5">
      <div data-testid="chapter-chapters-head" className="flex flex-wrap items-center justify-between gap-2">
        <h2 data-testid="chapter-chapters-title" id="chapter-chapters-title" className="text-overline uppercase text-fg-muted">
          {t('courseContent.chapters', { count: list.length })}
        </h2>
        {canEdit && (
          <div data-testid="chapter-chapters-actions" className="flex flex-wrap gap-2">
            <Button testId="chapter-import" variant="secondary" size="sm" onClick={() => setImporting(true)}>
              {t('import.openChapters')}
            </Button>
            <Button testId="chapter-add" size="sm" aria-expanded={adding} onClick={() => setAdding(!adding)}>
              <Icon testId="chapter-add-icon" name="plus" size={15} />
              {t('section.addChapter')}
            </Button>
          </div>
        )}
      </div>
      {list.length === 0 ? (
        <p data-testid="chapter-chapters-empty" className="text-body-sm text-fg-muted">
          {t('section.noChapters')}
        </p>
      ) : (
        <ol data-testid="chapter-chapters-list" className="flex flex-col">
          {list.map((c) => (
            <li key={c.id} data-testid={`chapter-link-${c.id}`}>
              <Link
                data-testid={`chapter-link-${c.id}-open`}
                to="/workspace/$orgId/courses/$courseId/sections/$sectionId"
                params={{ orgId, courseId, sectionId: c.id }}
                className="flex min-h-11 items-center gap-2 rounded-lg px-2 hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-ring"
              >
                <Icon testId={`chapter-link-${c.id}-icon`} name="chevronRight" size={15} mirror className="shrink-0 text-fg-muted" />
                <span data-testid={`chapter-link-${c.id}-title`} dir="auto" className="min-w-0 flex-1 truncate text-body font-medium">
                  {c.title}
                </span>
                <span data-testid={`chapter-link-${c.id}-meta`} className="text-caption text-fg-muted">
                  {t('outline.contents', { count: c.items })}
                </span>
              </Link>
            </li>
          ))}
        </ol>
      )}
      {canEdit && adding && <AddForm key="chapter" courseId={courseId} parent={section} onDone={() => setAdding(false)} />}
      {importing && <ImportSectionsDialog courseId={courseId} parentId={section.id} onClose={() => setImporting(false)} />}
    </section>
  )
}
