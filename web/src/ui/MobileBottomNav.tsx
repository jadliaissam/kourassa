import { useEffect, useRef } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'
import { isPlainClick } from './plain-click'

export interface MobileNavItem {
  /** Used in test ids (`-item-${id}`); kebab-case. */
  id: string
  label: string
  href: string
  icon: IconName
  /**
   * A mark on the icon. Without `count`, an 8px red dot (something new);
   * with it, a 16px pill (`accent` for unread, `alert` for to-do: Mobile's
   * "Devoirs 12"). `label` is said with the link's name ("3 non lus").
   */
  badge?: { label: string; count?: string; tone?: 'accent' | 'alert' }
}

interface MobileBottomNavProps {
  /** Parts: `-item-${id}` (+ `-icon`, `-label`, `-badge`, `-indicator`). */
  testId: string
  /** The nav's accessible name ("Navigation principale", "Sections de la classe"). */
  label: string
  items: MobileNavItem[]
  activeId: string
  /** Called on a plain click; the browser navigation is then prevented (SPA routing). */
  onNavigate?: (item: MobileNavItem) => void
  /**
   * `app`: the app's bottom nav (Mobile): sticky at the bottom, padding
   * `6px 8px 22px` (the bottom grows with the safe area), items 48px, gap 2.
   * `sections`: a class's section bar (Mobile): sticky at the top, items
   * 56px, gap 4, the active one marked by a 3px accent bar on its top edge.
   */
  variant?: 'app' | 'sections'
}

/**
 * The phone navigation bars (UX0-T06). Equal columns, a 20px icon over an
 * 11px label; active `accent` 600 (`aria-current="page"`), others
 * `fg-muted` 500. The items are given by the shell (UX1-T01). The `app`
 * variant sets `--bottom-bar-height` on the root while it shows.
 */
export function MobileBottomNav({ testId, label, items, activeId, onNavigate, variant = 'app' }: MobileBottomNavProps) {
  const app = variant === 'app'
  // Publishes its height like AppShell's tab bar, so a StickyActionBar sits above it.
  useEffect(() => {
    if (!app) return
    const root = document.documentElement
    root.style.setProperty('--bottom-bar-height', 'calc(0.375rem + 3rem + 1px + max(1.375rem, env(safe-area-inset-bottom)))')
    return () => {
      root.style.removeProperty('--bottom-bar-height')
    }
  }, [app])
  // Many items (the professor bar has seven) scroll sideways instead of clipping their
  // labels, and the active one is kept in view.
  const navRef = useRef<HTMLElement>(null)
  useEffect(() => {
    const el = navRef.current?.querySelector<HTMLElement>('[aria-current="page"]')
    if (el && typeof el.scrollIntoView === 'function') el.scrollIntoView({ inline: 'center', block: 'nearest' })
  }, [activeId])
  return (
    <nav
      ref={navRef}
      data-testid={testId}
      aria-label={label}
      className={cn(
        'z-20 grid auto-cols-[minmax(4.25rem,1fr)] grid-flow-col overflow-x-auto border-border bg-surface',
        app ? 'sticky bottom-0 border-t px-2 pt-1.5 pb-[max(1.375rem,env(safe-area-inset-bottom))]' : 'sticky top-[var(--banner-h,0px)] border-y px-1',
      )}
    >
      {items.map((item) => {
        const active = item.id === activeId
        const id = `${testId}-item-${item.id}`
        return (
          <a
            key={item.id}
            data-testid={id}
            href={item.href}
            aria-current={active ? 'page' : undefined}
            aria-label={item.badge ? `${item.label}, ${item.badge.label}` : undefined}
            onClick={(e) => {
              if (onNavigate && isPlainClick(e)) {
                e.preventDefault()
                onNavigate(item)
              }
            }}
            className={cn(
              'relative flex flex-col items-center justify-center text-micro',
              'transition-colors duration-150 ease-out motion-reduce:transition-none',
              app ? 'min-h-12 gap-0.5' : 'min-h-14 gap-1',
              active ? 'font-semibold text-accent' : 'font-medium text-fg-muted hover:text-fg',
            )}
          >
            {!app && active && (
              <span data-testid={`${id}-indicator`} aria-hidden="true" className="absolute inset-x-[22%] top-0 h-0.75 rounded-b-3xs bg-accent" />
            )}
            <span data-testid={`${id}-glyph`} className="relative flex">
              <Icon testId={`${id}-icon`} name={item.icon} size={20} />
              {item.badge &&
                (item.badge.count ? (
                  <span
                    data-testid={`${id}-badge`}
                    aria-hidden="true"
                    className={cn(
                      'absolute -top-1.5 start-3 flex h-4 min-w-4 items-center justify-center rounded-pill border-2 border-surface px-1 text-overline leading-none tracking-normal text-brand-fg tabular-nums',
                      item.badge.tone === 'alert' ? 'bg-count-alert' : 'bg-brand',
                    )}
                  >
                    {item.badge.count}
                  </span>
                ) : (
                  <span
                    data-testid={`${id}-badge`}
                    aria-hidden="true"
                    className="absolute -top-0.5 -end-1 size-3 rounded-full border-2 border-surface bg-danger"
                  />
                ))}
            </span>
            <span data-testid={`${id}-label`}>{item.label}</span>
          </a>
        )
      })}
    </nav>
  )
}
