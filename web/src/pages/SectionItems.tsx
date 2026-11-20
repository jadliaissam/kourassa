// A section's or chapter's items in the course outline (M2-T03): pages (open
// the editor) and links (edited in place; they open in a new tab, without
// opener). Add, move up/down, delete after a confirmation.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { useCourseAccess } from '../workspace/course-access'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { createFileItem, createItem, deleteItem, ITEM_ERRORS, itemsKey, itemsQuery, moveItem, updateItem, type Item, type ItemKind } from '../workspace/items-api'


export function SectionItems({ courseId, sectionId }: { courseId: string; sectionId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const items = useQuery(itemsQuery(courseId, sectionId))
  const { owner, canEdit } = useCourseAccess(courseId)
  const [deleting, setDeleting] = useState<Item | null>(null)
  const remove = useMutation({
    mutationFn: (item: Item) => deleteItem(qc, courseId, item),
    onSuccess: () => setDeleting(null),
    onError: () => void qc.invalidateQueries({ queryKey: itemsKey(courseId, sectionId) }),
  })
  // One move at a time in a section: each sends the whole order, so a second
  // one built on the old list would undo the first.
  const move = useMutation({
    mutationFn: ({ item, by }: { item: Item; by: -1 | 1 }) => moveItem(qc, courseId, items.data ?? [], item.id, by),
    onError: () => void qc.invalidateQueries({ queryKey: itemsKey(courseId, sectionId) }),
  })
  const id = `items-${sectionId}`
  const list = items.data ?? []
  return (
    <div data-testid={id} className="mt-2 flex flex-col gap-2 rounded-lg bg-surface p-3">
      {items.isPending ? (
        <SkeletonText testId={`${id}-loading`} lines={2} />
      ) : items.isError ? (
        <FormError testId={`${id}-error`} message={t(errorMessageKey(items.error))} />
      ) : list.length === 0 ? (
        <p data-testid={`${id}-empty`} className="text-sm text-fg-muted">
          {t('items.empty')}
        </p>
      ) : (
        <ul data-testid={`${id}-list`} className="flex flex-col divide-y divide-border">
          {list.map((item, i) => (
            <ItemRow
              key={item.id}
              courseId={courseId}
              item={item}
              count={list.length}
              index={i}
              canEdit={canEdit}
              moving={move.isPending}
              moveError={move.variables?.item.id === item.id ? move.error : null}
              onMove={(by) => move.mutate({ item, by })}
              onDelete={() => setDeleting(item)}
            />
          ))}
        </ul>
      )}
      {canEdit && <AddItem courseId={courseId} sectionId={sectionId} owner={owner} />}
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

function ItemRow({
  courseId,
  item,
  count,
  index,
  canEdit,
  moving,
  moveError,
  onMove,
  onDelete,
}: {
  courseId: string
  item: Item
  count: number
  index: number
  canEdit: boolean
  moving: boolean
  moveError: Error | null
  onMove: (by: -1 | 1) => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const id = `item-${item.id}`
  const [editing, setEditing] = useState(false)
  const [title, setTitle] = useState(item.title)
  const [url, setUrl] = useState(item.url ?? '')
  const save = useMutation({
    mutationFn: () => updateItem(qc, courseId, item, { title, url }),
    onSuccess: () => setEditing(false),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!save.isPending) save.mutate()
  }
  const error = save.error ?? moveError
  return (
    <li data-testid={id} className="flex flex-col gap-2 py-2">
      {editing ? (
        <form data-testid={`${id}-form`} onSubmit={submit} className="grid gap-2 sm:grid-cols-[1fr_2fr_auto] sm:items-end">
          <Input testId={`${id}-title`} label={t('items.title')} value={title} maxLength={200} required onChange={(e) => setTitle(e.target.value)} />
          <Input testId={`${id}-url`} label={t('items.url')} type="url" dir="ltr" value={url} maxLength={2000} required onChange={(e) => setUrl(e.target.value)} />
          <div data-testid={`${id}-form-actions`} className="flex gap-2">
            <Button testId={`${id}-save`} type="submit" size="sm" loading={save.isPending}>
              {t('common.save')}
            </Button>
            <Button testId={`${id}-cancel`} variant="ghost" size="sm" onClick={() => setEditing(false)}>
              {t('common.cancel')}
            </Button>
          </div>
        </form>
      ) : (
        <div data-testid={`${id}-line`} className="flex items-center gap-2">
          <Icon testId={`${id}-kind`} name={item.kind === 'page' ? 'grades' : item.kind === 'file' ? 'inbox' : item.kind === 'video' ? 'play' : 'message'} className="size-4 shrink-0 text-fg-muted" />
          {item.kind === 'file' ? (
            <a data-testid={`${id}-open`} href={item.file?.url} target="_blank" rel="noopener noreferrer" dir="auto" className="min-w-0 flex-1 truncate text-sm font-medium hover:text-accent">
              {item.title}
              {item.file && (
                <span data-testid={`${id}-size`} className="ms-2 text-xs font-normal text-fg-muted" dir="ltr">
                  {t('items.sizeKb', { size: fmt.number(Math.max(1, Math.round(item.file.size / 1024))) })}
                </span>
              )}
            </a>
          ) : item.kind === 'page' || item.kind === 'video' ? (
            <Link
              data-testid={`${id}-open`}
              to="/workspace/$orgId/courses/$courseId/items/$itemId"
              params={{ orgId, courseId, itemId: item.id }}
              dir="auto"
              className="min-w-0 flex-1 truncate text-sm font-medium hover:text-accent"
            >
              {item.title}
            </Link>
          ) : (
            <a data-testid={`${id}-open`} href={item.url ?? undefined} target="_blank" rel="noopener noreferrer" dir="auto" className="min-w-0 flex-1 truncate text-sm font-medium text-accent hover:underline">
              {item.title}
            </a>
          )}
          {canEdit && (
          <div data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-0.5 pointer-coarse:gap-3">
            <Button testId={`${id}-up`} variant="ghost" size="icon" disabled={index === 0 || moving} aria-label={t('outline.up', { title: item.title })} onClick={() => onMove(-1)}>
              <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
            </Button>
            <Button
              testId={`${id}-down`}
              variant="ghost"
              size="icon"
              disabled={index === count - 1 || moving}
              aria-label={t('outline.down', { title: item.title })}
              onClick={() => onMove(1)}
            >
              <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
            </Button>
            {(item.kind === 'link' || item.kind === 'video') && (
              <Button
                testId={`${id}-edit`}
                variant="ghost"
                size="icon"
                aria-label={t('outline.renameOf', { title: item.title })}
                onClick={() => {
                  setTitle(item.title)
                  setUrl(item.url ?? '')
                  setEditing(true)
                }}
              >
                <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
              </Button>
            )}
            <Button testId={`${id}-delete`} variant="ghost" size="icon" aria-label={t('outline.deleteOf', { title: item.title })} onClick={onDelete}>
              <Icon testId={`${id}-delete-icon`} name="trash" className="size-4" />
            </Button>
          </div>
          )}
        </div>
      )}
      {error && <FormError testId={`${id}-error`} message={t(errorMessageKey(error, ITEM_ERRORS))} />}
    </li>
  )
}

/** Adds a page (title; written on its page) or a link (title and URL), last. */
/** `owner` false: no file upload (uploads to a course are its owner's). */
function AddItem({ courseId, sectionId, owner }: { courseId: string; sectionId: string; owner: boolean }) {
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
    onSuccess: () => {
      setKind(null)
      setTitle('')
      setUrl('')
      setFile(null)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && (kind !== 'file' || file) && !add.isPending) add.mutate()
  }
  if (!kind)
    return (
      <div data-testid={id} className="flex flex-wrap gap-2">
        <Button testId={`${id}-page`} variant="secondary" size="sm" onClick={() => setKind('page')}>
          <Icon testId={`${id}-page-icon`} name="plus" className="size-4" />
          {t('items.addPage')}
        </Button>
        <Button testId={`${id}-link`} variant="secondary" size="sm" onClick={() => setKind('link')}>
          <Icon testId={`${id}-link-icon`} name="plus" className="size-4" />
          {t('items.addLink')}
        </Button>
        <Button testId={`${id}-video`} variant="secondary" size="sm" onClick={() => setKind('video')}>
          <Icon testId={`${id}-video-icon`} name="plus" className="size-4" />
          {t('items.addVideo')}
        </Button>
        {owner && (
          <Button testId={`${id}-file`} variant="secondary" size="sm" onClick={() => setKind('file')}>
            <Icon testId={`${id}-file-icon`} name="plus" className="size-4" />
            {t('items.addFile')}
          </Button>
        )}
      </div>
    )
  return (
    <form data-testid={`${id}-form`} onSubmit={submit} className="grid gap-2 sm:grid-cols-[1fr_2fr_auto] sm:items-end">
      <Input testId={`${id}-title`} label={kind === 'page' ? t('items.pageTitle') : t('items.title')} value={title} maxLength={200} required autoFocus onChange={(e) => setTitle(e.target.value)} />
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
        <p data-testid={`${id}-page-hint`} className="text-sm text-fg-muted">
          {t('items.pageHint')}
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
        // Below the row, not under the address: the fields and buttons keep one baseline.
        <p data-testid={`${id}-video-hint`} id={`${id}-video-hint`} className="-mt-1 text-sm text-fg-muted sm:col-span-3">
          {t('items.videoHint')}
        </p>
      )}
      {add.isError && (
        <div data-testid={`${id}-error-cell`} className="sm:col-span-3">
          <FormError testId={`${id}-error`} message={t(errorMessageKey(add.error, ITEM_ERRORS))} />
        </div>
      )}
    </form>
  )
}
