import { useId, type ComponentProps } from 'react'
import { cn } from './cn'

interface CheckboxProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id' | 'type' | 'children'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-label`, `-hint`. */
  testId: string
  label: string
  hint?: string
}

export function Checkbox({ testId, label, hint, className, 'aria-describedby': describedByProp, ...rest }: CheckboxProps) {
  const id = useId()
  return (
    <div data-testid={`${testId}-field`} className="flex items-start gap-2.5">
      <input
        {...rest}
        data-testid={testId}
        id={id}
        type="checkbox"
        aria-describedby={[describedByProp, hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined}
        className={cn('mt-0.5 size-4 shrink-0 rounded-sm accent-brand transition-transform duration-150 motion-safe:active:scale-90 disabled:opacity-50 motion-reduce:transition-none', className)}
      />
      <div data-testid={`${testId}-text`} className="flex flex-col gap-0.5">
        <label data-testid={`${testId}-label`} htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
        {hint && (
          <p data-testid={`${testId}-hint`} id={`${id}-hint`} className="text-sm text-fg-muted">
            {hint}
          </p>
        )}
      </div>
    </div>
  )
}
