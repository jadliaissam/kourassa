import { useId, type ComponentProps, type ReactNode } from 'react'
import { cn } from './cn'
import { Field } from './Field'
import { controlClasses, describedBy, useCounter } from './field-styles'

interface TextareaProps extends Omit<ComponentProps<'textarea'>, 'data-testid' | 'id'> {
  /** data-testid of the <textarea>; parts are `${testId}-field`, `-label`, `-hint`, `-error`, `-counter`. */
  testId: string
  label: string
  hint?: string
  error?: string
  /** Shows "n / maxLength" at the end of the hint line (needs maxLength). */
  counter?: boolean
  /** On the label's line, at its end: a MarkdownToolbar. */
  toolbar?: ReactNode
}

/** A multi-line Input: same label, hint, error and focus styles; r12 as the artboards draw it. */
export function Textarea({
  testId,
  label,
  hint,
  error,
  counter: withCounter = false,
  toolbar,
  className,
  rows = 4,
  'aria-describedby': describedByProp,
  ...rest
}: TextareaProps) {
  const id = useId()
  const { counter, onChange } = useCounter<HTMLTextAreaElement>(withCounter, rest.maxLength, rest.value, rest.defaultValue, rest.onChange)
  return (
    <Field testId={testId} id={id} label={label} hint={hint} error={error} counter={counter} labelEnd={toolbar}>
      <textarea
        {...rest}
        onChange={onChange}
        rows={rows}
        data-testid={testId}
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, describedByProp, hint, error, counter)}
        className={controlClasses(error, cn('resize-y rounded-lg py-2.5', className))}
      />
    </Field>
  )
}
