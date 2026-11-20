import { useId, type ComponentProps } from 'react'
import { cn } from './cn'

export interface SelectOption {
  value: string
  label: string
  disabled?: boolean
  /** Consecutive options with the same group sit under one <optgroup> labelled with it. */
  group?: string
}

interface SelectProps extends Omit<ComponentProps<'select'>, 'data-testid' | 'id' | 'children'> {
  /** data-testid of the <select>; options are `${testId}-option-${value}`, the placeholder `${testId}-placeholder`, plus `-field`, `-label`, `-hint`, `-error`. */
  testId: string
  label: string
  options: SelectOption[]
  /** Text of a leading empty option (shown when set). */
  placeholder?: string
  hint?: string
  error?: string
}

export function Select({
  testId,
  label,
  options,
  placeholder,
  hint,
  error,
  className,
  'aria-describedby': describedByProp,
  ...rest
}: SelectProps) {
  const id = useId()
  const describedBy = [describedByProp, error ? `${id}-error` : hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined
  return (
    <div data-testid={`${testId}-field`} className="flex flex-col gap-1.5">
      <label data-testid={`${testId}-label`} htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <select
        {...rest}
        data-testid={testId}
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        className={cn(
          'min-h-10 w-full rounded-lg border bg-surface px-3 py-1.5 text-sm text-fg shadow-xs max-sm:min-h-12 max-sm:text-base transition-[border-color,box-shadow] duration-150 ease-out focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none',
          'disabled:cursor-not-allowed disabled:opacity-50',
          // An invalid field stays red on hover and focus.
          error ? 'border-danger' : 'border-border-strong hover:border-fg-muted/40 focus-visible:border-ring',
          className,
        )}
      >
        {placeholder !== undefined && (
          <option data-testid={`${testId}-placeholder`} value="">
            {placeholder}
          </option>
        )}
        {groupOptions(options).map((g, n) =>
          g.label === undefined ? (
            g.options.map((o) => <Option key={o.value} testId={testId} option={o} />)
          ) : (
            <optgroup key={`${n}:${g.label}`} data-testid={`${testId}-group-${n}`} label={g.label}>
              {g.options.map((o) => (
                <Option key={o.value} testId={testId} option={o} />
              ))}
            </optgroup>
          ),
        )}
      </select>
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

function Option({ testId, option: o }: { testId: string; option: SelectOption }) {
  return (
    <option data-testid={`${testId}-option-${o.value}`} value={o.value} disabled={o.disabled}>
      {o.label}
    </option>
  )
}

function groupOptions(options: SelectOption[]): { label?: string; options: SelectOption[] }[] {
  const out: { label?: string; options: SelectOption[] }[] = []
  for (const o of options) {
    const last = out[out.length - 1]
    if (last && last.label === o.group) last.options.push(o)
    else out.push({ label: o.group, options: [o] })
  }
  return out
}
