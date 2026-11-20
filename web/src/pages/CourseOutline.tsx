// The course outline on the course page (M2-T02): sections and one level of
// chapters. Create, rename in place, move up/down (buttons: keyboard-
// accessible, focus kept on the moved row), delete after a confirmation.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { useCourseAccess } from '../workspace/course-access'
import { CopySectionsDialog } from './CopySectionsDialog'
import { SectionItems } from './SectionItems'
import { createSection, deleteSection, moveSection, renameSection, sectionReleasesQuery, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'outline.error.title',
  invalid_parent: 'outline.error.parent',
  too_many: 'outline.error.tooMany',
  invalid_order: 'outline.error.order',
}

export function CourseOutline({ courseId }: { courseId: string }) {
  const { t } = useI18n()
  const outline = useQuery(sectionsQuery(courseId))
  const { owner, canEdit } = useCourseAccess(courseId)
  const [deleting, setDeleting] = useState<Section | null>(null)
  const [copying, setCopying] = useState(false)
  const qc = useQueryClient()
  const toast = useToast()
  const remove = useMutation({
    mutationFn: (s: Section) => deleteSection(qc, courseId, s.id),
    onSuccess: () => {
      setDeleting(null)
      toast.push({ kind: 'success', message: t('outline.deleted') })
    },
    // Gone already (another tab) or failed: say so, and show the outline as it is.
    onError: () => void qc.invalidateQueries({ queryKey: sectionsKey(courseId) }),
  })
  const sections = outline.data ?? []
  // The classes whose students see (or will see) it: the confirmation names them.
  // Owner only: the classes are the owner's (an editor is told by a 409 when a class uses the content).
  const releasing = useQuery({ ...sectionReleasesQuery(courseId, deleting?.id ?? ''), enabled: owner && deleting !== null }).data ?? []
  const releasedIn = releasing.length > 0 ? ' ' + t('outline.deleteReleased', { classes: releasing.map((c) => `${c.title} (${c.org_name})`).join(', ') }) : ''
  return (
    <section
      data-testid="outline"
      aria-labelledby="outline-title"
      className="mt-6 flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <div data-testid="outline-heading" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="outline-heading-text" className="min-w-0 flex-1">
          <h2 data-testid="outline-title" id="outline-title" className="text-base font-semibold">
            {t('outline.title')}
          </h2>
          <p data-testid="outline-hint" className="text-sm text-fg-muted">
            {t('outline.hint')}
          </p>
        </div>
        {owner && (
          <Button testId="outline-copy" variant="secondary" size="sm" onClick={() => setCopying(true)}>
            {t('copy.open')}
          </Button>
        )}
      </div>
      {outline.isPending ? (
        <SkeletonText testId="outline-loading" lines={3} />
      ) : outline.isError ? (
        <FormError testId="outline-error" message={t(errorMessageKey(outline.error))} />
      ) : (
        <>
          {sections.length === 0 ? (
            <p data-testid="outline-empty" className="text-sm text-fg-muted">
              {t('outline.empty')}
            </p>
          ) : (
            <ol data-testid="outline-sections" className="flex flex-col gap-3">
              {sections.map((s, i) => (
                <li key={s.id} data-testid={`outline-section-${s.id}`} className="rounded-xl border border-border bg-canvas p-3">
                  <Row courseId={courseId} item={s} siblings={sections} index={i} canEdit={canEdit} onDelete={() => setDeleting(s)} />
                  {(s.chapters?.length ?? 0) > 0 && (
                    <ol data-testid={`outline-chapters-${s.id}`} className="mt-2 flex flex-col gap-1 border-s-2 border-border ps-4">
                      {s.chapters!.map((c, j) => (
                        <li key={c.id} data-testid={`outline-chapter-${c.id}`}>
                          <Row courseId={courseId} item={c} siblings={s.chapters!} index={j} canEdit={canEdit} onDelete={() => setDeleting(c)} />
                        </li>
                      ))}
                    </ol>
                  )}
                  {canEdit && <AddForm courseId={courseId} parent={s} />}
                </li>
              ))}
            </ol>
          )}
          {canEdit && <AddForm courseId={courseId} parent={null} />}
        </>
      )}
      <CopySectionsDialog courseId={courseId} open={copying} onClose={() => setCopying(false)} />
      <ConfirmModal
        testId="outline-delete"
        open={deleting !== null}
        title={deleting ? t(deleting.parent_id ? 'outline.deleteChapter' : 'outline.deleteSection', { title: deleting.title }) : ''}
        body={
          (deleting && !deleting.parent_id && (deleting.chapters?.length ?? 0) > 0
            ? t('outline.deleteBodyChapters', {
                count: deleting.chapters!.length,
              })
            : t('outline.deleteBody')) +
          releasedIn +
          ' ' +
          t('outline.deleteUnlocks')
        }
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
        error={
          remove.isError
            ? t(
                errorMessageKey(remove.error, {
                  not_found: 'outline.error.gone',
                  used_by_classes: 'outline.error.usedByClasses',
                }),
              )
            : undefined
        }
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </section>
  )
}

