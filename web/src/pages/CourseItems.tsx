// The items of the selected section or chapter, and the tiles that add to it
// (UX6-T03): pages, files, videos and links as cards; reorder by drag and
// drop or with the keyboard; files dropped on the area become file items
// (the owner's: uploads to a course are the owner's).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type DragEvent, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useCourseAccess } from '../workspace/course-access'
import { createFileItem, createItem, deleteItem, ITEM_ERRORS, itemsKey, itemsQuery, reorderItems, type Item, type ItemKind } from '../workspace/items-api'
import { moveId } from '../workspace/reorder'
import { useDragReorder } from '../workspace/use-drag-reorder'
import { CourseItemCard } from './CourseItemCard'

const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files')

export function CourseItems({ courseId, sectionId, chapter, onCopy }: { courseId: string; sectionId: string; chapter: boolean; onCopy?: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { owner, canEdit } = useCourseAccess(courseId)
  const items = useQuery(itemsQuery(courseId, sectionId))
  const list = items.data ?? []
  // The page opened: the first one until the professor chooses (or a page is added).
  const [opened, setOpened] = useState<string | null | undefined>(undefined)
  const firstPage = list.find((i) => i.kind === 'page')?.id ?? null
  const openId = opened === undefined ? firstPage : opened
  const [deleting, setDeleting] = useState<Item | null>(null)
  const [dropping, setDropping] = useState(false)
  const [uploading, setUploading] = useState<string | null>(null)
  const [dropError, setDropError] = useState<unknown>(null)
  const remove = useMutation({
    mutationFn: (item: Item) => deleteItem(qc, courseId, item),
    onSuccess: () => setDeleting(null),
    onError: () => void qc.invalidateQueries({ queryKey: itemsKey(courseId, sectionId) }),
  })
  // Each reorder sends the whole order: the list is shown in the new order at once, and refetched if refused.
  const reorder = useMutation({
    mutationFn: (ids: string[]) => reorderItems(qc, courseId, sectionId, ids),
    onMutate: (ids) => {
      qc.setQueryData<Item[]>(itemsKey(courseId, sectionId), (cur) => cur && ids.map((id) => cur.find((i) => i.id === id)).filter((i): i is Item => !!i))
    },
    onError: () => void qc.invalidateQueries({ queryKey: itemsKey(courseId, sectionId) }),
  })
  const ids = list.map((i) => i.id)
  const drag = useDragReorder(`items-${sectionId}`, ids, canEdit, (next) => reorder.mutate(next))
  const upload = async (files: File[]) => {
    setDropError(null)
    for (const file of files) {
      setUploading(file.name)
      try {
        await createFileItem(qc, courseId, sectionId, file.name.replace(/\.[^.]+$/, '') || file.name, file)
      } catch (err) {
        setDropError(err)
        break
      }
    }
    setUploading(null)
  }
  const id = `items-${sectionId}`
  const canDrop = owner && canEdit
  return (
    <div
      data-testid={`${id}-area`}
      data-dropping={dropping || undefined}
      onDragOver={(e) => {
        if (!canDrop || !hasFiles(e)) return
        e.preventDefault()
        setDropping(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDropping(false)
      }}
      onDrop={(e) => {
        if (!canDrop || !hasFiles(e)) return
        e.preventDefault()
        setDropping(false)
        void upload(Array.from(e.dataTransfer.files))
      }}
      className="flex flex-col gap-3 rounded-2xl data-[dropping]:outline-2 data-[dropping]:outline-dashed data-[dropping]:outline-accent"
    >
      {items.isPending ? (
        <SkeletonText testId={`${id}-loading`} lines={3} />
      ) : items.isError ? (
        <FormError testId={`${id}-error`} message={t(errorMessageKey(items.error))} />
      ) : list.length === 0 ? (
        <p data-testid={`${id}-empty`} className="rounded-2xl border border-dashed border-border-strong px-4 py-6 text-center text-body-sm text-fg-muted">
          {t(canEdit ? 'courseContent.emptyEdit' : 'items.empty')}
        </p>
      ) : (
        <ul data-testid={`${id}-list`} className="flex flex-col gap-3">
          {list.map((item, i) => (
            <CourseItemCard
              key={item.id}
              courseId={courseId}
              item={item}
              index={i}
              count={list.length}
              canEdit={canEdit}
              open={openId === item.id}
              drag={drag.gripProps(item.id)}
              rowProps={drag.rowProps(item.id)}
              onToggle={() => setOpened(openId === item.id ? null : item.id)}
              onMove={(by) => {
                const next = moveId(ids, item.id, by)
                if (next) reorder.mutate(next)
              }}
              onDelete={() => setDeleting(item)}
              moveError={reorder.variables && reorder.isError ? reorder.error : null}
            />
          ))}
        </ul>
      )}
      {uploading && (
        <p data-testid={`${id}-uploading`} role="status" className="text-body-sm text-fg-muted">
          {t('courseContent.uploading', { name: uploading })}
        </p>
      )}
      {dropError !== null && <FormError testId={`${id}-drop-error`} message={t(errorMessageKey(dropError, ITEM_ERRORS))} />}
      {canEdit && <AddItems courseId={courseId} sectionId={sectionId} owner={owner} chapter={chapter} onCopy={onCopy} onCreated={(item) => item.kind === 'page' && setOpened(item.id)} />}
      <ConfirmModal
        testId={`${id}-delete`}
        open={deleting !== null}
        title={deleting ? t('items.deleteTitle', { title: deleting.title }) : ''}
        body={`${t('items.deleteBody')} ${t('items.deleteUnlocks')}`}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, ITEM_ERRORS)) : undefined}
        onConfirm={() => deleting && remove.mutate(deleting)}
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </div>
  )
}

