import { useId, type ComponentProps } from 'react'
import { cn } from './cn'
import { Field } from './Field'
import { controlClasses, describedBy } from './field-styles'
import { Icon } from './Icon'

export interface SelectOption {
  value: string
  label: string
  disabled?: boolean
  /** Consecutive options with the same group sit under one <optgroup> labelled with it. */
  group?: string
}

interface SelectProps extends Omit<ComponentProps<'select'>, 'data-testid' | 'id' | 'children'> {
  /** data-testid of the <select>; options are `${testId}-option-${value}`, the placeholder `${testId}-placeholder`, plus `-field`, `-label`, `-hint`, `-error`, `-chevron`. */
  testId: string
  label: string
  options: SelectOption[]
  /** Text of a leading empty option (shown when set). */
  placeholder?: string
  hint?: string
  error?: string
  /**
   * `field` (default): a 42px field under its label. `chip`: the artboards'
   * 34px pill filter ("Groupe : tous"); its label is for assistive tech only,
   * so the option texts carry the context.
   */
  variant?: 'field' | 'chip'
}

export function Select({
  testId,
  label,
  options,
  placeholder,
  hint,
  error,
  variant = 'field',
  className,
  'aria-describedby': describedByProp,
  ...rest
}: SelectProps) {
  const id = useId()
  const chip = variant === 'chip'
  const control = (
    <div data-testid={`${testId}-control`} className={cn('relative', chip ? 'inline-flex' : 'flex')}>
      <select
        {...rest}
        data-testid={testId}
        id={id}
        aria-label={chip ? label : undefined}
        aria-invalid={error ? true : undefined}
        aria-describedby={chip ? describedByProp : describedBy(id, describedByProp, hint, error)}
        // A native <select> renders no ::before, so it cannot take the buttons'
        // invisible 48px touch area (TOUCH_TARGET): on touch screens the chip
        // itself grows to 44px instead. 16px text on phones keeps iOS from
        // zooming on focus, as in the other fields.
        className={
          chip
            ? cn(
                'min-h-8.5 cursor-pointer appearance-none rounded-pill border border-border-input bg-surface ps-3 pe-8 text-body-sm font-medium text-fg hover:border-border-strong pointer-coarse:min-h-11 max-sm:text-base',
                'transition-[border-color,box-shadow] duration-150 ease-out focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none',
                'disabled:cursor-not-allowed disabled:opacity-60',
                className,
              )
            : controlClasses(error, cn('min-h-10.5 cursor-pointer appearance-none py-1.5 pe-9 max-sm:min-h-12', className))
        }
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
      <Icon
        testId={`${testId}-chevron`}
        name="chevronDown"
        size={chip ? 14 : 16}
        className={cn('pointer-events-none absolute top-1/2 -translate-y-1/2 text-fg-muted', chip ? 'end-3' : 'end-3.5')}
      />
    </div>
  )
  if (chip) return control
  return (
    <Field testId={testId} id={id} label={label} hint={hint} error={error}>
      {control}
    </Field>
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
