import { useRef, type KeyboardEvent, type ReactNode } from 'react'
import { TOUCH_TARGET } from './button-styles'
import { cn } from './cn'

export interface SegmentOption {
  /** Used in test ids (`${testId}-${value}`); kebab-case. */
  value: string
  label: string
  /**
   * A count after the label (`${testId}-${value}-count`): `text` shown, `label`
   * in the segment's accessible name instead. `muted` (default) is the plain
   * 12px number ("Inscrits 36"); `alert` the 18px orange pill ("Demandes 3").
   */
  count?: { text: string; label: string; tone?: 'muted' | 'alert' }
  /** The segment's own language, when its label is in another one ("العربية"). */
  lang?: string
}

interface SegmentedControlProps {
  /** data-testid of the track; each segment is `${testId}-${value}`. */
  testId: string
  /** Accessible name of the group. */
  label: string
  options: SegmentOption[]
  value: string
  onChange: (value: string) => void
  /**
   * `radio` (default): a choice (a radiogroup of radios). `tabs`: the segments
   * switch views (a tablist of tabs, as Presence and Calendar draw it); give
   * each tab's panel id with `controls`.
   */
  semantics?: 'radio' | 'tabs'
  /** For `tabs`: the id of the panel each segment shows. */
  controls?: (value: string) => string | undefined
  /** `md` 34px segments (default); `sm` 32px (Calendar's view switch). */
  size?: 'sm' | 'md'
  /** Equal segments across the full width (MobilePresence, Account's language). */
  fill?: boolean
  className?: string
  /** After the segments, inside the track (rare: a trailing hint). */
  children?: ReactNode
}

/**
 * The artboards' segmented control (UX0-T05; Presence, Students,
 * StudentsImport, Calendar, CalendarWeek, MobilePresence, Account): a track
 * (EDECE8, r12, 4px padding, 2px gap) of 34px segments (32 in Calendar),
 * px14, r9, 13px; the selected one white, ink 600, with the tiny lift; the
 * others transparent, muted 500. Roving focus: one tab stop, the arrows move
 * and select (mirrored in RTL), Home and End jump.
 */
export function SegmentedControl({ testId, label, options, value, onChange, semantics = 'radio', controls, size = 'md', fill = false, className, children }: SegmentedControlProps) {
  const refs = useRef(new Map<string, HTMLButtonElement>())
  const tabs = semantics === 'tabs'

  const move = (to: number) => {
    const next = options[(to + options.length) % options.length]
    if (!next) return
    onChange(next.value)
    refs.current.get(next.value)?.focus()
  }

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const rtl = getComputedStyle(e.currentTarget).direction === 'rtl'
    const forward = rtl ? 'ArrowLeft' : 'ArrowRight'
    const backward = rtl ? 'ArrowRight' : 'ArrowLeft'
    if (e.key === forward || e.key === 'ArrowDown') move(index + 1)
    else if (e.key === backward || e.key === 'ArrowUp') move(index - 1)
    else if (e.key === 'Home') move(0)
    else if (e.key === 'End') move(options.length - 1)
    else return
    e.preventDefault()
  }

  // A value that matches no option still leaves one tab stop (the first).
  const focusable = options.some((o) => o.value === value) ? value : options[0]?.value

  return (
    <div
      data-testid={testId}
      role={tabs ? 'tablist' : 'radiogroup'}
      aria-label={label}
      className={cn(
        'gap-0.5 rounded-lg bg-segmented-track p-1 pointer-coarse:gap-1',
        // No overflow box: it would clip the segments' 48px touch areas on coarse pointers.
        fill ? 'grid auto-cols-fr grid-flow-col' : 'inline-flex max-w-full',
        className,
      )}
    >
      {options.map((o, i) => {
        const selected = o.value === value
        return (
          <button
            key={o.value}
            ref={(el) => {
              if (el) refs.current.set(o.value, el)
              else refs.current.delete(o.value)
            }}
            data-testid={`${testId}-${o.value}`}
            type="button"
            role={tabs ? 'tab' : 'radio'}
            aria-selected={tabs ? selected : undefined}
            aria-checked={tabs ? undefined : selected}
            aria-controls={tabs ? controls?.(o.value) : undefined}
            aria-label={o.count ? `${o.label} ${o.count.label}` : undefined}
            lang={o.lang}
            tabIndex={o.value === focusable ? 0 : -1}
            onClick={() => onChange(o.value)}
            onKeyDown={(e) => onKeyDown(e, i)}
            className={cn(
              'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-control-sm px-3.5 text-body-sm whitespace-nowrap transition-[background-color,color,box-shadow] duration-150 ease-out motion-reduce:transition-none',
              TOUCH_TARGET,
              size === 'sm' ? 'min-h-8' : 'min-h-8.5',
              selected ? 'bg-surface font-semibold text-fg shadow-xs' : 'font-medium text-fg-muted hover:text-fg',
            )}
          >
            {o.label}
            {o.count && (
              <span
                data-testid={`${testId}-${o.value}-count`}
                aria-hidden="true"
                className={cn(
                  'tabular-nums',
                  o.count.tone === 'alert'
                    ? 'inline-flex h-4.5 min-w-4.5 items-center justify-center rounded-pill bg-count-alert px-1.25 text-micro font-bold text-brand-fg'
                    : 'text-caption font-normal text-fg-muted',
                )}
              >
                {o.count.text}
              </span>
            )}
          </button>
        )
      })}
      {children}
    </div>
  )
}
