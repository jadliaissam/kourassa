import { useId, type ReactNode } from 'react'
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
}

/** A modal dialog on the native <dialog> element (focus trap and Esc come from the browser). */
export function Modal({ testId, open, onClose, title, closeLabel, children, footer }: ModalProps) {
  const titleId = useId()
  const { ref, onBackdropClick, onBackdropMouseDown } = useDialog(open, onClose)
  return (
    <dialog
      ref={ref}
      data-testid={testId}
      aria-labelledby={titleId}
      onMouseDown={onBackdropMouseDown}
      onClick={onBackdropClick}
      className="m-auto w-[min(32rem,calc(100%-2rem))] rounded-2xl border border-border bg-surface p-0 text-fg shadow-lg open:animate-pop-in backdrop:animate-fade-in motion-reduce:open:animate-none motion-reduce:backdrop:animate-none"
    >
      {open && (
        <div data-testid={`${testId}-panel`} className="flex max-h-[85dvh] flex-col">
          <div className="flex items-center justify-between gap-4 border-b border-border px-5 py-4" data-testid={`${testId}-header`}>
            <h2 data-testid={`${testId}-title`} id={titleId} className="text-lg font-semibold">
              {title}
            </h2>
            <Button testId={`${testId}-close`} variant="ghost" size="icon" aria-label={closeLabel} onClick={onClose}>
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
