// The grip of a row of the course content (UX6-T03): drag it with the mouse,
// or focus it and press the arrow up or down; the focus stays on the row
// that moved (it is re-created when the list re-orders). On a phone (UX6-T04)
// there is no dragging: two buttons move the row up or down.
import { useEffect, useRef, type DragEvent, type KeyboardEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { useIsPhone } from '../ui/useIsPhone'

export interface GripDrag {
  draggable: boolean
  onDragStart: (e: DragEvent<HTMLElement>) => void
  onDragEnd: () => void
}

export function Grip({ testId, title, index, count, drag, onMove, className }: { testId: string; title: string; index: number; count: number; drag: GripDrag; onMove: (by: -1 | 1) => void; className?: string }) {
  const { t } = useI18n()
  const phone = useIsPhone()
  const ref = useRef<HTMLSpanElement>(null)
  const keep = useRef(false)
  useEffect(() => {
    if (!keep.current) return
    keep.current = false
    ref.current?.focus()
  }, [index])
  const key = (e: KeyboardEvent) => {
    const by = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
    if (!by) return
    e.preventDefault()
    if (index + by < 0 || index + by >= count) return
    keep.current = true
    onMove(by)
  }
  if (phone) {
    return (
      <span data-testid={testId} className={cn('flex shrink-0 flex-col', className)}>
        <IconButton testId={`${testId}-up`} size="sm" label={t('courseContent.moveUp', { title })} icon="chevronUp" iconSize={16} disabled={index <= 0} onClick={() => onMove(-1)} />
        <IconButton testId={`${testId}-down`} size="sm" label={t('courseContent.moveDown', { title })} icon="chevronDown" iconSize={16} disabled={index >= count - 1} onClick={() => onMove(1)} />
      </span>
    )
  }
  return (
    <span
      ref={ref}
      data-testid={testId}
      role="button"
      tabIndex={0}
      aria-label={t('courseContent.grip', { title })}
      aria-keyshortcuts="ArrowUp ArrowDown"
      {...drag}
      onKeyDown={key}
      className={cn('flex size-6 shrink-0 cursor-grab touch-none items-center justify-center rounded-md text-fg-muted hover:bg-surface-muted hover:text-fg focus-visible:outline-2 focus-visible:outline-ring active:cursor-grabbing', className)}
    >
      <Icon testId={`${testId}-icon`} name="grip" size={14} />
    </span>
  )
}
