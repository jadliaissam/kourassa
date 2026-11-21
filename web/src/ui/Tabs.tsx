import { useId, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'

export interface TabItem {
  /** Used in test ids (`${testId}-tab-${id}`, `${testId}-panel-${id}`); kebab-case. */
  id: string
  label: string
  content?: ReactNode
  /** Keeps the panel mounted (hidden) while another tab shows: for a panel holding unsaved form text. */
  keepMounted?: boolean
  /**
   * A count beside the label (`${testId}-tab-${id}-badge`): `text` shown,
   * `label` in the tab's accessible name instead. Tones as drawn: `accent`
   * (default; unread, a filled pill), `warning` (to grade), `muted` (a plain
   * 12px count: "Étudiants 48").
   */
  badge?: { text: string; label: string; tone?: 'accent' | 'warning' | 'muted' }
  /** Pushed to the end of the row (the "Réglages" tab). */
  end?: boolean
  /** A leading 15px icon (`${testId}-tab-${id}-icon`; "Réglages" draws `settings`). */
  icon?: IconName
}

// The artboards size the count pills in content-box (min-width 18px plus
// 5px padding each side): 28px wide for one or two digits.
const BADGE_TONES = {
  accent: 'min-w-7 animate-pop-in rounded-pill bg-brand px-1.25 text-micro font-semibold text-brand-fg motion-reduce:animate-none',
  warning: 'min-w-7 animate-pop-in rounded-pill bg-warning-subtle px-1.25 text-micro font-semibold text-warning-fg motion-reduce:animate-none',
  muted: 'text-caption font-normal text-fg-muted',
} as const

interface TabsProps {
  /** data-testid of the tab list; panels are `${testId}-panel-${id}`. */
  testId: string
  tabs: TabItem[]
  value: string
  onChange: (id: string) => void
  /** Accessible name of the tab list. */
  label: string
  /**
   * `automatic` (default): the arrows select the tab they reach. `manual`: the
   * arrows only move the focus, Enter or Space selects; for tabs whose change
   * navigates (a router search param), so arrowing past a tab does not load it.
   */
  activation?: 'automatic' | 'manual'
}

/**
 * Controlled underline tabs with roving focus; the arrow keys follow the
 * reading direction (mirrored in RTL). As drawn (Main): 44px tabs, 14px,
 * inactive muted 500, active ink 600 over a 2px accent line, on a row with
 * a bottom border that scrolls sideways when the tabs overflow.
 */
export function Tabs({ testId, tabs, value, onChange, label, activation = 'automatic' }: TabsProps) {
  const base = useId()
  const refs = useRef(new Map<string, HTMLButtonElement>())

  const move = (to: number) => {
    const next = tabs[(to + tabs.length) % tabs.length]
    if (!next) return
    if (activation === 'automatic') onChange(next.id)
    refs.current.get(next.id)?.focus()
  }

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const rtl = getComputedStyle(e.currentTarget).direction === 'rtl'
    const forward = rtl ? 'ArrowLeft' : 'ArrowRight'
    const backward = rtl ? 'ArrowRight' : 'ArrowLeft'
    if (e.key === forward) move(index + 1)
    else if (e.key === backward) move(index - 1)
    else if (e.key === 'Home') move(0)
    else if (e.key === 'End') move(tabs.length - 1)
    else return
    e.preventDefault()
  }

  const active = tabs.find((t) => t.id === value)
  return (
    <div data-testid={`${testId}-root`} className="flex flex-col gap-4">
      <div data-testid={`${testId}-scroll`} className="overflow-x-auto border-b border-border">
        <div data-testid={testId} role="tablist" aria-label={label} className="flex w-max min-w-full gap-1">
          {tabs.map((t, i) => {
            const selected = t.id === value
            // Only a mounted panel is pointed at.
            const mounted = t.content !== undefined && (selected || !!t.keepMounted)
            return (
              <button
                key={t.id}
                ref={(el) => {
                  if (el) refs.current.set(t.id, el)
                  else refs.current.delete(t.id)
                }}
                data-testid={`${testId}-tab-${t.id}`}
                id={`${base}-tab-${t.id}`}
                type="button"
                role="tab"
                aria-selected={selected}
                // With a badge, the tab's name says it in words ("Discussion 3 messages non lus").
                aria-label={t.badge ? `${t.label} ${t.badge.label}` : undefined}
                aria-controls={mounted ? `${base}-panel-${t.id}` : undefined}
                tabIndex={selected ? 0 : -1}
                onClick={() => onChange(t.id)}
                onKeyDown={(e) => onKeyDown(e, i)}
                className={cn(
                  'inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 px-3.5 text-body whitespace-nowrap transition-[color,border-color] duration-150 ease-out focus-visible:outline-offset-[-2px] motion-reduce:transition-none',
                  selected ? 'border-brand font-semibold text-fg' : 'border-transparent font-medium text-fg-muted hover:text-fg',
                  t.end && 'ms-auto',
                )}
              >
                {t.icon && <Icon testId={`${testId}-tab-${t.id}-icon`} name={t.icon} size={15} />}
                {t.label}
                {t.badge && (
                  <span
                    data-testid={`${testId}-tab-${t.id}-badge`}
                    aria-hidden="true"
                    className={cn('inline-flex h-4.5 items-center justify-center leading-none tabular-nums', BADGE_TONES[t.badge.tone ?? 'accent'])}
                  >
                    {t.badge.text}
                  </span>
                )}
              </button>
            )
          })}
        </div>
      </div>
      {tabs.map((t) => {
        const selected = t.id === active?.id
        if (t.content === undefined || (!selected && !t.keepMounted)) return null
        return (
          <div
            key={t.id}
            data-testid={`${testId}-panel-${t.id}`}
            className="animate-step-in motion-reduce:animate-none"
            id={`${base}-panel-${t.id}`}
            role="tabpanel"
            aria-labelledby={`${base}-tab-${t.id}`}
            tabIndex={0}
            hidden={!selected}
          >
            {t.content}
          </div>
        )
      })}
    </div>
  )
}
