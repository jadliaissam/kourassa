import { useId, type ComponentProps } from 'react'
import { cn } from './cn'

interface CheckboxProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id' | 'type' | 'children'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-text`, `-label`, `-hint`. */
  testId: string
  label: string
  hint?: string
}

/**
 * The artboards' checkbox and radio: the native 18px control in the accent
 * (`accent-color`, 41 of the 43 drawn), with the label (14px) and an optional
 * hint (12px muted) beside it. The label's ::after box covers the whole row
 * (control, label and hint), so a tap anywhere on the row toggles it; on
 * touch screens the row is at least 44px tall. The hint stays out of the
 * accessible name (it is the description).
 */
function ChoiceControl({ type, testId, label, hint, className, 'aria-describedby': describedByProp, ...rest }: CheckboxProps & { type: 'checkbox' | 'radio' }) {
  const id = useId()
  return (
    <div data-testid={`${testId}-field`} className="relative isolate flex items-start gap-2.5 pointer-coarse:min-h-11">
      <input
        {...rest}
        data-testid={testId}
        id={id}
        type={type}
        aria-describedby={[describedByProp, hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined}
        className={cn(
          // Above the label's row-wide ::after box, so the control itself takes its own clicks (and automation sees it unobstructed).
          'relative z-10 mt-px size-4.5 shrink-0 cursor-pointer accent-brand transition-transform duration-150 motion-safe:active:scale-90 disabled:cursor-not-allowed disabled:opacity-50 motion-reduce:transition-none',
          className,
        )}
      />
      <div data-testid={`${testId}-text`} className="flex flex-col gap-0.5">
        <label data-testid={`${testId}-label`} htmlFor={id} className="cursor-pointer text-body font-medium text-fg after:absolute after:inset-0">
          {label}
        </label>
        {hint && (
          <p data-testid={`${testId}-hint`} id={`${id}-hint`} className="text-caption text-fg-muted">
            {hint}
          </p>
        )}
      </div>
    </div>
  )
}

export function Checkbox(props: CheckboxProps) {
  return <ChoiceControl {...props} type="checkbox" />
}

interface RadioProps extends CheckboxProps {
  /** The group's name (radios with one name are one choice; the arrow keys move between them). */
  name: string
  value: string
}

export function Radio(props: RadioProps) {
  return <ChoiceControl {...props} type="radio" />
}

interface RadioGroupProps {
  /** data-testid of the <fieldset>; the legend is `${testId}-legend`, each radio `${testId}-${value}`. */
  testId: string
  legend: string
  name: string
  value: string
  onChange: (value: string) => void
  options: { value: string; label: string; hint?: string; disabled?: boolean }[]
  className?: string
}

/** A labelled group of radios (a fieldset with its legend). */
export function RadioGroup({ testId, legend, name, value, onChange, options, className }: RadioGroupProps) {
  return (
    <fieldset data-testid={testId} className={cn('flex flex-col gap-2.5', className)}>
      <legend data-testid={`${testId}-legend`} className="mb-1.5 text-body-sm font-semibold text-fg">
        {legend}
      </legend>
      {options.map((o) => (
        <Radio
          key={o.value}
          testId={`${testId}-${o.value}`}
          name={name}
          value={o.value}
          label={o.label}
          hint={o.hint}
          disabled={o.disabled}
          checked={value === o.value}
          onChange={() => onChange(o.value)}
        />
      ))}
    </fieldset>
  )
}
