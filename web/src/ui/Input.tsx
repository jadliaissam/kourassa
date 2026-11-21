import { useId, type ComponentProps, type ReactNode } from 'react'
import { cn } from './cn'
import { Field } from './Field'
import { controlClasses, describedBy, useCounter } from './field-styles'

interface InputProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-label`, `-hint`, `-error`, `-counter`. */
  testId: string
  label: string
  hint?: string
  error?: string
  /** A control inside the field at its inline end (PasswordInput's show/hide button); the text keeps clear of it. */
  end?: ReactNode
  /** Shows "n / maxLength" at the end of the hint line (needs maxLength). */
  counter?: boolean
}

/** A labelled text field, 42px tall (design-spec §2 Input / Field). */
export function Input({
  testId,
  label,
  hint,
  error,
  end,
  counter: withCounter = false,
  className,
  'aria-describedby': describedByProp,
  ...rest
}: InputProps) {
  const id = useId()
  const { counter, onChange } = useCounter<HTMLInputElement>(withCounter, rest.maxLength, rest.value, rest.defaultValue, rest.onChange)
  const field = (
    <input
      {...rest}
      onChange={onChange}
      data-testid={testId}
      id={id}
      aria-invalid={error ? true : undefined}
      aria-describedby={describedBy(id, describedByProp, hint, error, counter)}
      className={controlClasses(error, cn('min-h-10.5 py-1.5 max-sm:min-h-12', end != null && 'pe-12', className))}
    />
  )
  return (
    <Field testId={testId} id={id} label={label} hint={hint} error={error} counter={counter}>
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
    </Field>
  )
}
