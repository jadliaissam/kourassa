import { useId, type ReactNode, type RefObject } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'
import { IconButton } from './IconButton'
import { useDialog } from './useDialog'
import { useOverlay } from './useOverlay'

/**
 * Widths of the four dialog artboards: 600 (GradebookAddColumn, the default),
 * 640 (GradebookPublish), 860 (StudentsImport), 900 (QuestionGenerate),
 * each at most the viewport minus 20px a side.
 */
export type DialogSize = 'md' | 'lg' | 'xl' | '2xl'

const WIDTHS: Record<DialogSize, string> = {
  md: 'w-[min(37.5rem,calc(100%-2.5rem))]',
  lg: 'w-[min(40rem,calc(100%-2.5rem))]',
  xl: 'w-[min(53.75rem,calc(100%-2.5rem))]',
  '2xl': 'w-[min(56.25rem,calc(100%-2.5rem))]',
}

export interface DialogProps {
  /**
   * data-testid of the <dialog>; parts are `-panel`, `-header`, `-icon`,
   * `-title`, `-description`, `-close`, `-body`, `-footer`, `-footer-note`.
   */
  testId: string
  open: boolean
  onClose: () => void
  title: string
  /** Accessible name of the close button. */
  closeLabel: string
  children: ReactNode
  /** Usually action Buttons, at the end of the footer. */
  footer?: ReactNode
  /** A line at the start of the footer ("32 étudiants recevront un e-mail"). */
  footerNote?: ReactNode
  /** A line under the title (GradebookPublish, StudentsImport). */
  description?: ReactNode
  /** A 40px accent tile before the title (GradebookPublish, StudentsImport). */
  icon?: IconName
  size?: DialogSize
  /** While true (a request in flight), Esc, the backdrop and the close button do not close it. */
  busy?: boolean
  /** The element to focus once the dialog is open (else the first focusable, as browsers do). */
  initialFocus?: RefObject<HTMLElement | null>
}

/**
 * The desktop dialog of the artboards (UX0-T06; GradebookPublish,
 * GradebookAddColumn, QuestionGenerate, StudentsImport): r22, the dialog
 * shadow on the scrim, header `20px 22px 14px` with the Space Grotesk 20
 * title and a 36px close, body `0 22px 18px`, footer `14px 22px` on
 * `surface-subtle` under a divider, actions at the end.
 *
 * On the native <dialog> (inert page behind, top layer), with useOverlay:
 * focus trap, Escape, scroll lock and the focus back to the opener.
 */
export function Dialog({
  testId,
  open,
  onClose,
  title,
  closeLabel,
  children,
  footer,
  footerNote,
  description,
  icon,
  size = 'md',
  busy = false,
  initialFocus,
}: DialogProps) {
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
      // Esc while busy: the dialog stays open (a second Esc that closes it anyway is undone by useDialog).
      onCancel={(e) => {
        if (busy) e.preventDefault()
      }}
      className={cn(
        WIDTHS[size],
        'm-auto max-h-none max-w-none overflow-visible rounded-dialog border-0 bg-surface p-0 text-fg shadow-lg md:mt-12',
        'open:animate-pop-in backdrop:animate-fade-in motion-reduce:open:animate-none motion-reduce:backdrop:animate-none',
      )}
    >
      {open && (
        <div data-testid={`${testId}-panel`} className="flex max-h-[calc(100dvh-2.5rem)] flex-col overflow-hidden rounded-dialog md:max-h-[calc(100dvh-6rem)]">
          <div
            data-testid={`${testId}-header`}
            className={cn('flex gap-3 px-5.5 pt-5 pb-3.5', description ? 'items-start' : 'items-center')}
          >
            {icon && (
              <span
                data-testid={`${testId}-icon`}
                className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-accent-subtle text-accent-fg-strong"
              >
                <Icon testId={`${testId}-icon-glyph`} name={icon} size={19} />
              </span>
            )}
            <div data-testid={`${testId}-heading`} className="min-w-0 flex-1">
              <h2 data-testid={`${testId}-title`} id={titleId} className="font-display text-title-dialog text-balance">
                {title}
              </h2>
              {description && (
                <div data-testid={`${testId}-description`} id={descriptionId} className="text-body-sm text-fg-muted">
                  {description}
                </div>
              )}
            </div>
            <IconButton testId={`${testId}-close`} label={closeLabel} icon="close" size="md" disabled={busy} onClick={onClose} />
          </div>
          <div data-testid={`${testId}-body`} className="min-h-0 flex-1 overflow-y-auto px-5.5 pb-4.5">
            {children}
          </div>
          {(footer || footerNote) && (
            <div
              data-testid={`${testId}-footer`}
              className="flex flex-wrap items-center justify-end gap-2.5 border-t border-divider bg-surface-subtle px-5.5 py-3.5"
            >
              {footerNote && (
                <div data-testid={`${testId}-footer-note`} className="min-w-0 flex-1 basis-60 text-caption text-fg-muted">
                  {footerNote}
                </div>
              )}
              {footer}
            </div>
          )}
        </div>
      )}
    </dialog>
  )
}
