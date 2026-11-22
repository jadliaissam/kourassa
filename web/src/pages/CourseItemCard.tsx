// One item of a chapter as a card (UX6-T03): the grip, a tile for its kind, its
// title and a line of facts, edit and delete. A page opens its editor inside
// the card, a video its player; a link or a video is edited in place, a file
// is only renamed by replacing it. Links open in a new tab, without opener.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { VideoEmbed } from '../ui/VideoEmbed'
import { ITEM_ERRORS, updateItem, type Item, type ItemKind } from '../workspace/items-api'
import { Grip, type GripDrag } from './CourseGrip'
import { CoursePageEditor } from './CoursePageEditor'

const KINDS: Record<ItemKind, { icon: IconName; tile: string }> = {
  page: { icon: 'fileText', tile: 'bg-accent-subtle text-accent' },
  file: { icon: 'file', tile: 'bg-danger-subtle text-danger' },
  video: { icon: 'video', tile: 'bg-avatar-peach text-avatar-peach-fg' },
  link: { icon: 'link', tile: 'bg-cyan-subtle text-cyan-fg' },
}

const host = (url: string | null) => {
  try {
    return new URL(url ?? '').hostname.replace(/^www\./, '')
  } catch {
    return ''
  }
}

export function CourseItemCard({
  courseId,
  item,
  index,
  count,
  canEdit,
  open,
  drag,
  rowProps,
  onToggle,
  onMove,
  onDelete,
  moveError,
}: {
  courseId: string
  item: Item
  index: number
  count: number
  canEdit: boolean
  open: boolean
  drag: GripDrag
  rowProps: Record<string, unknown>
  onToggle: () => void
  onMove: (by: -1 | 1) => void
  onDelete: () => void
  moveError: Error | null
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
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
  const kind = KINDS[item.kind]
  const size = item.file ? (item.file.size >= 1024 * 1024 ? t('courseContent.sizeMb', { size: fmt.decimal(item.file.size / 1024 / 1024, 1) }) : t('items.sizeKb', { size: fmt.number(Math.max(1, Math.round(item.file.size / 1024))) })) : ''
  const facts = [
    t(`courseContent.kind.${item.kind}`),
    ...(item.kind === 'page' ? [t('courseContent.modified', { when: fmt.relative(item.updated_at) })] : []),
    ...(item.kind === 'file' ? [size, t('courseContent.downloadable')] : []),
    ...(item.kind === 'video' ? [host(item.url)] : []),
    ...(item.kind === 'link' ? [host(item.url), t('courseContent.newTab')] : []),
  ].filter(Boolean)
  const titleClass = 'min-w-0 truncate text-start text-body font-semibold'
  const error = save.error ?? moveError
  return (
    <li
      data-testid={id}
      data-kind={item.kind}
      {...rowProps}
      className={cn(
        'flex flex-col gap-3 rounded-2xl border bg-surface p-3.5 data-[drop=after]:shadow-[0_2px_0_0_var(--color-accent)] data-[drop=before]:shadow-[0_-2px_0_0_var(--color-accent)]',
        open ? 'border-2 border-accent' : 'border-border',
      )}
    >
      <div data-testid={`${id}-line`} className="flex items-center gap-2.5">
        {canEdit && <Grip testId={`${id}-grip`} title={item.title} index={index} count={count} drag={drag} onMove={onMove} />}
        <span data-testid={`${id}-kind`} aria-hidden="true" className={cn('flex size-10 shrink-0 items-center justify-center rounded-xl', kind.tile)}>
          <Icon testId={`${id}-kind-icon`} name={kind.icon} size={20} />
        </span>
        <div data-testid={`${id}-text`} className="flex min-w-0 flex-1 flex-col">
          {item.kind === 'file' ? (
            <a data-testid={`${id}-open`} href={item.file?.url} target="_blank" rel="noopener noreferrer" dir="auto" className={cn(titleClass, 'hover:text-accent')}>
              {item.title}
            </a>
          ) : item.kind === 'link' ? (
            <a data-testid={`${id}-open`} href={item.url ?? undefined} target="_blank" rel="noopener noreferrer" dir="auto" className={cn(titleClass, 'text-accent hover:underline')}>
              {item.title}
            </a>
          ) : (
            <button type="button" data-testid={`${id}-open`} aria-expanded={open} dir="auto" onClick={onToggle} className={cn(titleClass, 'hover:text-accent')}>
              {item.title}
            </button>
          )}
          <span data-testid={`${id}-facts`} className="truncate text-caption text-fg-muted">
            {facts.join(' · ')}
          </span>
        </div>
        {canEdit && item.kind !== 'file' && (
          <IconButton
            testId={`${id}-edit`}
            label={t('courseContent.editItem', { title: item.title })}
            icon="pencil"
            aria-pressed={item.kind === 'page' ? open : editing}
            onClick={() => {
              if (item.kind === 'page') return onToggle()
              setTitle(item.title)
              setUrl(item.url ?? '')
              setEditing((v) => !v)
            }}
          />
        )}
        {canEdit && <IconButton testId={`${id}-delete`} label={t('outline.deleteOf', { title: item.title })} icon="trash" onClick={onDelete} />}
      </div>
      {editing && (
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
      )}
      {error && <FormError testId={`${id}-error`} message={t(errorMessageKey(error, ITEM_ERRORS))} />}
      {open && item.kind === 'page' && <CoursePageEditor courseId={courseId} item={item} />}
      {open && item.kind === 'video' && item.url && <VideoEmbed testId={`${id}-video`} src={item.url} title={item.title} className="max-w-3xl" />}
    </li>
  )
}
