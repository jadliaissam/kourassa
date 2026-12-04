// The course outline page (UX6-T08, the "Contenu" tab): the structure only.
// Each section is a card with its chapters as rows; every title and "Ouvrir"
// links to the section's own page, where its items are read and edited.
// Reorder by drag and drop or with the keyboard on the grip (inside one list:
// sections together, the chapters of a section together; on a phone, the
// grip is a pair of up and down buttons), add a section or a chapter, rename
// in place, copy from another course, import from pasted text.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { contentCount, OUTLINE_ERRORS } from '../workspace/outline'
import { moveId } from '../workspace/reorder'
import { useCourseAccess } from '../workspace/course-access'
import { useDragReorder } from '../workspace/use-drag-reorder'
import { createSection, orderedSections, renameSection, reorderSections, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'
import { CopySectionsDialog } from './CopySectionsDialog'
import { ImportSectionsDialog } from './ImportSectionsDialog'
import { useIsFresh } from '../workspace/import-outline'
import { Grip } from './CourseGrip'

const route = getRouteApi('/workspace/$orgId/courses/$courseId')


export function CourseOutline({ courseId }: { courseId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const outline = useQuery(sectionsQuery(courseId))
  const { owner, canEdit } = useCourseAccess(courseId)
  const [copying, setCopying] = useState(false)
  const [importing, setImporting] = useState(false)
  const [adding, setAdding] = useState<{ parent: string | null } | null>(null)
  // The row being renamed in place.
  const [renaming, setRenaming] = useState<string | null>(null)
  const sections = outline.data ?? []
  const chapters = sections.reduce((n, s) => n + (s.chapters?.length ?? 0), 0)
  const contents = sections.reduce((n, s) => n + contentCount(s), 0)
  // A stale order (another tab changed the siblings): refetch, so a retry sends the current one.
  const reorder = useMutation({
    mutationFn: ({ parent, ids }: { parent: string | null; ids: string[] }) => reorderSections(qc, courseId, parent, ids),
    onMutate: ({ parent, ids }) => {
      qc.setQueryData<Section[]>(sectionsKey(courseId), (cur) => cur && orderedSections(cur, parent, ids))
    },
    onError: () => void qc.invalidateQueries({ queryKey: sectionsKey(courseId) }),
  })
  const sectionDrag = useDragReorder(
    `sections-${courseId}`,
    sections.map((s) => s.id),
    canEdit,
    (ids) => reorder.mutate({ parent: null, ids }),
  )
  const addSection = () => setAdding(adding && adding.parent === null ? null : { parent: null })
  return (
    <section data-testid="outline" aria-labelledby="outline-title" className="mt-6 flex min-w-0 flex-col gap-4">
      <div data-testid="outline-heading" className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
        <div data-testid="outline-heading-text" className="flex flex-col gap-1">
          <h2 data-testid="outline-title" id="outline-title" className="font-display text-title-2">
            {t('courseContent.outline')}
          </h2>
          <p data-testid="outline-counts" className="text-body-sm text-fg-muted">
            {t('courseContent.sections', { count: sections.length })} · {t('courseContent.chapters', { count: chapters })} · {t('outline.contents', { count: contents })}
          </p>
        </div>
        {canEdit && (
          <div data-testid="outline-add-buttons" className="flex flex-wrap gap-2.5">
            {owner && (
              <Button testId="outline-copy" variant="secondary" onClick={() => setCopying(true)}>
                <Icon testId="outline-copy-icon" name="copy" size={16} />
                {t('copy.open')}
              </Button>
            )}
            <Button testId="outline-import" variant="secondary" onClick={() => setImporting(true)}>
              <Icon testId="outline-import-icon" name="import" size={16} />
              {t('import.open')}
            </Button>
            <Button testId="outline-add-section" aria-expanded={adding?.parent === null} onClick={addSection}>
              <Icon testId="outline-add-section-icon" name="plus" size={16} />
              {t('courseContent.addSection')}
            </Button>
          </div>
        )}
      </div>
      <p data-testid="outline-hint" className="flex items-center gap-2.5 rounded-xl bg-accent-subtle px-3.5 py-3 text-body-sm text-accent">
        <Icon testId="outline-hint-icon" name="info" size={17} className="shrink-0" />
        <span data-testid="outline-hint-text">{t(canEdit ? 'outline.pageHint' : 'outline.pageHintRead')}</span>
      </p>
      {outline.isPending ? (
        <SkeletonText testId="outline-loading" lines={4} />
      ) : outline.isError ? (
        <FormError testId="outline-error" message={t(errorMessageKey(outline.error))} />
      ) : (
        <>
          {sections.length === 0 && (
            <p data-testid="outline-empty" className="text-body-sm text-fg-muted">
              {t('outline.empty')}
            </p>
          )}
          <ol data-testid="outline-sections" className="flex flex-col gap-3.5">
            {sections.map((s, i) => (
              <li key={s.id} data-testid={`outline-section-${s.id}`} className="rounded-2xl border border-border bg-surface">
                <Row
                  courseId={courseId}
                  node={s}
                  number={i + 1}
                  index={i}
                  count={sections.length}
                  canEdit={canEdit}
                  drag={sectionDrag}
                  renaming={renaming === s.id}
                  onRename={(on) => setRenaming(on ? s.id : null)}
                  onAddChapter={() => setAdding(adding?.parent === s.id ? null : { parent: s.id })}
                  onMove={(by) => {
                    const ids = moveId(sections.map((x) => x.id), s.id, by)
                    if (ids) reorder.mutate({ parent: null, ids })
                  }}
                />
                {canEdit && adding?.parent === s.id && (
                  <div data-testid={`outline-section-${s.id}-add`} className="border-t border-border px-4 pb-3 pt-2.5 sm:ps-16">
                    <AddForm key={s.id} courseId={courseId} parent={s} onDone={() => setAdding(null)} />
                  </div>
                )}
                {(s.chapters?.length ?? 0) > 0 && (
                  <Chapters courseId={courseId} section={s} canEdit={canEdit} renaming={renaming} onRename={setRenaming} reorder={(ids) => reorder.mutate({ parent: s.id, ids })} />
                )}
              </li>
            ))}
          </ol>
        </>
      )}
      {reorder.isError && <FormError testId="outline-move-error" message={t(errorMessageKey(reorder.error, OUTLINE_ERRORS))} />}
      {canEdit && (
        <>
          {adding?.parent === null && <AddForm key="section" courseId={courseId} parent={null} onDone={() => setAdding(null)} />}
          <button
            type="button"
            data-testid="outline-add-section-ghost"
            onClick={addSection}
            className="flex min-h-14 w-full items-center justify-center gap-2.5 rounded-2xl border-[1.5px] border-dashed border-border-strong text-body font-semibold text-fg-muted hover:border-accent hover:bg-row-selected hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
          >
            <Icon testId="outline-add-section-ghost-icon" name="plus" size={17} />
            {t('outline.addSectionGhost')}
          </button>
        </>
      )}
      {importing && <ImportSectionsDialog courseId={courseId} parentId={null} onClose={() => setImporting(false)} />}
      <CopySectionsDialog courseId={courseId} open={copying} onClose={() => setCopying(false)} />
    </section>
  )
}

function Chapters({
  courseId,
  section,
  canEdit,
  renaming,
  onRename,
  reorder,
}: {
  courseId: string
  section: Section
  canEdit: boolean
  renaming: string | null
  onRename: (id: string | null) => void
  reorder: (ids: string[]) => void
}) {
  const list = section.chapters ?? []
  const ids = list.map((c) => c.id)
  const drag = useDragReorder(`chapters-${section.id}`, ids, canEdit, reorder)
  return (
    <ol data-testid={`outline-chapters-${section.id}`} className="flex flex-col border-t border-border px-2 py-1.5 sm:ps-14">
      {list.map((c, j) => (
        <li key={c.id} data-testid={`outline-chapter-${c.id}`}>
          <Row
            courseId={courseId}
            node={c}
            index={j}
            count={list.length}
            canEdit={canEdit}
            drag={drag}
            renaming={renaming === c.id}
            onRename={(on) => onRename(on ? c.id : null)}
            onMove={(by) => {
              const next = moveId(ids, c.id, by)
              if (next) reorder(next)
            }}
          />
        </li>
      ))}
    </ol>
  )
}

/** One section (a card header) or chapter (a row): grip, number, title link, facts, "Vide", rename, add a chapter, open. */
function Row({
  courseId,
  node,
  number,
  index,
  count,
  canEdit,
  drag,
  renaming,
  onRename,
  onAddChapter,
  onMove,
}: {
  courseId: string
  node: Section
  /** A section's number (a chapter has none). */
  number?: number
  index: number
  count: number
  canEdit: boolean
  drag: ReturnType<typeof useDragReorder>
  renaming: boolean
  onRename: (on: boolean) => void
  onAddChapter?: () => void
  onMove: (by: -1 | 1) => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { orgId } = route.useParams()
  const id = `outline-item-${node.id}`
  const chapter = node.parent_id !== null
  const fresh = useIsFresh(node.id)
  const total = contentCount(node)
  const chapterCount = node.chapters?.length ?? 0
  const [draft, setDraft] = useState(node.title)
  const rename = useMutation({
    mutationFn: (value: string) => renameSection(qc, courseId, node.id, value),
    onSuccess: () => onRename(false),
  })
  const commit = () => {
    const value = draft.trim()
    if (!value || value === node.title) return onRename(false)
    if (!rename.isPending) rename.mutate(value)
  }
  const meta = [chapterCount > 0 ? t('courseContent.chapters', { count: chapterCount }) : '', t('outline.contents', { count: total })].filter(Boolean).join(' · ')
  const linkParams = { orgId, courseId, sectionId: node.id }
  return (
    <div
      data-testid={id}
      {...drag.rowProps(node.id)}
      className={cn(
        'flex flex-wrap items-center gap-x-3 gap-y-2 data-[drop=after]:shadow-[0_2px_0_0_var(--color-accent)] data-[drop=before]:shadow-[0_-2px_0_0_var(--color-accent)]',
        chapter ? 'min-h-12 rounded-lg px-1 py-1.5 hover:bg-surface-muted' : 'rounded-2xl px-4 py-3.5',
        fresh && 'bg-accent-subtle',
      )}
    >
      {canEdit ? <Grip testId={`${id}-grip`} title={node.title} index={index} count={count} drag={drag.gripProps(node.id)} onMove={onMove} /> : <span data-testid={`${id}-no-grip`} className="w-1" />}
      {number !== undefined ? (
        <span data-testid={`${id}-number`} aria-hidden="true" className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-fg text-body-sm font-bold text-surface">
          {number}
        </span>
      ) : (
        <Icon testId={`${id}-chapter-icon`} name="chevronRight" size={16} mirror className="shrink-0 text-fg-muted" />
      )}
      <div data-testid={`${id}-text`} className="min-w-0 flex-1 basis-52">
        {renaming ? (
          <Input
            testId={`${id}-rename-input`}
            label={t(chapter ? 'courseContent.chapterTitle' : 'courseContent.sectionTitle')}
            value={draft}
            maxLength={200}
            autoFocus
            onChange={(e) => setDraft(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => {
              if (e.key === 'Enter') e.currentTarget.blur()
              if (e.key === 'Escape') {
                setDraft(node.title)
                onRename(false)
              }
            }}
          />
        ) : (
          <Link
            data-testid={`${id}-title`}
            to="/workspace/$orgId/courses/$courseId/sections/$sectionId"
            params={linkParams}
            dir="auto"
            className={cn('block truncate hover:text-accent hover:underline focus-visible:outline-2 focus-visible:outline-ring', chapter ? 'text-body font-medium' : 'text-title-3 font-semibold')}
          >
            {node.title}
          </Link>
        )}
        {!chapter && (
          <p data-testid={`${id}-meta`} className="mt-0.5 text-caption text-fg-muted">
            {meta}
          </p>
        )}
      </div>
      {chapter && (
        <span data-testid={`${id}-meta`} className="text-caption text-fg-muted">
          {meta}
        </span>
      )}
      {!chapter && node.items > 0 && (
        <span data-testid={`${id}-chip`} title={t('outline.items', { count: node.items })} className="inline-flex items-center gap-1.5 text-caption text-fg-muted">
          <Icon testId={`${id}-chip-icon`} name="fileText" size={16} />
          <span data-testid={`${id}-count`} className="tabular-nums">
            {node.items}
          </span>
        </span>
      )}
      {total === 0 && (
        <span data-testid={`${id}-empty`} title={t('outline.emptyTip')} className="inline-flex h-6 items-center rounded-pill bg-warning-subtle px-2.5 text-micro font-semibold text-warning-fg">
          {t('outline.emptyPill')}
        </span>
      )}
      <div data-testid={`${id}-actions`} className="flex items-center gap-1.5">
        {canEdit && <IconButton testId={`${id}-rename`} label={t('outline.renameOf', { title: node.title })} icon="pencil" onClick={() => (setDraft(node.title), onRename(true))} />}
        {canEdit && onAddChapter && <IconButton testId={`${id}-add-chapter`} label={t('outline.addChapterTo', { title: node.title })} icon="plus" onClick={onAddChapter} />}
        <Link
          data-testid={`${id}-open`}
          to="/workspace/$orgId/courses/$courseId/sections/$sectionId"
          params={linkParams}
          aria-label={t('outline.openOf', { title: node.title })}
          className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-border px-3 text-body-sm font-semibold hover:border-accent hover:bg-row-selected hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
        >
          {t('outline.open')}
          <Icon testId={`${id}-open-icon`} name="chevronRight" size={15} mirror />
        </Link>
      </div>
      {rename.isError && (
        <div data-testid={`${id}-rename-error-cell`} className="basis-full">
          <FormError testId={`${id}-error`} message={t(errorMessageKey(rename.error, OUTLINE_ERRORS))} />
        </div>
      )}
    </div>
  )
}

/** Adds a section (parent null) or a chapter of parent, last; calls onDone with its id (or null when cancelled). */
export function AddForm({ courseId, parent, onDone }: { courseId: string; parent: Section | null; onDone: (createdId: string | null) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [title, setTitle] = useState('')
  const id = parent ? 'outline-add-chapter' : 'outline-add-section'
  const add = useMutation({
    mutationFn: () => createSection(qc, courseId, title, parent?.id ?? null),
    onSuccess: (s) => onDone(s.id),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && !add.isPending) add.mutate()
  }
  return (
    <form data-testid={`${id}-form`} onSubmit={submit} className="flex flex-col gap-2 rounded-xl bg-canvas p-2.5">
      <Input
        testId={`${id}-title`}
        label={parent ? t('courseContent.newChapterIn', { title: parent.title }) : t('outline.newSection')}
        value={title}
        maxLength={200}
        autoFocus
        onChange={(e) => setTitle(e.target.value)}
      />
      <div data-testid={`${id}-actions`} className="flex gap-2">
        <Button testId={`${id}-submit`} type="submit" size="sm" disabled={!title.trim()} loading={add.isPending}>
          {t('outline.add')}
        </Button>
        <Button testId={`${id}-cancel`} variant="ghost" size="sm" onClick={() => onDone(null)}>
          {t('common.cancel')}
        </Button>
      </div>
      {add.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(add.error, OUTLINE_ERRORS))} />}
    </form>
  )
}
