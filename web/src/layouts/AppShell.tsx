import { useId, type ReactNode } from 'react'
import { PRESS, TOUCH_TARGET } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { MobileBottomNav } from '../ui/MobileBottomNav'
import { isPlainClick } from '../ui/plain-click'
import { useIsPhone } from '../ui/useIsPhone'
import { PAGE_COLUMN, pagePadding } from './page-container'

export interface NavItem {
  /** Used in test ids (`...-item-${id}`); kebab-case. */
  id: string
  label: string
  href: string
  icon: IconName
  /** A count on the entry (`-item-${id}-badge`): `text` shown ("99+"), `label` in the link's accessible name instead (M8-T05b). */
  badge?: { text: string; label: string }
}

interface AppShellProps {
  /**
   * data-testid of the root. Parts: `-skip` (the link to the main content, the
   * first focusable element), `-topbar` (+ `-brand`, `-start`, `-search`,
   * `-actions`), `-rail` (+ `-item-${id}`) from 768px, `-tabbar` (+
   * `-item-${id}`) below it, `-main` (+ `-page`, the 1400px column).
   */
  testId: string
  /** The wordmark; on phones it is only the home link's accessible name. */
  brand: string
  /** The letter in the 32px logo tile ("K"; "ك" in Arabic). */
  brandMark: string
  nav: NavItem[]
  activeId: string
  /** Called on a plain click of a nav link; when set, the browser navigation is prevented (SPA routing). */
  onNavigate?: (item: NavItem) => void
  /** Accessible names: `nav` names the rail and the bottom bar, `skip` is the skip link's text. */
  labels: { nav: string; skip: string }
  /** The header's start, after the logo: the org button (professors). */
  headerStart?: ReactNode
  /** Beside the wordmark: the release number badge. */
  version?: ReactNode
  /** The header's search slot (flex 1, 420px at most, from 768px). Nothing is drawn when it is absent. */
  search?: ReactNode
  /** The header's end: language, theme, bell, the account's avatar. On every size. */
  headerActions?: ReactNode
  children: ReactNode
}

/** Where the rail sticks: below the header (Main: 12px around the 36px controls, plus the 1px border = 61px) and the impersonation banner. */
const RAIL_TOP = 'top-[calc(var(--banner-h,0px)+3.8125rem)]'

/**
 * The first focusable element of a shell (WCAG 2.4.1): hidden until focused,
 * it moves the focus to <main> (focused by script, so the router never sees a
 * hash change).
 */
function SkipLink({ testId, mainId, label }: { testId: string; mainId: string; label: string }) {
  return (
    <a
      data-testid={testId}
      href={`#${mainId}`}
      onClick={(e) => {
        const main = document.getElementById(mainId)
        if (!main) return
        e.preventDefault()
        main.focus()
        main.scrollIntoView?.({ block: 'start' })
      }}
      className="sr-only rounded-lg bg-surface px-4 py-2 text-body font-medium text-accent shadow-lg focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus:z-50"
    >
      {label}
    </a>
  )
}

interface NavProps {
  testId: string
  nav: NavItem[]
  activeId: string
  label: string
  onNavigate?: (item: NavItem) => void
}

/**
 * Main's icon rail (D3): a 64px column of 44px r12 tiles; the active one is a
 * white tile with a 1px border and an accent icon. The label is a tooltip on
 * hover and keyboard focus, and the link's accessible name.
 */
function Rail({ testId, nav, activeId, label, onNavigate }: NavProps) {
  return (
    <nav
      data-testid={`${testId}-rail`}
      aria-label={label}
      // z-10 keeps the tooltips above the page and under the header (z-20).
      className={cn('sticky z-10 hidden w-16 shrink-0 flex-col items-center gap-1.5 self-start py-5 md:flex', RAIL_TOP)}
    >
      {nav.map((item) => {
        const active = item.id === activeId
        const id = `${testId}-rail-item-${item.id}`
        return (
          <a
            key={item.id}
            data-testid={id}
            href={item.href}
            aria-current={active ? 'page' : undefined}
            // With a badge, the link's name says it in words ("Classes 3 messages non lus").
            aria-label={item.badge ? `${item.label} ${item.badge.label}` : undefined}
            onClick={(e) => {
              if (onNavigate && isPlainClick(e)) {
                e.preventDefault()
                onNavigate(item)
              }
            }}
            className={cn(
              'group flex size-11 items-center justify-center rounded-lg border',
              TOUCH_TARGET,
              PRESS,
              'focus-visible:shadow-glow focus-visible:outline-hidden',
              active ? 'border-border bg-surface text-accent' : 'border-transparent text-fg-muted hover:bg-surface-muted hover:text-fg',
            )}
          >
            <Icon testId={`${id}-icon`} name={item.icon} size={20} />
            <span
              data-testid={`${id}-label`}
              className="pointer-events-none absolute start-full top-1/2 z-30 ms-3 -translate-y-1/2 whitespace-nowrap rounded-xs bg-inverse px-2 py-1 text-caption text-inverse-fg opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100 motion-reduce:transition-none"
            >
              {item.label}
            </span>
            {item.badge && (
              <span
                data-testid={`${id}-badge`}
                aria-hidden="true"
                className="absolute -top-1 -end-1 flex h-4 min-w-4 items-center justify-center rounded-pill border-2 border-canvas bg-brand px-1 text-overline leading-none tracking-normal text-brand-fg tabular-nums"
              >
                {item.badge.text}
              </span>
            )}
          </a>
        )
      })}
    </nav>
  )
}

