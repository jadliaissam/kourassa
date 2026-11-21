import { useEffect, useId, useState, type MouseEvent, type ReactNode } from 'react'
import { SIDEBAR_KEY } from '../device-storage'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Drawer } from '../ui/Drawer'
import { Icon, type IconName } from '../ui/Icon'
import { PAGE_COLUMN, pagePadding } from './page-container'

export interface NavItem {
  /** Used in test ids (`...-item-${id}`); kebab-case. */
  id: string
  label: string
  href: string
  icon?: IconName
  /** A count on the entry (`-item-${id}-badge`): `text` shown ("99+"), `label` in the link's accessible name instead (M8-T05b). */
  badge?: { text: string; label: string }
}

interface AppShellProps {
  /**
   * data-testid of the root. Sidebar variant: `-sidebar`, `-sidebar-toggle`,
   * `-sidebar-nav`, `-sidebar-nav-item-${id}`, `-topbar`, `-topbar-start`, `-topbar-actions`,
   * `-menu`, `-drawer` (+ `-drawer-nav-item-${id}`), `-main` (+ `-page`, the 1400px column). Tabbar variant:
   * `-tabbar`, `-tabbar-item-${id}`, `-main`. Both start with `-skip`, the
   * link to the main content (the first focusable element).
   */
  testId: string
  /**
   * `sidebar`: sidebar on laptops, top bar with a drawer on phones (professors
   * and admin). `tabbar`: bottom tab bar on every size (students:
   * Classes · Grades · Me).
   */
  variant: 'sidebar' | 'tabbar'
  /**
   * Sidebar variant only: on phones, a bottom tab bar (`-tabbar`,
   * `-tabbar-item-${id}`) replaces the menu button and its drawer; laptops
   * keep the sidebar (students, M1-T06). There is no drawer then, so the
   * drawer copy of `sidebarFooter` is not rendered on phones.
   */
  phoneTabbar?: boolean
  brand: string
  nav: NavItem[]
  activeId: string
  /** Called on a plain click of a nav link; when set, the browser navigation is prevented (SPA routing). */
  onNavigate?: (item: NavItem) => void
  /** Accessible names; `collapse` / `expand` name the sidebar toggle; `skip` is the skip link's text. */
  labels: { nav: string; menu: string; close: string; skip: string; collapse?: string; expand?: string }
  /**
   * Bottom of the sidebar (expanded only) and of the phone drawer. Both can be
   * in the DOM at once (the sidebar is only hidden on phones), so pass a
   * function to give each place its own test ids.
   */
  sidebarFooter?: ReactNode | ((place: 'sidebar' | 'drawer') => ReactNode)
  /** The header's start, after the phone brand: the org switcher (owner rule, Round 81: opposite the user controls). */
  headerStart?: ReactNode
  /** The header's end: language, theme, the user's menu. On every size. */
  headerActions?: ReactNode
  children: ReactNode
}

/** Laptops (Tailwind `lg`): the sidebar shows, a phone tab bar hides. */
const LAPTOP = '(min-width: 64rem)'

/**
 * How long an expanded sidebar stays open once the pointer has left it and
 * the focus is elsewhere (owner, Round 102): then it folds back to icons.
 * While it is hovered or holds the focus, it stays open.
 */
export const SIDEBAR_AUTO_COLLAPSE_MS = 8000

function keyboardFocus(el: EventTarget): boolean {
  try {
    return el instanceof Element && el.matches(':focus-visible')
  } catch {
    return false // an engine without :focus-visible
  }
}

/** Where the sidebar's collapsed state is kept, per browser. */
export { SIDEBAR_KEY }

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_KEY) === 'collapsed'
  } catch {
    return false
  }
}

function isPlainClick(e: MouseEvent) {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey
}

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
      className="sr-only rounded-lg bg-surface px-4 py-2 text-sm font-medium text-accent shadow-lg focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus:z-50"
    >
      {label}
    </a>
  )
}

interface NavLinksProps {
  testId: string
  nav: NavItem[]
  activeId: string
  label: string
  onNavigate?: (item: NavItem) => void
  layout: 'list' | 'tabs'
  /** List layout with icons only: the label becomes a tooltip (still the link's accessible name). */
  collapsed?: boolean
}

