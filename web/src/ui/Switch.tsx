import { useId, type ComponentProps, type KeyboardEvent } from 'react'
import { TOUCH_TARGET } from './button-styles'
import { cn } from './cn'

interface SwitchProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'id' | 'type' | 'role' | 'children'> {
  /**
   * data-testid of the <input role="switch">; parts are `${testId}-field`,
   * `-text`, `-label`, `-hint`, `-track`, `-knob`.
   */
  testId: string
  /** The accessible name, shown as the row title (14px 600) unless `hideLabel`. */
  label: string
  /** The row description (12px muted); it is the switch's description, not part of its name. */
  hint?: string
  /** A bare switch (a table cell, a card header): the label is for assistive tech only. */
  hideLabel?: boolean
  /** A divider line above the row (the settings lists: every row after the first). */
  divider?: boolean
}

/**
 * The artboards' toggle (UX0-T05; Account, MAccount, Presence, Supports):
 * a 40x24 pill track with 2px padding, off `switch-off` (8E8B84 for 3:1;
 * the artboards draw D6D4CE: design-spec §1.6), on the accent, and a 20px
 * white knob; in a row, the title and description first and the switch at
 * the end (gap 12, min-h 56 on phones as MAccount draws).
 * Built on a native checkbox with role="switch", so it keeps the Checkbox
 * API (checked, onChange(e), disabled) and its test ids: Space toggles it
 * natively, Enter too. The label's ::after box covers the row, so a tap
 * anywhere on it toggles the switch.
 */
export function Switch({ testId, label, hint, hideLabel = false, divider = false, className, onKeyDown, 'aria-describedby': describedByProp, ...rest }: SwitchProps) {
  const id = useId()
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    onKeyDown?.(e)
    if (e.defaultPrevented || e.key !== 'Enter') return
    e.preventDefault()
    e.currentTarget.click()
  }
  const control = (
    <span data-testid={`${testId}-track`} className="relative inline-flex shrink-0">
      <input
        {...rest}
        data-testid={testId}
        id={id}
        type="checkbox"
        role="switch"
        aria-describedby={[describedByProp, hint ? `${id}-hint` : undefined].filter(Boolean).join(' ') || undefined}
        onKeyDown={onKey}
        className={cn(
          // Above the label's row-wide ::after box, so the control takes its own clicks.
          'peer relative z-10 h-6 w-10 cursor-pointer appearance-none rounded-pill bg-switch-off transition-colors duration-150 ease-out checked:bg-switch-on disabled:cursor-not-allowed disabled:opacity-50 motion-reduce:transition-none',
          className,
        )}
      />
      <span
        data-testid={`${testId}-knob`}
        aria-hidden="true"
        className="pointer-events-none absolute top-0.5 start-0.5 z-10 size-5 rounded-full bg-brand-fg transition-[inset-inline-start] duration-150 ease-out peer-checked:start-4.5 peer-disabled:opacity-50 motion-reduce:transition-none"
      />
    </span>
  )
  if (hideLabel) {
    // The label wraps the track and carries the 48px touch box, so a tap
    // near the switch toggles it; its text is for assistive tech only.
    return (
      <>
        <label data-testid={`${testId}-field`} className={cn('inline-flex shrink-0 cursor-pointer', TOUCH_TARGET)}>
          {control}
          <span data-testid={`${testId}-label`} className="sr-only">
            {label}
          </span>
        </label>
        {/* Outside the label, so it stays out of the name (it is the description). */}
        {hint && (
          <span data-testid={`${testId}-hint`} id={`${id}-hint`} className="sr-only">
            {hint}
          </span>
        )}
      </>
    )
  }
  return (
    <div
      data-testid={`${testId}-field`}
      className={cn('relative isolate flex items-center gap-3 py-2.5 max-md:min-h-14', divider && 'border-t border-divider')}
    >
      <div data-testid={`${testId}-text`} className="flex min-w-0 flex-1 flex-col">
        <label data-testid={`${testId}-label`} htmlFor={id} className="cursor-pointer text-body font-semibold text-fg after:absolute after:inset-0">
          {label}
        </label>
        {hint && (
          <p data-testid={`${testId}-hint`} id={`${id}-hint`} className="text-caption text-fg-muted">
            {hint}
          </p>
        )}
      </div>
      {control}
    </div>
  )
}