/** One section or chapter: its title (renamed in place), move up/down, delete. */
function Row({ courseId, item, siblings, index, canEdit, onDelete }: { courseId: string; item: Section; siblings: Section[]; index: number; canEdit: boolean; onDelete: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const id = `outline-item-${item.id}`
  const [editing, setEditing] = useState(false)
  const [title, setTitle] = useState(item.title)
  const [showItems, setShowItems] = useState(false)
  // After a move, the same button of the moved row keeps the focus.
  const focusAfter = useRef<'up' | 'down' | null>(null)
  const up = useRef<HTMLButtonElement>(null)
  const down = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    const which = focusAfter.current
    if (!which) return
    focusAfter.current = null
    const target = which === 'up' ? (index > 0 ? up.current : down.current) : index < siblings.length - 1 ? down.current : up.current
    target?.focus()
  }, [index, siblings.length])
  const move = useMutation({
    mutationFn: (by: -1 | 1) => moveSection(qc, courseId, siblings, item.id, by),
    onMutate: (by) => {
      focusAfter.current = by === -1 ? 'up' : 'down'
    },
    // A stale order (another tab changed the siblings): refetch, so a retry sends the current one.
    onError: () => {
      focusAfter.current = null
      void qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
    },
  })
  const rename = useMutation({
    mutationFn: () => renameSection(qc, courseId, item.id, title),
    onSuccess: () => setEditing(false),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!rename.isPending) rename.mutate()
  }
  const error = rename.error ?? move.error
  return (
    <div data-testid={id} className="flex flex-col gap-2">
      {editing ? (
        <form data-testid={`${id}-rename`} onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div data-testid={`${id}-rename-field`} className="min-w-48 flex-1">
            <Input
              testId={`${id}-title-input`}
              label={t('outline.rename')}
              value={title}
              maxLength={200}
              required
              autoFocus
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <Button testId={`${id}-rename-save`} type="submit" size="sm" loading={rename.isPending}>
            {t('common.save')}
          </Button>
          <Button
            testId={`${id}-rename-cancel`}
            variant="ghost"
            size="sm"
            onClick={() => {
              setEditing(false)
              setTitle(item.title)
              rename.reset()
            }}
          >
            {t('common.cancel')}
          </Button>
        </form>
      ) : (
        <div data-testid={`${id}-line`} className="flex items-center gap-2">
          <span data-testid={`${id}-title`} dir="auto" className={item.parent_id ? 'min-w-0 flex-1 text-sm' : 'min-w-0 flex-1 font-medium'}>
            {item.title}
          </span>
          <Button testId={`${id}-content`} variant="ghost" size="sm" aria-expanded={showItems} onClick={() => setShowItems((v) => !v)}>
            {t('items.toggle', { count: item.items })}
          </Button>
          {canEdit && (
          <div data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-0.5 pointer-coarse:gap-3">
            <Button
              ref={up}
              testId={`${id}-up`}
              variant="ghost"
              size="icon"
              disabled={index === 0 || move.isPending}
              aria-label={t('outline.up', { title: item.title })}
              onClick={() => move.mutate(-1)}
            >
              <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
            </Button>
            <Button
              ref={down}
              testId={`${id}-down`}
              variant="ghost"
              size="icon"
              disabled={index === siblings.length - 1 || move.isPending}
              aria-label={t('outline.down', { title: item.title })}
              onClick={() => move.mutate(1)}
            >
              <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
            </Button>
            <Button
              testId={`${id}-edit`}
              variant="ghost"
              size="icon"
              aria-label={t('outline.renameOf', { title: item.title })}
              onClick={() => {
                setTitle(item.title)
                setEditing(true)
              }}
            >
              <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
            </Button>
            <Button testId={`${id}-delete`} variant="ghost" size="icon" aria-label={t('outline.deleteOf', { title: item.title })} onClick={onDelete}>
              <Icon testId={`${id}-delete-icon`} name="trash" className="size-4" />
            </Button>
          </div>
          )}
        </div>
      )}
      {error && <FormError testId={`${id}-error`} message={t(errorMessageKey(error, ERRORS))} />}
      {showItems && <SectionItems courseId={courseId} sectionId={item.id} />}
    </div>
  )
}

/** Adds a section (parent null) or a chapter of parent, last. */
function AddForm({ courseId, parent }: { courseId: string; parent: Section | null }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [title, setTitle] = useState('')
  const id = parent ? `outline-add-chapter-${parent.id}` : 'outline-add-section'
  const add = useMutation({
    mutationFn: () => createSection(qc, courseId, title, parent?.id ?? null),
    onSuccess: () => setTitle(''),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && !add.isPending) add.mutate()
  }
  return (
    <form data-testid={id} onSubmit={submit} className={parent ? 'mt-2 flex flex-wrap items-end gap-2 ps-4' : 'flex flex-wrap items-end gap-2'}>
      <div data-testid={`${id}-field`} className="min-w-48 flex-1">
        <Input
          testId={`${id}-title`}
          label={parent ? t('outline.newChapter') : t('outline.newSection')}
          value={title}
          maxLength={200}
          onChange={(e) => setTitle(e.target.value)}
        />
      </div>
      <Button testId={`${id}-submit`} type="submit" size="sm" variant={parent ? 'secondary' : 'primary'} disabled={!title.trim()} loading={add.isPending}>
        <Icon testId={`${id}-icon`} name="plus" className="size-4" />
        {t('outline.add')}
      </Button>
      {add.isError && (
        <div data-testid={`${id}-error-cell`} className="basis-full">
          <FormError testId={`${id}-error`} message={t(errorMessageKey(add.error, ERRORS))} />
        </div>
      )}
    </form>
  )
}