/** The nav links, as a vertical list (sidebar, drawer) or a row of icon tabs (bottom bar). */
function NavLinks({ testId, nav, activeId, label, onNavigate, layout, collapsed = false }: NavLinksProps) {
  return (
    <nav data-testid={testId} aria-label={label} className={layout === 'tabs' ? 'grid grid-flow-col auto-cols-fr' : 'flex flex-col gap-1'}>
      {nav.map((item) => {
        const active = item.id === activeId
        return (
          <a
            key={item.id}
            data-testid={`${testId}-item-${item.id}`}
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
              'group relative flex items-center gap-3 rounded-lg text-sm font-medium',
              'transition-[background-color,color,scale] duration-150 ease-out motion-safe:active:scale-[0.98] motion-reduce:transition-none',
              layout === 'tabs' ? 'min-h-14 flex-col justify-center gap-1 px-2 text-xs' : collapsed ? 'size-10 justify-center' : 'px-3 py-2.5',
              active ? 'bg-brand-subtle text-accent' : 'text-fg-muted hover:bg-surface-muted hover:text-fg',
            )}
          >
            {item.icon && (
              <Icon testId={`${testId}-item-${item.id}-icon`} name={item.icon} className={active ? 'animate-pop-in motion-reduce:animate-none' : undefined} />
            )}
            <span
              data-testid={`${testId}-item-${item.id}-label`}
              className={
                collapsed
                  ? // A tooltip beside the icon, on hover and keyboard focus.
                    'pointer-events-none absolute start-full z-30 ms-3 whitespace-nowrap rounded-md bg-fg px-2 py-1 text-xs text-canvas opacity-0 shadow-md transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100 motion-reduce:transition-none'
                  : undefined
              }
            >
              {item.label}
            </span>
            {item.badge && (
              <span
                data-testid={`${testId}-item-${item.id}-badge`}
                aria-hidden="true"
                className={cn(
                  'flex h-4 min-w-4 animate-pop-in items-center justify-center rounded-full bg-danger px-1 text-[0.625rem] leading-none font-semibold text-brand-fg tabular-nums motion-reduce:animate-none',
                  layout === 'tabs' ? 'absolute top-1.5 start-1/2 ms-1.5' : collapsed ? 'absolute -top-0.5 -end-0.5' : 'ms-auto',
                )}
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

export function AppShell({
  testId,
  variant,
  phoneTabbar = false,
  brand,
  nav,
  activeId,
  onNavigate,
  labels,
  sidebarFooter,
  headerStart,
  headerActions,
  children,
}: AppShellProps) {
  const [menuOpen, setMenuOpen] = useState(false)
  const [collapsed, setCollapsed] = useState(readCollapsed)
  const mainId = `${useId()}-main`
  const skip = <SkipLink testId={`${testId}-skip`} mainId={mainId} label={labels.skip} />
  const save = (next: boolean) => {
    try {
      localStorage.setItem(SIDEBAR_KEY, next ? 'collapsed' : 'expanded')
    } catch {
      // Private mode: the choice lasts until the reload.
    }
  }
  const toggle = () => {
    setCollapsed((c) => {
      save(!c)
      return !c
    })
  }
  // Expanded, it folds back by itself SIDEBAR_AUTO_COLLAPSE_MS after the
  // pointer leaves it, unless the focus is inside (keyboard use).
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  useEffect(() => {
    if (collapsed || hovered || focused) return
    const id = window.setTimeout(() => {
      setCollapsed(true)
      save(true)
    }, SIDEBAR_AUTO_COLLAPSE_MS)
    return () => window.clearTimeout(id)
  }, [collapsed, hovered, focused])
  const footer = (place: 'sidebar' | 'drawer') => (typeof sidebarFooter === 'function' ? sidebarFooter(place) : sidebarFooter)
  const navigate = (item: NavItem) => {
    setMenuOpen(false)
    onNavigate?.(item)
  }

  // Tell fixed overlays (the toast viewport) how much room the bottom tab bar
  // takes: its 3.5rem items, the 1px border and the device safe area.
  // A phone tab bar only while it shows (below lg).
  const tabbar = variant === 'tabbar' || phoneTabbar
  useEffect(() => {
    if (!tabbar) return
    const root = document.documentElement
    const laptop = variant === 'tabbar' ? null : window.matchMedia?.(LAPTOP)
    const apply = () => {
      if (laptop?.matches) root.style.removeProperty('--bottom-bar-height')
      else root.style.setProperty('--bottom-bar-height', 'calc(3.5rem + 1px + env(safe-area-inset-bottom))')
    }
    apply()
    laptop?.addEventListener('change', apply)
    return () => {
      laptop?.removeEventListener('change', apply)
      root.style.removeProperty('--bottom-bar-height')
    }
  }, [tabbar, variant])

  const bottomBar = (
    <div
      data-testid={`${testId}-tabbar-wrap`}
      className={cn('fixed inset-x-0 bottom-0 z-30 border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] shadow-md', phoneTabbar && 'lg:hidden')}
    >
      <NavLinks testId={`${testId}-tabbar`} nav={nav} activeId={activeId} label={labels.nav} onNavigate={onNavigate} layout="tabs" />
    </div>
  )

  if (variant === 'tabbar') {
    return (
      <div data-testid={testId} className="min-h-dvh bg-canvas text-fg">
        {skip}
        <main
          data-testid={`${testId}-main`}
          id={mainId}
          tabIndex={-1}
          className="w-full animate-step-in p-4 pb-28 outline-hidden motion-reduce:animate-none sm:px-6"
        >
          {children}
        </main>
        {bottomBar}
      </div>
    )
  }

  const toggleLabel = collapsed ? (labels.expand ?? labels.menu) : (labels.collapse ?? labels.close)
  return (
    <div data-testid={testId} data-sidebar={collapsed ? 'collapsed' : 'expanded'} className="min-h-dvh bg-canvas text-fg lg:flex">
      {skip}
      <aside
        data-testid={`${testId}-sidebar`}
        onPointerEnter={() => setHovered(true)}
        onPointerLeave={() => setHovered(false)}
        // Keyboard focus only: a mouse click on the toggle leaves the focus
        // on it, and the sidebar must still fold back.
        onFocus={(e) => setFocused(keyboardFocus(e.target))}
        onBlur={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setFocused(false)
        }}
        className={cn(
          // Below the impersonation banner when it shows (--banner-h); z-10 keeps the
          // collapsed tooltips above the page, under the header (z-20).
          'sticky top-[var(--banner-h,0px)] hidden h-[calc(100dvh-var(--banner-h,0px))] shrink-0 flex-col gap-6 border-e border-border bg-surface py-4 lg:z-10 lg:flex',
          'transition-[width,padding] duration-200 ease-out motion-reduce:transition-none',
          collapsed ? 'w-16 items-center px-3' : 'w-64 px-4',
        )}
      >
        <div data-testid={`${testId}-sidebar-head`} className={cn('flex h-10 items-center', collapsed ? 'justify-center' : 'justify-between gap-2')}>
          {!collapsed && (
            <span
              data-testid={`${testId}-sidebar-brand`}
              className="animate-fade-in px-3 text-xl font-semibold tracking-tight text-accent motion-reduce:animate-none"
            >
              {brand}
            </span>
          )}
          <Button
            testId={`${testId}-sidebar-toggle`}
            variant="ghost"
            size="icon"
            aria-label={toggleLabel}
            title={toggleLabel}
            aria-expanded={!collapsed}
            onClick={toggle}
          >
            <Icon testId={`${testId}-sidebar-toggle-icon`} name="sidebar" className="size-5 rtl:-scale-x-100" />
          </Button>
        </div>
        <NavLinks
          testId={`${testId}-sidebar-nav`}
          nav={nav}
          activeId={activeId}
          label={labels.nav}
          onNavigate={onNavigate}
          layout="list"
          collapsed={collapsed}
        />
        {sidebarFooter && !collapsed && (
          <div data-testid={`${testId}-sidebar-footer`} className="mt-auto flex flex-col gap-3">
            {footer('sidebar')}
          </div>
        )}
      </aside>

      <div className="flex min-w-0 flex-1 flex-col" data-testid={`${testId}-column`}>
        <header
          data-testid={`${testId}-topbar`}
          className="sticky top-[var(--banner-h,0px)] z-20 flex h-14 items-center gap-2 border-b border-border bg-surface/85 px-3 backdrop-blur lg:px-6"
        >
          {!phoneTabbar && (
            <Button testId={`${testId}-menu`} variant="ghost" size="icon" className="lg:hidden" aria-label={labels.menu} onClick={() => setMenuOpen(true)}>
              <Icon testId={`${testId}-menu-icon`} name="menu" />
            </Button>
          )}
          <span data-testid={`${testId}-topbar-brand`} className="text-lg font-semibold tracking-tight text-accent lg:hidden">
            {brand}
          </span>
          {headerStart && (
            <div data-testid={`${testId}-topbar-start`} className="flex min-w-0 items-center empty:hidden">
              {headerStart}
            </div>
          )}
          <div data-testid={`${testId}-topbar-actions`} className="ms-auto flex items-center gap-1.5 sm:gap-2">
            {headerActions}
          </div>
        </header>
        {/* UX decision 5 (superseding Round 81's full width): <main> fills the
            width beside the sidebar, its content sits in the 1400px column. */}
        <main
          data-testid={`${testId}-main`}
          id={mainId}
          tabIndex={-1}
          className={cn('w-full flex-1 animate-step-in outline-hidden motion-reduce:animate-none', pagePadding(), phoneTabbar && 'pb-28 lg:pb-10')}
        >
          <div data-testid={`${testId}-page`} className={PAGE_COLUMN}>
            {children}
          </div>
        </main>
      </div>

      {phoneTabbar && bottomBar}

      {!phoneTabbar && (
        <Drawer testId={`${testId}-drawer`} open={menuOpen} onClose={() => setMenuOpen(false)} title={brand} closeLabel={labels.close} side="start">
          <div data-testid={`${testId}-drawer-content`} className="flex h-full flex-col gap-6">
            <NavLinks testId={`${testId}-drawer-nav`} nav={nav} activeId={activeId} label={labels.nav} onNavigate={navigate} layout="list" />
            {sidebarFooter && (
              <div data-testid={`${testId}-drawer-footer`} className="mt-auto flex flex-col gap-3">
                {footer('drawer')}
              </div>
            )}
          </div>
        </Drawer>
      )}
    </div>
  )
}
