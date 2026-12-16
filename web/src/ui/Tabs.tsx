import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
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
  /**
   * When the row is too narrow for every name, the tabs show their icons only
   * (the name stays the tab's accessible name and its hover title), instead
   * of scrolling sideways. For a row whose tabs all have an icon.
   */
  iconsWhenNarrow?: boolean
}

/**
 * Whether the row is too narrow for the tabs with their names: the width the
 * names need is read from a hidden copy of the row (`measure`), every tab
 * drawn in the active weight so that changing tab never flips the mode.
 */
function useNarrow(enabled: boolean, scroll: RefObject<HTMLDivElement | null>, measure: RefObject<HTMLDivElement | null>): boolean {
  const [narrow, setNarrow] = useState(false)
  useLayoutEffect(() => {
    const box = scroll.current
    const full = measure.current
    if (!enabled || !box || !full) return
    const update = () => setNarrow(full.offsetWidth > box.clientWidth)
    update()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(update)
    ro.observe(box)
    ro.observe(full)
    return () => ro.disconnect()
  }, [enabled, scroll, measure])
  return enabled && narrow
}

/**
 * Controlled underline tabs with roving focus; the arrow keys follow the
 * reading direction (mirrored in RTL). As drawn (Main): 44px tabs, 14px,
 * inactive muted 500, active ink 600 over a 2px accent line, on a row with
 * a bottom border that scrolls sideways when the tabs overflow.
 */
export function Tabs({ testId, tabs, value, onChange, label, activation = 'automatic', iconsWhenNarrow = false }: TabsProps) {
  const base = useId()
  const refs = useRef(new Map<string, HTMLButtonElement>())
  const scrollRef = useRef<HTMLDivElement>(null)
  const measureRef = useRef<HTMLDivElement>(null)
  const narrow = useNarrow(iconsWhenNarrow, scrollRef, measureRef)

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
    <div data-testid={`${testId}-root`} data-narrow={iconsWhenNarrow ? narrow : undefined} className="relative flex flex-col gap-4">
      {iconsWhenNarrow && (
        // The row as it would be with the names, out of sight: its width says whether they fit. The names are drawn by CSS (not text in the page).
        <div data-testid={`${testId}-measure-box`} aria-hidden="true" className="pointer-events-none invisible absolute start-0 top-0 h-0 w-full overflow-hidden">
          <div ref={measureRef} data-testid={`${testId}-measure`} className="flex w-max gap-1">
            {tabs.map((t) => (
              <span key={t.id} data-testid={`${testId}-measure-${t.id}`} className="inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 px-3.5 text-body font-semibold whitespace-nowrap">
                {t.icon && <span data-testid={`${testId}-measure-${t.id}-icon`} className="size-[15px] shrink-0" />}
                <span data-testid={`${testId}-measure-${t.id}-label`} data-label={t.label} className="before:content-[attr(data-label)]" />
                {t.badge && (
                  <span
                    data-testid={`${testId}-measure-${t.id}-badge`}
                    data-label={t.badge.text}
                    className={cn('inline-flex h-4.5 items-center justify-center leading-none tabular-nums before:content-[attr(data-label)]', BADGE_TONES[t.badge.tone ?? 'accent'], 'animate-none')}
                  />
                )}
              </span>
            ))}
          </div>
        </div>
      )}
      <div ref={scrollRef} data-testid={`${testId}-scroll`} className="overflow-x-auto border-b border-border">
        <div data-testid={testId} role="tablist" aria-label={label} className="flex w-max min-w-full gap-1">
          {tabs.map((t, i) => {
            const selected = t.id === value
            // Only a mounted panel is pointed at.
            const mounted = t.content !== undefined && (selected || !!t.keepMounted)
            // Narrow: the icon alone; the name stays for screen readers and shows on hover. A plain count is left out, an unread or to-grade pill stays.
            const iconOnly = narrow && !!t.icon
            const name = t.badge ? `${t.label} ${t.badge.label}` : t.label
            const badge = t.badge && !(iconOnly && (t.badge.tone ?? 'accent') === 'muted') ? t.badge : undefined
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
                aria-label={t.badge ? name : undefined}
                title={iconOnly ? name : undefined}
                aria-controls={mounted ? `${base}-panel-${t.id}` : undefined}
                tabIndex={selected ? 0 : -1}
                onClick={() => onChange(t.id)}
                onKeyDown={(e) => onKeyDown(e, i)}
                className={cn(
                  'inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 px-3.5 text-body whitespace-nowrap transition-[color,border-color] duration-150 ease-out focus-visible:outline-offset-[-2px] motion-reduce:transition-none',
                  selected ? 'border-brand font-semibold text-fg' : 'border-transparent font-medium text-fg-muted hover:text-fg',
                  t.end && 'ms-auto',
                  iconOnly && 'min-w-11 justify-center px-3',
                )}
              >
                {t.icon && <Icon testId={`${testId}-tab-${t.id}-icon`} name={t.icon} size={iconOnly ? 18 : 15} />}
                {iconOnly ? (
                  <span data-testid={`${testId}-tab-${t.id}-label`} className="sr-only">
                    {t.label}
                  </span>
                ) : (
                  t.label
                )}
                {badge && (
                  <span
                    data-testid={`${testId}-tab-${t.id}-badge`}
                    aria-hidden="true"
                    className={cn('inline-flex h-4.5 items-center justify-center leading-none tabular-nums', BADGE_TONES[badge.tone ?? 'accent'])}
                  >
                    {badge.text}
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
