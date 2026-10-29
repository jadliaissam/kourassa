import { useId, type ComponentProps } from 'react'
import { cn } from './cn'

interface InputProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-label`, `-hint`, `-error`. */
  testId: string
  label: string
  hint?: string
  error?: string
}

export function Input({ testId, label, hint, error, className, 'aria-describedby': describedByProp, ...rest }: InputProps) {
  const id = useId()
  const describedBy = [describedByProp, error ? `${id}-error` : hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined
  return (
    <div data-testid={`${testId}-field`} className="flex flex-col gap-1.5">
      <label data-testid={`${testId}-label`} htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <input
        {...rest}
        data-testid={testId}
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        className={cn(
          'h-10 w-full rounded-md border bg-surface px-3 text-sm text-fg shadow-xs placeholder:text-fg-muted',
          'disabled:cursor-not-allowed disabled:opacity-50',
          error ? 'border-danger' : 'border-border-strong',
          className,
        )}
      />
      {error ? (
        <p data-testid={`${testId}-error`} id={`${id}-error`} role="alert" className="text-sm text-danger-fg">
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
