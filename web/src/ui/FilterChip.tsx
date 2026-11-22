import type { ComponentProps, ReactNode } from 'react'
import { PRESS, TOUCH_TARGET } from './button-styles'
import { cn } from './cn'

interface FilterChipProps extends Omit<ComponentProps<'button'>, 'data-testid' | 'aria-pressed' | 'children'> {
  /** data-testid of the button; the count is `${testId}-count`, the swatch `${testId}-swatch`. */
  testId: string
  /** On: the ink fill (aria-pressed). */
  pressed: boolean
  children: ReactNode
  /** A count after the label at 70% opacity ("Tous 38"); part of the accessible name as written. */
  count?: number | string
  /**
   * A 10px colored key before the label (Calendar's class filters): the
   * chip then shows on as the key's tint (accent subtle, accent border)
   * instead of the ink fill. The class goes on the key (`bg-category-tp`).
   */
  swatch?: string
  /** For a chip that moves along a page (a section nav): the one in view carries aria-current instead of aria-pressed. */
  current?: boolean
}

/**
 * The artboards' filter chip (UX0-T05; 29 artboards, 139 chips): h34, px12,
 * a pill, 13px 500, nowrap; off white with a 1px border and ink text, on the
 * ink fill and border with white text; the count inline at opacity 0.7.
 * A toggle button (aria-pressed); a single-choice group of chips is still
 * drawn and announced as toggles, so the group needs a name (ChipRow label).
 */
export function FilterChip({ testId, pressed, count, swatch, current, type = 'button', className, children, ...rest }: FilterChipProps) {
  return (
    <button
      {...rest}
      data-testid={testId}
      type={type}
      aria-pressed={current === undefined ? pressed : undefined}
      aria-current={current ? 'location' : undefined}
      className={cn(
        'inline-flex min-h-8.5 shrink-0 select-none items-center gap-1 rounded-pill border px-3 text-body-sm font-medium whitespace-nowrap',
        TOUCH_TARGET,
        PRESS,
        swatch
          ? cn('gap-2', pressed ? 'border-accent bg-accent-subtle font-semibold text-accent-fg-strong' : 'border-border bg-surface text-fg hover:border-border-strong')
          : pressed
            ? 'border-inverse bg-inverse text-inverse-fg'
            : 'border-border bg-surface text-fg hover:border-border-strong hover:bg-surface-subtle',
        className,
      )}
    >
      {swatch && <span data-testid={`${testId}-swatch`} aria-hidden="true" className={cn('size-2.5 shrink-0 rounded-3xs', swatch)} />}
      {children}
      {count !== undefined && ' '}
      {count !== undefined && (
        <span data-testid={`${testId}-count`} className="opacity-70 tabular-nums">
          {count}
        </span>
      )}
    </button>
  )
}

interface ChipRowProps {
  /** data-testid of the group; the scroller is `${testId}-scroll`. */
  testId: string
  /** Accessible name of the group ("Filtrer les rendus"). */
  label: string
  /** Edge padding of the phone scroller, so the first chip lines up with the page (default px-4, the phone gutter). */
  className?: string
  children: ReactNode
}

/**
 * A row of filter chips. From 768px they wrap (gap 8, the desktop panels);
 * on phones the row does not wrap but scrolls sideways (gap 6, padding
 * 10px 16px as MAssignments and MobileStudents draw it), with the chips at
 * their own width.
 */
export function ChipRow({ testId, label, className, children }: ChipRowProps) {
  return (
    <div data-testid={`${testId}-scroll`} className="max-md:overflow-x-auto max-md:overscroll-x-contain">
      <div
        data-testid={testId}
        role="group"
        aria-label={label}
        className={cn('flex gap-2 md:flex-wrap max-md:w-max max-md:gap-1.5 max-md:px-4 max-md:py-2.5', className)}
      >
        {children}
      </div>
    </div>
  )
}