const TILES: { kind: ItemKind; icon: IconName; owner?: boolean }[] = [
  { kind: 'page', icon: 'fileText' },
  { kind: 'file', icon: 'file', owner: true },
  { kind: 'video', icon: 'video' },
  { kind: 'link', icon: 'link' },
]

/** The tiles, then the form of the one picked: a title (and an address, or a file), added last. */
function AddItems({ courseId, sectionId, owner, chapter, onCopy, onCreated }: { courseId: string; sectionId: string; owner: boolean; chapter: boolean; onCopy?: () => void; onCreated: (item: Item) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [kind, setKind] = useState<ItemKind | null>(null)
  const [title, setTitle] = useState('')
  const [url, setUrl] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const id = `items-${sectionId}-add`
  const add = useMutation({
    mutationFn: () =>
      kind === 'file' && file
        ? createFileItem(qc, courseId, sectionId, title, file)
        : createItem(qc, courseId, sectionId, kind === 'link' || kind === 'video' ? { kind, title, url } : { kind: 'page', title }),
    onSuccess: (item) => {
      setKind(null)
      setTitle('')
      setUrl('')
      setFile(null)
      onCreated(item)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && (kind !== 'file' || file) && !add.isPending) add.mutate()
  }
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-3.5">
      <h3 data-testid={`${id}-title`} id={`${id}-title`} className="text-overline uppercase text-fg-muted">
        {t(chapter ? 'courseContent.addToChapter' : 'courseContent.addToSection')}
      </h3>
      <div data-testid={`${id}-tiles`} className="grid grid-cols-2 gap-2.5 md:grid-cols-3 xl:grid-cols-5">
        {TILES.filter((tile) => !tile.owner || owner).map((tile) => (
          <button
            key={tile.kind}
            type="button"
            data-testid={`${id}-${tile.kind}`}
            aria-pressed={kind === tile.kind}
            onClick={() => setKind(kind === tile.kind ? null : tile.kind)}
            className="flex min-h-15 flex-col items-start gap-0.5 rounded-xl border border-dashed border-border-strong px-3.5 py-2.5 text-start hover:border-accent hover:bg-row-selected focus-visible:outline-2 focus-visible:outline-ring aria-pressed:border-solid aria-pressed:border-accent aria-pressed:bg-row-selected"
          >
            <span data-testid={`${id}-${tile.kind}-label`} className="flex items-center gap-2 text-body font-semibold">
              <Icon testId={`${id}-${tile.kind}-icon`} name={tile.icon} size={17} />
              {t(`items.add${tile.kind[0]!.toUpperCase()}${tile.kind.slice(1)}` as 'items.addPage')}
            </span>
            <span data-testid={`${id}-${tile.kind}-hint`} className="text-caption text-fg-muted">
              {t(`courseContent.tile.${tile.kind}`)}
            </span>
          </button>
        ))}
        {onCopy && (
          <button
            type="button"
            data-testid={`${id}-copy`}
            onClick={onCopy}
            className="flex min-h-15 flex-col items-start gap-0.5 rounded-xl border border-dashed border-border-strong px-3.5 py-2.5 text-start hover:border-accent hover:bg-row-selected focus-visible:outline-2 focus-visible:outline-ring"
          >
            <span data-testid={`${id}-copy-label`} className="flex items-center gap-2 text-body font-semibold">
              <Icon testId={`${id}-copy-icon`} name="copy" size={17} />
              {t('copy.open')}
            </span>
            <span data-testid={`${id}-copy-hint`} className="text-caption text-fg-muted">
              {t('section.copyHint')}
            </span>
          </button>
        )}
      </div>
      {kind && (
        <form data-testid={`${id}-form`} onSubmit={submit} className="grid gap-2 sm:grid-cols-[1fr_2fr_auto] sm:items-end">
          <Input testId={`${id}-title-input`} label={kind === 'page' ? t('items.pageTitle') : t('items.title')} value={title} maxLength={200} required autoFocus onChange={(e) => setTitle(e.target.value)} />
          {kind === 'video' ? (
            <Input
              testId={`${id}-url`}
              label={t('items.videoUrl')}
              aria-describedby={`${id}-video-hint`}
              type="url"
              dir="ltr"
              placeholder="https://www.youtube.com/watch?v=…"
              value={url}
              maxLength={2000}
              required
              onChange={(e) => setUrl(e.target.value)}
            />
          ) : kind === 'link' ? (
            <Input testId={`${id}-url`} label={t('items.url')} type="url" dir="ltr" placeholder="https://" value={url} maxLength={2000} required onChange={(e) => setUrl(e.target.value)} />
          ) : kind === 'file' ? (
            <label data-testid={`${id}-file-field`} className="flex flex-col gap-1.5 text-sm font-medium">
              {t('items.file')}
              <input
                data-testid={`${id}-file-input`}
                type="file"
                className="h-10 w-full rounded-lg border border-border-strong bg-surface px-1.5 py-1 text-sm font-normal shadow-xs file:me-3 file:h-full file:rounded-md file:border-0 file:bg-surface-muted file:px-3"
                onChange={(e) => {
                  const f = e.target.files?.[0] ?? null
                  setFile(f)
                  if (f && !title.trim()) setTitle(f.name.replace(/\.[^.]+$/, ''))
                }}
              />
            </label>
          ) : (
            <p data-testid={`${id}-page-hint`} className="text-body-sm text-fg-muted">
              {t('courseContent.pageHint')}
            </p>
          )}
          <div data-testid={`${id}-actions`} className="flex gap-2">
            <Button testId={`${id}-submit`} type="submit" size="sm" disabled={!title.trim() || (kind === 'file' && !file)} loading={add.isPending}>
              {add.isPending && kind === 'file' ? t('items.uploading') : t('outline.add')}
            </Button>
            <Button testId={`${id}-cancel`} variant="ghost" size="sm" onClick={() => setKind(null)}>
              {t('common.cancel')}
            </Button>
          </div>
          {kind === 'video' && (
            <p data-testid={`${id}-video-hint`} id={`${id}-video-hint`} className="-mt-1 text-body-sm text-fg-muted sm:col-span-3">
              {t('items.videoHint')}
            </p>
          )}
          {add.isError && (
            <div data-testid={`${id}-error-cell`} className="sm:col-span-3">
              <FormError testId={`${id}-error`} message={t(errorMessageKey(add.error, ITEM_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {owner && (
        <p data-testid={`${id}-tip`} className="text-caption text-fg-muted">
          {t('courseContent.dropHint')}
        </p>
      )}
    </section>
  )
}
