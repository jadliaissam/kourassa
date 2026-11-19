import { useId, type ComponentProps, type ReactNode } from 'react'
import { cn } from './cn'

interface InputProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-label`, `-hint`, `-error`. */
  testId: string
  label: string
  hint?: string
  error?: string
  /** A control inside the field at its inline end (PasswordInput's show/hide button); the text keeps clear of it. */
  end?: ReactNode
}

export function Input({ testId, label, hint, error, end, className, 'aria-describedby': describedByProp, ...rest }: InputProps) {
  const id = useId()
  const describedBy = [describedByProp, error ? `${id}-error` : hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined
  const field = (
    <input
      {...rest}
      data-testid={testId}
      id={id}
      aria-invalid={error ? true : undefined}
      aria-describedby={describedBy}
      className={cn(
        'min-h-10 w-full rounded-lg border bg-surface px-3 py-1.5 text-sm text-fg shadow-xs max-sm:min-h-12 max-sm:text-base transition-[border-color,box-shadow] duration-150 ease-out focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none placeholder:text-fg-muted',
        'disabled:cursor-not-allowed disabled:opacity-50',
        // An invalid field stays red on hover and focus.
        error ? 'border-danger' : 'border-border-strong hover:border-fg-muted/40 focus-visible:border-ring',
        end != null && 'pe-12',
        className,
      )}
    />
  )
  return (
    <div data-testid={`${testId}-field`} className="flex flex-col gap-1.5">
      <label data-testid={`${testId}-label`} htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      {end != null ? (
        // The field's own direction (a password is dir="ltr" in Arabic too), so its end padding and the control sit on the same side.
        <div data-testid={`${testId}-control`} dir={rest.dir} className="relative flex">
          {field}
          <div data-testid={`${testId}-end`} className="absolute inset-y-0 end-0 flex items-center pe-1">
            {end}
          </div>
        </div>
      ) : (
        field
      )}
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
