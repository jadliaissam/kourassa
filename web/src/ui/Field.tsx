import type { ReactNode } from 'react'
import { cn } from './cn'

/**
 * The artboards' form field (UX0-T04): the label above (13px 600 ink, 6px
 * gap), the control, then a line with the hint or the error and, at its end,
 * a character counter ("0 / 2000", 12px muted). Input, Select and Textarea
 * render through it; a custom control (a date picker, a chip group) can too.
 */
interface FieldProps {
  /** The control's test id: parts are `${testId}-field`, `-label`, `-hint`, `-error`, `-counter`. */
  testId: string
  /** The control's id (the label points at it, the hint and error ids derive from it). */
  id: string
  label: string
  hint?: string
  error?: string
  /** "12 / 2000"; shown at the end of the hint line. */
  counter?: string
  /** On the label's line, at its end (the Markdown toolbar). */
  labelEnd?: ReactNode
  className?: string
  children: ReactNode
}

export function Field({ testId, id, label, hint, error, counter, labelEnd, className, children }: FieldProps) {
  const note = error ? (
    <p data-testid={`${testId}-error`} id={`${id}-error`} className="animate-step-in text-caption text-danger-fg motion-reduce:animate-none">
      {error}
    </p>
  ) : hint ? (
    <p data-testid={`${testId}-hint`} id={`${id}-hint`} className="text-caption text-fg-muted">
      {hint}
    </p>
  ) : null
  const labelEl = (
    <label data-testid={`${testId}-label`} htmlFor={id} className="text-body-sm font-semibold text-fg">
      {label}
    </label>
  )
  return (
    <div data-testid={`${testId}-field`} className={cn('flex flex-col gap-1.5', className)}>
      {labelEnd ? (
        <div data-testid={`${testId}-label-row`} className="flex flex-wrap items-center justify-between gap-2">
          {labelEl}
          {labelEnd}
        </div>
      ) : (
        labelEl
      )}
      {children}
      {counter !== undefined ? (
        <div data-testid={`${testId}-notes`} className="flex items-start justify-between gap-3">
          {note ?? <span data-testid={`${testId}-notes-spacer`} />}
          <span data-testid={`${testId}-counter`} id={`${id}-counter`} className="shrink-0 text-caption text-fg-muted tabular-nums">
            {counter}
          </span>
        </div>
      ) : (
        note
      )}
    </div>
  )
}
