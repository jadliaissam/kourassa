import { useId } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'

export interface RadioCardOption {
  /** Used in test ids (`${testId}-${value}`); kebab-case. */
  value: string
  title: string
  description?: string
  disabled?: boolean
  /** `card` only: a 34px icon tile before the text (DiscussionReports' decisions). */
  icon?: IconName
  /** `card` only: the title and icon in red ("Supprimer le message"). */
  danger?: boolean
}

interface RadioCardGroupProps {
  /** data-testid of the <fieldset>; the legend is `${testId}-legend`, each option `${testId}-${value}` (its <input>). */
  testId: string
  legend: string
  /** Visually hidden legend (the screen already titles the choice). */
  hideLegend?: boolean
  name: string
  value: string
  onChange: (value: string) => void
  options: RadioCardOption[]
  /**
   * `card` (default): bordered r12 cards with title and description; `row`:
   * the phone sheet's option rows (min-h 48, a divider under each, the radio
   * at the end).
   */
  variant?: 'card' | 'row'
  /** `card`: `stack` one per line (QuizDetail), `wrap` side by side, 200px min each (GradebookSettings). */
  layout?: 'stack' | 'wrap'
  className?: string
}

/** The drawn radio: 18px (20px in icon cards, 22px in rows), a 2px ring, an 8px (10px) accent dot when checked. */
function RadioMark({ testId, size }: { testId: string; size: 'md' | 'lg' | 'xl' }) {
  return (
    <span
      data-testid={testId}
      aria-hidden="true"
      className={cn(
        'flex shrink-0 items-center justify-center rounded-full border-2 border-border-input-strong peer-checked:border-accent peer-checked:*:scale-100',
        size === 'xl' ? 'size-5.5' : size === 'lg' ? 'size-5' : 'size-4.5',
      )}
    >
      <span
        data-testid={`${testId}-dot`}
        className={cn('scale-0 rounded-full bg-accent transition-transform duration-150 ease-out motion-reduce:transition-none', size === 'md' ? 'size-2' : 'size-2.5')}
      />
    </span>
  )
}

/**
 * The artboards' option cards and rows (UX0-T05): a labelled choice among a
 * few, each with a title and a short description.
 * - `card` (GradebookSettings "Rattrapage", QuizDetail "Ce que voient les
 *   étudiants", DiscussionReports "Votre décision"): p10, 1px border, r12,
 *   gap 10, the radio first, title 13 600 and description 12 muted; checked,
 *   a 2px accent border (the padding shrinks by 1px, so the box keeps its
 *   size). With an icon: r14, p14, a 34px tile, title 14, the radio last.
 * - `row` (MobileReport): min-h 48, px4, a divider under each, 14px text
 *   (600 when checked), the 22px radio at the end.
 * Native radios underneath (visually hidden): the arrow keys move the choice,
 * the focus shows as the kit's halo on the card.
 */
export function RadioCardGroup({ testId, legend, hideLegend = false, name, value, onChange, options, variant = 'card', layout = 'stack', className }: RadioCardGroupProps) {
  const base = useId()
  return (
    <fieldset data-testid={testId} className={cn('min-w-0', className)}>
      <legend data-testid={`${testId}-legend`} className={cn(hideLegend ? 'sr-only' : 'mb-2 text-body-sm font-semibold text-fg')}>
        {legend}
      </legend>
      <div
        data-testid={`${testId}-options`}
        className={cn(variant === 'row' ? 'flex flex-col' : layout === 'wrap' ? 'flex flex-wrap gap-2' : 'flex flex-col gap-2')}
      >
        {options.map((o) => {
          const id = `${base}-${o.value}`
          const checked = value === o.value
          const input = (
            <input
              data-testid={`${testId}-${o.value}`}
              id={id}
              type="radio"
              name={name}
              value={o.value}
              checked={checked}
              disabled={o.disabled}
              // The title alone names the radio; the description describes it.
              aria-labelledby={`${id}-title`}
              aria-describedby={o.description ? `${id}-description` : undefined}
              onChange={() => onChange(o.value)}
              className="peer sr-only"
            />
          )
          const text = (
            <span data-testid={`${testId}-${o.value}-text`} className="flex min-w-0 flex-1 flex-col">
              <span
                data-testid={`${testId}-${o.value}-title`}
                id={`${id}-title`}
                className={cn(
                  variant === 'row' ? cn('text-body', checked ? 'font-semibold' : 'font-normal') : cn('font-semibold', o.icon ? 'text-body' : 'text-body-sm'),
                  o.danger ? 'text-danger-fg' : 'text-fg',
                )}
              >
                {o.title}
              </span>
              {o.description && (
                <span data-testid={`${testId}-${o.value}-description`} id={`${id}-description`} className="text-caption text-fg-muted">
                  {o.description}
                </span>
              )}
            </span>
          )
          if (variant === 'row') {
            return (
              <label
                key={o.value}
                data-testid={`${testId}-${o.value}-option`}
                htmlFor={id}
                className="relative flex min-h-12 cursor-pointer items-center gap-3 border-b border-divider px-1 has-disabled:cursor-not-allowed has-disabled:opacity-50 has-focus-visible:shadow-glow"
              >
                {input}
                {text}
                <RadioMark testId={`${testId}-${o.value}-mark`} size="xl" />
              </label>
            )
          }
          return (
            <label
              key={o.value}
              data-testid={`${testId}-${o.value}-option`}
              htmlFor={id}
              className={cn(
                'relative flex cursor-pointer gap-2.5 border border-border bg-surface transition-[border-color] duration-150 ease-out hover:border-border-strong has-checked:border-2 has-checked:border-accent has-disabled:cursor-not-allowed has-disabled:opacity-50 has-focus-visible:shadow-glow motion-reduce:transition-none',
                o.icon ? 'items-start gap-3 rounded-xl p-3.5 has-checked:p-3.25' : 'rounded-lg p-2.5 has-checked:p-2.25',
                layout === 'wrap' && 'min-w-0 flex-[1_1_12.5rem]',
              )}
            >
              {input}
              {o.icon ? (
                <>
                  <span
                    data-testid={`${testId}-${o.value}-icon`}
                    aria-hidden="true"
                    className={cn('flex size-8.5 shrink-0 items-center justify-center rounded-md bg-canvas', o.danger ? 'text-danger-fg' : 'text-fg')}
                  >
                    <Icon testId={`${testId}-${o.value}-icon-svg`} name={o.icon} size={17} />
                  </span>
                  {text}
                  <RadioMark testId={`${testId}-${o.value}-mark`} size="lg" />
                </>
              ) : (
                <>
                  <RadioMark testId={`${testId}-${o.value}-mark`} size="md" />
                  {text}
                </>
              )}
            </label>
          )
        })}
      </div>
    </fieldset>
  )
}
