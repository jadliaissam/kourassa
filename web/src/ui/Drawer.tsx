import { useId, type ReactNode } from 'react'
import { Button } from './Button'
import { cn } from './cn'
import { Icon } from './Icon'
import { useDialog } from './useDialog'

interface DrawerProps {
  /** data-testid of the <dialog>; parts are `-title`, `-close`, `-body`. */
  testId: string
  open: boolean
  onClose: () => void
  title: string
  closeLabel: string
  /** Edge it sits on, in logical terms: `end` is the trailing edge (flips in RTL). */
  side?: 'start' | 'end'
  children: ReactNode
}

/** A side panel on the native <dialog> element; mirrors automatically in RTL. */
export function Drawer({ testId, open, onClose, title, closeLabel, side = 'end', children }: DrawerProps) {
  const titleId = useId()
  const { ref, onBackdropClick, onBackdropMouseDown } = useDialog(open, onClose)
  return (
    <dialog
      ref={ref}
      data-testid={testId}
      aria-labelledby={titleId}
      onMouseDown={onBackdropMouseDown}
      onClick={onBackdropClick}
      className={cn(
        'm-0 h-dvh max-h-none w-[min(22rem,100%)] max-w-none border-border bg-surface p-0 text-fg shadow-lg backdrop:animate-fade-in motion-reduce:backdrop:animate-none',
        side === 'end'
          ? 'ms-auto border-s open:animate-slide-in-end motion-reduce:open:animate-none'
          : 'me-auto border-e open:animate-slide-in-start motion-reduce:open:animate-none',
      )}
    >
      {open && (
        <div data-testid={`${testId}-panel`} className="flex h-full flex-col">
          <div data-testid={`${testId}-header`} className="flex items-center justify-between gap-4 border-b border-border px-4 py-3">
            <h2 data-testid={`${testId}-title`} id={titleId} className="text-lg font-semibold">
              {title}
            </h2>
            <Button testId={`${testId}-close`} variant="ghost" size="icon" aria-label={closeLabel} onClick={onClose}>
              <Icon testId={`${testId}-close-icon`} name="close" />
            </Button>
          </div>
          <div data-testid={`${testId}-body`} className="flex-1 overflow-y-auto p-4">
            {children}
          </div>
        </div>
      )}
    </dialog>
  )
}
