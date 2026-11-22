// The grip of a row of the course content (UX6-T03): drag it with the mouse,
// or focus it and press the arrow up or down; the focus stays on the row
// that moved (it is re-created when the list re-orders).
import { useEffect, useRef, type DragEvent, type KeyboardEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'

export interface GripDrag {
  draggable: boolean
  onDragStart: (e: DragEvent<HTMLElement>) => void
  onDragEnd: () => void
}

export function Grip({ testId, title, index, count, drag, onMove, className }: { testId: string; title: string; index: number; count: number; drag: GripDrag; onMove: (by: -1 | 1) => void; className?: string }) {
  const { t } = useI18n()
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
