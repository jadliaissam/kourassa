import { useId, type ComponentProps } from 'react'
import { cn } from './cn'

interface TextareaProps extends Omit<ComponentProps<'textarea'>, 'data-testid' | 'id'> {
  /** data-testid of the <textarea>; parts are `${testId}-field`, `-label`, `-hint`, `-error`. */
  testId: string
  label: string
  hint?: string
  error?: string
}

/** A multi-line Input: same label, hint, error and focus styles. */
export function Textarea({ testId, label, hint, error, className, rows = 4, 'aria-describedby': describedByProp, ...rest }: TextareaProps) {
  const id = useId()
  const describedBy = [describedByProp, error ? `${id}-error` : hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined
  return (
    <div data-testid={`${testId}-field`} className="flex flex-col gap-1.5">
      <label data-testid={`${testId}-label`} htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <textarea
        {...rest}
        rows={rows}
        data-testid={testId}
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        className={cn(
          'w-full resize-y rounded-lg border bg-surface px-3 py-2 text-sm text-fg max-sm:text-base shadow-xs transition-[border-color,box-shadow] duration-150 ease-out focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none placeholder:text-fg-muted',
          'disabled:cursor-not-allowed disabled:opacity-50',
          error ? 'border-danger' : 'border-border-strong hover:border-fg-muted/40 focus-visible:border-ring',
          className,
        )}
      />
      {error ? (
        <p data-testid={`${testId}-error`} id={`${id}-error`} className="animate-step-in text-sm text-danger-fg motion-reduce:animate-none">
          {error}
        </p>
      ) : hint ? (
        <p data-testid={`${testId}-hint`} id={`${id}-hint`} className="text-sm text-fg-muted">
          {hint}
        </p>
      ) : null}
    </div>
  )
}
