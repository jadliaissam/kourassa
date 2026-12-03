// The outline panel of the course content editor (UX6-T03, CourseContent):
// the sections with their chapters (one level), the item count of each, one
// selected at a time. Reorder by drag and drop or with the keyboard on the
// grip (inside one list: sections together, the chapters of a section
// together), add a section or a chapter, copy from another course. Renaming
// and deleting are on the selected one, in the chapter editor.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { flattenOutline, OUTLINE_ERRORS } from '../workspace/outline'
import { moveId } from '../workspace/reorder'
import { useCourseAccess } from '../workspace/course-access'
import { useDragReorder } from '../workspace/use-drag-reorder'
import { createSection, orderedSections, reorderSections, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'
import { CopySectionsDialog } from './CopySectionsDialog'
import { ImportSectionsDialog } from './ImportSectionsDialog'
import { useIsFresh } from '../workspace/import-outline'
import { Grip } from './CourseGrip'

/** `bare`: inside the phone's outline sheet, which draws the frame. */
export function CourseOutline({ courseId, selectedId, onSelect, bare = false }: { courseId: string; selectedId: string | null; onSelect: (id: string) => void; bare?: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const outline = useQuery(sectionsQuery(courseId))
  const { owner, canEdit } = useCourseAccess(courseId)
  const [copying, setCopying] = useState(false)
  const [importing, setImporting] = useState(false)
  const [adding, setAdding] = useState<'section' | 'chapter' | null>(null)
  const sections = outline.data ?? []
  const chapters = sections.reduce((n, s) => n + (s.chapters?.length ?? 0), 0)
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
  // The chapter form adds to the section of the selection.
  const selected = flattenOutline(sections).find((n) => n.section.id === selectedId)
  const chapterParent = selected ? (selected.parent ?? selected.section) : sections[0]
  return (
    <aside
      data-testid="outline"
      aria-labelledby="outline-title"
      className={cn('flex min-w-0 flex-col gap-3 self-start', !bare && 'rounded-3xl border border-border bg-surface p-3.5 max-md:rounded-2xl')}
    >
      <div data-testid="outline-heading" className="flex flex-wrap items-baseline justify-between gap-x-3 px-1.5 pt-1">
        <h2 data-testid="outline-title" id="outline-title" className={cn('font-display text-title-3', bare && 'sr-only')}>
          {t('courseContent.outline')}
        </h2>
        <span data-testid="outline-counts" className="text-caption text-fg-muted">
          {t('courseContent.sections', { count: sections.length })} · {t('courseContent.chapters', { count: chapters })}
        </span>
      </div>
      {outline.isPending ? (
        <SkeletonText testId="outline-loading" lines={4} />
      ) : outline.isError ? (
        <FormError testId="outline-error" message={t(errorMessageKey(outline.error))} />
      ) : sections.length === 0 ? (
        <p data-testid="outline-empty" className="px-1.5 text-body-sm text-fg-muted">
          {t('outline.empty')}
        </p>
      ) : (
        <ol data-testid="outline-sections" className="flex flex-col gap-0.5">
          {sections.map((s, i) => (
            <li key={s.id} data-testid={`outline-section-${s.id}`}>
              <Row
                courseId={courseId}
                node={s}
                label={`${i + 1}`}
                index={i}
                count={sections.length}
                selected={selectedId === s.id}
                canEdit={canEdit}
                drag={sectionDrag}
                onSelect={() => onSelect(s.id)}
                onMove={(by) => {
                  const ids = moveId(sections.map((x) => x.id), s.id, by)
                  if (ids) reorder.mutate({ parent: null, ids })
                }}
              />
              {(s.chapters?.length ?? 0) > 0 && <Chapters courseId={courseId} section={s} selectedId={selectedId} canEdit={canEdit} onSelect={onSelect} reorder={(ids) => reorder.mutate({ parent: s.id, ids })} />}
            </li>
          ))}
        </ol>
      )}
      {reorder.isError && <FormError testId="outline-move-error" message={t(errorMessageKey(reorder.error, OUTLINE_ERRORS))} />}
      {canEdit && (
        <>
          <div data-testid="outline-add-buttons" className="flex flex-wrap gap-2 px-1">
            <Button testId="outline-add-section" variant="secondary" size="sm" aria-expanded={adding === 'section'} onClick={() => setAdding(adding === 'section' ? null : 'section')}>
              <Icon testId="outline-add-section-icon" name="plus" size={15} />
              {t('courseContent.addSection')}
            </Button>
            <Button
              testId="outline-add-chapter"
              variant="secondary"
              size="sm"
              disabled={sections.length === 0}
              aria-expanded={adding === 'chapter'}
              onClick={() => setAdding(adding === 'chapter' ? null : 'chapter')}
            >
              <Icon testId="outline-add-chapter-icon" name="plus" size={15} />
              {t('courseContent.addChapter')}
            </Button>
            <Button testId="outline-import" variant="secondary" size="sm" onClick={() => setImporting(true)}>
              {t('import.open')}
            </Button>
          </div>
          {adding && (
            <AddForm
              key={adding}
              courseId={courseId}
              parent={adding === 'chapter' ? (chapterParent ?? null) : null}
              onDone={(created) => {
                setAdding(null)
                if (created) onSelect(created)
              }}
            />
          )}
        </>
      )}
      {owner && (
        <button
          type="button"
          data-testid="outline-copy"
          onClick={() => setCopying(true)}
          className="flex min-h-9 items-center gap-2 self-start rounded-md px-1.5 text-body-sm font-medium text-link hover:text-link-hover focus-visible:outline-2 focus-visible:outline-ring"
        >
          <Icon testId="outline-copy-icon" name="copy" size={15} />
          {t('copy.open')}
        </button>
      )}
      {importing && <ImportSectionsDialog courseId={courseId} parentId={null} onClose={() => setImporting(false)} />}
      <CopySectionsDialog courseId={courseId} open={copying} onClose={() => setCopying(false)} />
    </aside>
  )
}

function Chapters({
  courseId,
  section,
  selectedId,
  canEdit,
  onSelect,
  reorder,
}: {
  courseId: string
  section: Section
  selectedId: string | null
  canEdit: boolean
  onSelect: (id: string) => void
  reorder: (ids: string[]) => void
}) {
  const list = section.chapters ?? []
  const ids = list.map((c) => c.id)
  const drag = useDragReorder(`chapters-${section.id}`, ids, canEdit, reorder)
  return (
    <ol data-testid={`outline-chapters-${section.id}`} className="flex flex-col gap-0.5">
      {list.map((c, j) => (
        <li key={c.id} data-testid={`outline-chapter-${c.id}`}>
          <Row
            courseId={courseId}
            node={c}
            index={j}
            count={list.length}
            selected={selectedId === c.id}
            canEdit={canEdit}
            drag={drag}
            onSelect={() => onSelect(c.id)}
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

/** One section or chapter: the grip, its title (selects it) and how many items it holds. */
function Row({
  node,
  label,
  index,
  count,
  selected,
  canEdit,
  drag,
  onSelect,
  onMove,
}: {
  courseId: string
  node: Section
  /** A section's number, shown before its title. */
  label?: string
  index: number
  count: number
  selected: boolean
  canEdit: boolean
  drag: ReturnType<typeof useDragReorder>
  onSelect: () => void
  onMove: (by: -1 | 1) => void
}) {
  const id = `outline-item-${node.id}`
  const fresh = useIsFresh(node.id)
  return (
    <div
      data-testid={id}
      {...drag.rowProps(node.id)}
      className={cn(
        'flex min-h-9.5 items-center gap-1 rounded-lg ps-1 pe-1.5 data-[drop=after]:shadow-[0_2px_0_0_var(--color-accent)] data-[drop=before]:shadow-[0_-2px_0_0_var(--color-accent)]',
        node.parent_id && 'ms-3.5',
        selected ? 'bg-row-selected text-accent' : fresh ? 'bg-accent-subtle' : 'hover:bg-surface-muted',
      )}
    >
      {canEdit ? <Grip testId={`${id}-grip`} title={node.title} index={index} count={count} drag={drag.gripProps(node.id)} onMove={onMove} /> : <span data-testid={`${id}-no-grip`} className="w-1" />}
      <button
        type="button"
        data-testid={`${id}-select`}
        aria-current={selected ? 'true' : undefined}
        onClick={onSelect}
        className={cn('flex min-h-9 min-w-0 flex-1 items-center gap-1.5 rounded-md text-start text-body-sm focus-visible:outline-2 focus-visible:outline-ring', node.parent_id ? 'font-medium' : 'font-semibold')}
      >
        {label && (
          <span data-testid={`${id}-number`} className="shrink-0">
            {label} ·
          </span>
        )}
        <span data-testid={`${id}-title`} dir="auto" className="min-w-0 flex-1 truncate">
          {node.title}
        </span>
      </button>
      <span data-testid={`${id}-count`} className={cn('shrink-0 text-caption tabular-nums', selected ? 'text-accent' : 'text-fg-muted')}>
        {node.items}
      </span>
    </div>
  )
}

/** Adds a section (parent null) or a chapter of parent, last; calls onDone with its id (or null when cancelled). */
function AddForm({ courseId, parent, onDone }: { courseId: string; parent: Section | null; onDone: (createdId: string | null) => void }) {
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
