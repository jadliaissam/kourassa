import { useId, type ReactNode, type RefObject } from 'react'
import { cn } from './cn'
import { IconButton } from './IconButton'
import { useDialog } from './useDialog'
import { useOverlay } from './useOverlay'

interface BottomSheetProps {
  /**
   * data-testid of the <dialog>; parts are `-panel`, `-grabber`, `-header`,
   * `-leading`, `-title`, `-description`, `-close`, `-body`, `-footer`.
   */
  testId: string
  open: boolean
  onClose: () => void
  title: string
  /** Accessible name of the close button (always shown: no swipe is needed to close). */
  closeLabel: string
  children: ReactNode
  /** Before the title: an avatar (MobileStudentActions) or an icon tile (MobileReport). */
  leading?: ReactNode
  /** A line under the header (MobileReport's privacy note). */
  description?: ReactNode
  /** Under the body: the sheet's actions, usually `lg` Buttons. */
  footer?: ReactNode
  /** While true, Esc, the scrim and the close button do not close it. */
  busy?: boolean
  initialFocus?: RefObject<HTMLElement | null>
}

/**
 * The phone dialog of the artboards (UX0-T06; MobileSections, MobileSlot,
 * MobileReport, MobileStudentActions): a white sheet on the scrim, r24 top
 * corners, padding `8px 18px 28px` (+ the device's bottom safe area), a
 * 40x5 grabber (decorative: no swipe gesture), the Space Grotesk 18 title
 * and a 44px close button. The body scrolls when it is taller than the
 * screen. From 768px it stays at the bottom, 32rem wide and centered.
 *
 * Same modal behaviour as Dialog (native <dialog> + useOverlay): inert page,
 * focus trap, Escape, scroll lock, focus back to the opener.
 */
export function BottomSheet({ testId, open, onClose, title, closeLabel, children, leading, description, footer, busy = false, initialFocus }: BottomSheetProps) {
  const titleId = useId()
  const descriptionId = useId()
  const { ref, onBackdropClick, onBackdropMouseDown } = useDialog(open, onClose, busy)
  const onKeyDown = useOverlay(ref, { open, onClose, busy, initialFocus })
  return (
    <dialog
      ref={ref}
      data-testid={testId}
      aria-modal="true"
      aria-labelledby={titleId}
      aria-describedby={description ? descriptionId : undefined}
      onMouseDown={onBackdropMouseDown}
      onClick={onBackdropClick}
      onKeyDown={onKeyDown}
      onCancel={(e) => {
        if (busy) e.preventDefault()
      }}
      className={cn(
        'mx-auto mt-auto mb-0 max-h-none w-full max-w-full overflow-visible rounded-t-sheet border-0 bg-surface p-0 text-fg shadow-lg md:max-w-lg',
        'open:animate-sheet-in backdrop:animate-fade-in motion-reduce:open:animate-none motion-reduce:backdrop:animate-none',
      )}
    >
      {open && (
        <div
          data-testid={`${testId}-panel`}
          className="flex max-h-[calc(100dvh-2.5rem)] flex-col px-4.5 pt-2 pb-[max(1.75rem,env(safe-area-inset-bottom))]"
        >
          <div data-testid={`${testId}-grabber`} aria-hidden="true" className="mx-auto h-1.25 w-10 shrink-0 rounded-pill bg-border-strong" />
          <div data-testid={`${testId}-header`} className={cn('flex items-center gap-3', leading ? 'mt-3.5' : 'mt-2.5')}>
            {leading && (
              <div data-testid={`${testId}-leading`} className="flex shrink-0">
                {leading}
              </div>
            )}
            <h2 data-testid={`${testId}-title`} id={titleId} className="min-w-0 flex-1 font-display text-title-3">
              {title}
            </h2>
            <IconButton testId={`${testId}-close`} label={closeLabel} icon="close" size="lg" disabled={busy} onClick={onClose} />
          </div>
          {description && (
            <div data-testid={`${testId}-description`} id={descriptionId} className="mt-2 mb-1.5 text-body-sm text-fg-muted">
              {description}
            </div>
          )}
          <div data-testid={`${testId}-body`} className="-mx-4.5 mt-2 min-h-0 flex-1 overflow-y-auto px-4.5">
            {children}
          </div>
          {footer && (
            <div data-testid={`${testId}-footer`} className="mt-4 flex gap-2">
              {footer}
            </div>
          )}
        </div>
      )}
    </dialog>
  )
}