/** The phone's bottom nav: the same entries as the rail (a badge becomes the accent pill). */
function PhoneNav({ testId, nav, activeId, label, onNavigate }: NavProps) {
  return (
    <MobileBottomNav
      testId={`${testId}-tabbar`}
      label={label}
      activeId={activeId}
      items={nav.map((n) => ({ id: n.id, label: n.label, href: n.href, icon: n.icon, badge: n.badge && { label: n.badge.label, count: n.badge.text, tone: 'accent' as const } }))}
      onNavigate={(m) => {
        const item = nav.find((n) => n.id === m.id)
        if (item) onNavigate?.(item)
      }}
    />
  )
}

/**
 * The signed-in frame (UX1-T01): Main's header, its 64px icon rail from 768px
 * (UX decision 5) and Mobile's bottom nav below it. Professors, students and
 * the admin use it with their own entries. A shell without entries (the org
 * picker) has neither rail nor bottom nav.
 */
export function AppShell({ testId, brand, brandMark, nav, activeId, onNavigate, labels, headerStart, version, search, headerActions, children }: AppShellProps) {
  const mainId = `${useId()}-main`
  const phone = useIsPhone()
  const home = nav[0]
  const hasNav = nav.length > 0
  return (
    // data-app-shell: a full-screen layer (the phone Discussion) makes the shell inert while it is open.
    <div data-testid={testId} data-app-shell="" className="flex min-h-dvh flex-col bg-canvas text-fg">
      <SkipLink testId={`${testId}-skip`} mainId={mainId} label={labels.skip} />
      <header
        data-testid={`${testId}-topbar`}
        className={cn(
          // Relative on phones: the bell's panel spans the header. Sticky from 768px, below the impersonation banner (--banner-h).
          'relative z-20 flex h-13.25 items-center gap-2 border-b border-border bg-surface px-3 md:sticky md:top-[var(--banner-h,0px)] md:h-15.25 md:gap-5 md:px-6',
        )}
      >
        <a
          data-testid={`${testId}-topbar-brand`}
          href={home?.href ?? '/'}
          onClick={(e) => {
            if (home && onNavigate && isPlainClick(e)) {
              e.preventDefault()
              onNavigate(home)
            }
          }}
          className="flex shrink-0 items-center gap-2.5 rounded-md focus-visible:shadow-glow focus-visible:outline-hidden"
        >
          <span
            data-testid={`${testId}-topbar-brand-logo`}
            aria-hidden="true"
            className="flex size-8 items-center justify-center rounded-control-sm bg-inverse font-display text-heading-lg font-bold text-inverse-fg"
          >
            {brandMark}
          </span>
          <span data-testid={`${testId}-topbar-brand-name`} className="font-display text-heading-lg tracking-brand rtl:tracking-normal max-md:sr-only">
            {brand}
          </span>
        </a>
        {version}
        {headerStart && (
          <div data-testid={`${testId}-topbar-start`} className="flex min-w-0 items-center empty:hidden">
            {headerStart}
          </div>
        )}
        {search && (
          // Phones have no field in the bar: the page's own search icon (an action) opens the search page.
          <div data-testid={`${testId}-topbar-search`} className="min-w-0 max-w-105 flex-1 max-md:hidden">
            {search}
          </div>
        )}
        <div data-testid={`${testId}-topbar-actions`} className="ms-auto flex shrink-0 items-center gap-0.5 md:gap-1">
          {headerActions}
        </div>
      </header>

      <div data-testid={`${testId}-column`} className="flex min-w-0 flex-1">
        {hasNav && <Rail testId={testId} nav={nav} activeId={activeId} label={labels.nav} onNavigate={onNavigate} />}
        {/* UX decision 5: <main> fills the width beside the rail, its content sits in the 1400px column. */}
        <main
          data-testid={`${testId}-main`}
          id={mainId}
          tabIndex={-1}
          className={cn('min-w-0 flex-1 animate-step-in outline-hidden motion-reduce:animate-none', pagePadding(true))}
        >
          <div data-testid={`${testId}-page`} className={PAGE_COLUMN}>
            {children}
          </div>
        </main>
      </div>

      {/* Only on phones: the bar publishes --bottom-bar-height (toasts and sticky action bars sit above it). */}
      {hasNav && phone && <PhoneNav testId={testId} nav={nav} activeId={activeId} label={labels.nav} onNavigate={onNavigate} />}
    </div>
  )
}
