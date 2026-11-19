import { useId, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from './cn'

export interface TabItem {
  /** Used in test ids (`${testId}-tab-${id}`, `${testId}-panel-${id}`); kebab-case. */
  id: string
  label: string
  content?: ReactNode
  /** Keeps the panel mounted (hidden) while another tab shows: for a panel holding unsaved form text. */
  keepMounted?: boolean
  /** A count beside the label (`${testId}-tab-${id}-badge`): `text` shown, `label` in the tab's accessible name instead. */
  badge?: { text: string; label: string }
}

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

/** Controlled tabs with roving focus; the arrow keys follow the reading direction (mirrored in RTL). */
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
      <div
        data-testid={testId}
        role="tablist"
        aria-label={label}
        className="flex gap-1 overflow-x-auto border-b border-border"
      >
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
                '-mb-px min-h-10 shrink-0 border-b-2 px-4 py-2.5 text-sm font-medium max-sm:min-h-12 transition-[color,border-color] duration-150 ease-out focus-visible:outline-offset-[-2px] motion-reduce:transition-none',
                selected ? 'border-brand text-accent' : 'border-transparent text-fg-muted hover:text-fg',
                t.badge && 'inline-flex items-center gap-1.5',
              )}
            >
              {t.label}
              {t.badge && (
                <span
                  data-testid={`${testId}-tab-${t.id}-badge`}
                  aria-hidden="true"
                  className="inline-flex h-5 min-w-5 animate-pop-in items-center justify-center rounded-full bg-danger px-1.5 text-xs leading-none font-semibold text-brand-fg tabular-nums motion-reduce:animate-none"
                >
                  {t.badge.text}
                </span>
              )}
            </button>
          )
        })}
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
