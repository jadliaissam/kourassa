import { useEffect, useId, type ReactNode, type RefObject } from 'react'
import { Button } from './Button'
import { Icon } from './Icon'
import { useDialog } from './useDialog'

interface ModalProps {
  /** data-testid of the <dialog>; parts are `-title`, `-close`, `-body`, `-footer`. */
  testId: string
  open: boolean
  onClose: () => void
  title: string
  /** Accessible name of the close button. */
  closeLabel: string
  children: ReactNode
  /** Usually action Buttons. */
  footer?: ReactNode
  /** While true (a request in flight), Esc, the backdrop and the close button do not close it. */
  busy?: boolean
  /** The element to focus once the dialog is open (else the browser's choice: the first focusable). */
  initialFocus?: RefObject<HTMLElement | null>
}

/** A modal dialog on the native <dialog> element (focus trap and Esc come from the browser). */
export function Modal({ testId, open, onClose, title, closeLabel, children, footer, busy = false, initialFocus }: ModalProps) {
  const titleId = useId()
  const { ref, onBackdropClick, onBackdropMouseDown } = useDialog(open, onClose, busy)
  // After useDialog's showModal() (effects run in order): showModal() focuses the first focusable itself.
  useEffect(() => {
    if (open) initialFocus?.current?.focus()
  }, [open, initialFocus])
  return (
    <dialog
      ref={ref}
      data-testid={testId}
      aria-labelledby={titleId}
      onMouseDown={onBackdropMouseDown}
      onClick={onBackdropClick}
      // Esc while busy: the dialog stays open (a second Esc that closes it anyway is undone by useDialog).
      onCancel={(e) => {
        if (busy) e.preventDefault()
      }}
      className="m-auto w-[min(32rem,calc(100%-2rem))] rounded-2xl border border-border bg-surface p-0 text-fg shadow-lg open:animate-pop-in backdrop:animate-fade-in motion-reduce:open:animate-none motion-reduce:backdrop:animate-none"
    >
      {open && (
        <div data-testid={`${testId}-panel`} className="flex max-h-[85dvh] flex-col">
          <div className="flex items-center justify-between gap-4 border-b border-border px-5 py-4" data-testid={`${testId}-header`}>
            <h2 data-testid={`${testId}-title`} id={titleId} className="text-lg font-semibold">
              {title}
            </h2>
            <Button testId={`${testId}-close`} variant="ghost" size="icon" aria-label={closeLabel} disabled={busy} onClick={onClose}>
              <Icon testId={`${testId}-close-icon`} name="close" />
            </Button>
          </div>
          <div data-testid={`${testId}-body`} className="overflow-y-auto px-5 py-4">
            {children}
          </div>
          {footer && (
            <div
              data-testid={`${testId}-footer`}
              className="flex flex-wrap justify-end gap-2 border-t border-border px-5 py-3"
            >
              {footer}
            </div>
          )}
        </div>
      )}
    </dialog>
  )
}
