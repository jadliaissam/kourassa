import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { AppShell, SIDEBAR_AUTO_COLLAPSE_MS, SIDEBAR_KEY, type NavItem } from './AppShell'
import { AuthLayout } from './AuthLayout'
import { PageHeader } from './PageHeader'

const NAV: NavItem[] = [
  { id: 'classes', label: 'Classes', href: '#classes', icon: 'classes' },
  { id: 'grades', label: 'Grades', href: '#grades', icon: 'grades' },
  { id: 'me', label: 'Me', href: '#me', icon: 'me' },
]
const LABELS = { nav: 'Main', menu: 'Menu', close: 'Close', skip: 'Skip to content' }

test('auth layout renders title, body and footer', () => {
  const { container } = render(
    <AuthLayout testId="login" title="Sign in" subtitle="Welcome back" footer={<span data-testid="login-lang">fr</span>}>
      <input data-testid="login-email" />
    </AuthLayout>,
  )
  expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Sign in')
  expect(screen.getByTestId('login-subtitle')).toHaveTextContent('Welcome back')
  expect(screen.getByTestId('login-body')).toContainElement(screen.getByTestId('login-email'))
  expect(screen.getByTestId('login-footer')).toContainElement(screen.getByTestId('login-lang'))
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('page header renders actions only when given', () => {
  const { container, rerender } = render(
    <PageHeader testId="classes-header" title="Classes" description="This semester" actions={<button data-testid="classes-new">New</button>} />,
  )
  expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Classes')
  expect(screen.getByTestId('classes-header-description')).toHaveTextContent('This semester')
  expect(screen.getByTestId('classes-header-actions')).toContainElement(screen.getByTestId('classes-new'))
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(<PageHeader testId="classes-header" title="Classes" />)
  expect(screen.queryByTestId('classes-header-actions')).not.toBeInTheDocument()
})

test('sidebar shell has a sidebar nav, a top bar and the page content', () => {
  const { container } = render(
    <AppShell
      testId="shell"
      variant="sidebar"
      brand="Kourassa"
      nav={NAV}
      activeId="grades"
      labels={LABELS}
      sidebarFooter={<span data-testid="shell-footer-content">footer</span>}
    >
      <p data-testid="shell-content">Page</p>
    </AppShell>,
  )
  expect(screen.getByTestId('shell-main')).toContainElement(screen.getByTestId('shell-content'))
  const nav = screen.getByTestId('shell-sidebar-nav')
  expect(nav).toHaveAttribute('aria-label', 'Main')
  expect(within(nav).getAllByRole('link')).toHaveLength(3)
  expect(screen.getByTestId('shell-sidebar-nav-item-grades')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('shell-sidebar-nav-item-classes')).not.toHaveAttribute('aria-current')
  expect(screen.getByTestId('shell-sidebar-footer')).toContainElement(screen.getByTestId('shell-footer-content'))
  // The top bar shows on every size; only its menu button is for phones.
  expect(screen.getByTestId('shell-topbar')).not.toHaveClass('lg:hidden')
  expect(screen.getByTestId('shell-menu')).toHaveClass('lg:hidden')
  // Owner rule (Round 81): the page uses the full width, no centred column.
  expect(screen.getByTestId('shell-main').className).not.toMatch(/max-w-|mx-auto/)
  expect(screen.getByTestId('shell-sidebar')).toHaveClass('hidden', 'lg:flex')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the phone menu opens the nav drawer and picking a link closes it', () => {
  const onNavigate = vi.fn()
  const { container } = render(
    <AppShell testId="shell" variant="sidebar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS} onNavigate={onNavigate}>
      <p data-testid="shell-content-2">Page</p>
    </AppShell>,
  )
  const drawer = screen.getByTestId('shell-drawer') as HTMLDialogElement
  expect(drawer.open).toBe(false)

  fireEvent.click(screen.getByTestId('shell-menu'))
  expect(drawer.open).toBe(true)
  expect(screen.getByRole('button', { name: 'Menu' })).toBe(screen.getByTestId('shell-menu'))
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('shell-drawer-nav-item-me'))
  expect(onNavigate).toHaveBeenCalledWith(NAV[2])
  expect(drawer.open).toBe(false)
})

test('a plain click on a nav link is routed, a modified click is left to the browser', () => {
  const onNavigate = vi.fn()
  render(
    <AppShell testId="shell" variant="sidebar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS} onNavigate={onNavigate}>
      <p data-testid="shell-content-3">Page</p>
    </AppShell>,
  )
  const link = screen.getByTestId('shell-sidebar-nav-item-grades')
  expect(link).toHaveAttribute('href', '#grades')
  expect(fireEvent.click(link)).toBe(false) // default prevented
  expect(onNavigate).toHaveBeenCalledWith(NAV[1])

  onNavigate.mockClear()
  expect(fireEvent.click(link, { ctrlKey: true })).toBe(true)
  expect(onNavigate).not.toHaveBeenCalled()
})

test('the tab bar publishes its height for overlays and removes it on unmount', () => {
  const root = document.documentElement
  const { unmount } = render(
    <AppShell testId="student" variant="tabbar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
      <p data-testid="student-content">Page</p>
    </AppShell>,
  )
  expect(root.style.getPropertyValue('--bottom-bar-height')).toContain('3.5rem')
  expect(screen.getByTestId('student-tabbar-item-me')).toHaveClass('min-h-14')
  unmount()
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')

  render(
    <AppShell testId="prof" variant="sidebar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
      <p data-testid="prof-content">Page</p>
    </AppShell>,
  )
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
})

test('student shell is a bottom tab bar: Classes, Grades, Me in that order', () => {
  const { container } = render(
    <AppShell testId="student" variant="tabbar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
      <p data-testid="student-content-b">Page</p>
    </AppShell>,
  )
  const bar = screen.getByTestId('student-tabbar')
  expect(within(bar).getAllByRole('link').map((a) => a.textContent)).toEqual(['Classes', 'Grades', 'Me'])
  expect(screen.getByTestId('student-tabbar-item-classes')).toHaveAttribute('aria-current', 'page')
  // Laid out with a flow-column grid, so RTL mirrors the order without extra code.
  expect(bar).toHaveClass('grid-flow-col')
  expect(screen.getByTestId('student-tabbar-wrap')).toHaveClass('fixed', 'bottom-0')
  // Owner rule (Round 81): full width here too.
  expect(screen.getByTestId('student-main').className).not.toMatch(/max-w-|mx-auto/)
  expect(screen.queryByTestId('student-sidebar')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-menu')).not.toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

// Students (M1-T06): the sidebar on laptops, the bottom tab bar on phones
// instead of the menu button and its drawer.
test('phoneTabbar: the sidebar for laptops, a phone tab bar instead of the drawer', () => {
  const root = document.documentElement
  const { container, unmount } = render(
    <AppShell testId="stu" variant="sidebar" phoneTabbar brand="Kourassa" nav={NAV} activeId="grades" labels={LABELS}>
      <p data-testid="stu-content">Page</p>
    </AppShell>,
  )
  expect(screen.getByTestId('stu-sidebar')).toHaveClass('hidden', 'lg:flex')
  expect(within(screen.getByTestId('stu-sidebar-nav')).getAllByRole('link').map((a) => a.textContent)).toEqual(['Classes', 'Grades', 'Me'])
  expect(screen.getByTestId('stu-tabbar-wrap')).toHaveClass('fixed', 'bottom-0', 'lg:hidden')
  expect(screen.getByTestId('stu-tabbar-item-grades')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('stu-tabbar')).toHaveClass('grid-flow-col')
  expect(screen.queryByTestId('stu-menu')).not.toBeInTheDocument()
  expect(screen.queryByTestId('stu-drawer')).not.toBeInTheDocument()
  // Room for the bar on phones only; overlays told its height (no matchMedia in jsdom: a phone).
  expect(screen.getByTestId('stu-main')).toHaveClass('pb-28', 'lg:pb-10')
  expect(root.style.getPropertyValue('--bottom-bar-height')).toContain('3.5rem')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  unmount()
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
})

test('phoneTabbar on a laptop: overlays are not lifted for the hidden bar', () => {
  const listeners: (() => void)[] = []
  const mql = { matches: true, addEventListener: (_: string, f: () => void) => listeners.push(f), removeEventListener: vi.fn() }
  vi.stubGlobal('matchMedia', vi.fn(() => mql))
  const root = document.documentElement
  try {
    render(
      <AppShell testId="stu2" variant="sidebar" phoneTabbar brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
        <p data-testid="stu2-content">Page</p>
      </AppShell>,
    )
    expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
    // Narrowed to a phone: the bar shows, overlays move up.
    mql.matches = false
    listeners.forEach((f) => f())
    expect(root.style.getPropertyValue('--bottom-bar-height')).toContain('3.5rem')
  } finally {
    vi.unstubAllGlobals()
  }
})

// The sidebar collapses to icons (claude.ai style): the labels become
// tooltips but stay the links' accessible names, the footer hides, and the
// choice survives a remount (it is kept in localStorage).
test('the sidebar collapses to icons and remembers it', () => {
  localStorage.removeItem(SIDEBAR_KEY)
  const shell = () => (
    <AppShell
      testId="shell"
      variant="sidebar"
      brand="Kourassa"
      nav={NAV}
      activeId="classes"
      labels={{ ...LABELS, collapse: 'Collapse', expand: 'Expand' }}
      sidebarFooter={<span data-testid="collapse-footer-content">footer</span>}
    >
      <p data-testid="collapse-content">Page</p>
    </AppShell>
  )
  const { container, unmount } = render(shell())
  const toggle = screen.getByTestId('shell-sidebar-toggle')
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  expect(toggle).toHaveAccessibleName('Collapse')
  expect(screen.getByTestId('shell-sidebar')).toHaveClass('w-64')

  fireEvent.click(toggle)
  expect(screen.getByTestId('shell')).toHaveAttribute('data-sidebar', 'collapsed')
  expect(screen.getByTestId('shell-sidebar')).toHaveClass('w-16')
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(toggle).toHaveAccessibleName('Expand')
  expect(screen.queryByTestId('shell-sidebar-brand')).not.toBeInTheDocument()
  expect(screen.queryByTestId('shell-sidebar-footer')).not.toBeInTheDocument()
  expect(screen.getByTestId('shell-sidebar-nav-item-me')).toHaveAccessibleName('Me')
  expect(screen.getByTestId('shell-sidebar-nav-item-me-label')).toHaveClass('opacity-0', 'group-hover:opacity-100')
  expect(localStorage.getItem(SIDEBAR_KEY)).toBe('collapsed')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  unmount()
  render(shell())
  expect(screen.getByTestId('shell')).toHaveAttribute('data-sidebar', 'collapsed')
  fireEvent.click(screen.getByTestId('shell-sidebar-toggle'))
  expect(screen.getByTestId('shell-sidebar-brand')).toBeInTheDocument()
  expect(localStorage.getItem(SIDEBAR_KEY)).toBe('expanded')
})

test('an expanded sidebar folds back by itself once the pointer has left it (owner, Round 102)', () => {
  vi.useFakeTimers()
  try {
    localStorage.setItem(SIDEBAR_KEY, 'expanded')
    render(
      <AppShell testId="auto" variant="sidebar" brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
        <p data-testid="auto-page">page</p>
      </AppShell>,
    )
    const shell = screen.getByTestId('auto')
    const sidebar = screen.getByTestId('auto-sidebar')
    expect(shell).toHaveAttribute('data-sidebar', 'expanded')
    // Hovered: it stays open, however long.
    fireEvent.pointerEnter(sidebar)
    act(() => vi.advanceTimersByTime(SIDEBAR_AUTO_COLLAPSE_MS * 2))
    expect(shell).toHaveAttribute('data-sidebar', 'expanded')
    // The pointer leaves: it folds back after the delay, and stays so.
    fireEvent.pointerLeave(sidebar)
    act(() => vi.advanceTimersByTime(SIDEBAR_AUTO_COLLAPSE_MS - 1))
    expect(shell).toHaveAttribute('data-sidebar', 'expanded')
    act(() => vi.advanceTimersByTime(1))
    expect(shell).toHaveAttribute('data-sidebar', 'collapsed')
    expect(localStorage.getItem(SIDEBAR_KEY)).toBe('collapsed')
    // Opened again with the toggle: the same.
    fireEvent.click(screen.getByTestId('auto-sidebar-toggle'))
    expect(shell).toHaveAttribute('data-sidebar', 'expanded')
    act(() => vi.advanceTimersByTime(SIDEBAR_AUTO_COLLAPSE_MS))
    expect(shell).toHaveAttribute('data-sidebar', 'collapsed')
  } finally {
    vi.useRealTimers()
  }
})

// WCAG 2.4.1 (accessibility/accessibility): the skip link is the shell's first
// focusable element and moves the focus to <main>.
test.each(['sidebar', 'tabbar'] as const)('the %s shell starts with a skip link to the main content', (variant) => {
  const { container } = render(
    <AppShell testId="skip" variant={variant} brand="Kourassa" nav={NAV} activeId="classes" labels={LABELS}>
      <p data-testid="skip-content">Page</p>
    </AppShell>,
  )
  const link = screen.getByTestId('skip-skip')
  const focusable = container.querySelectorAll('a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])')
  expect(focusable[0]).toBe(link)
  expect(link).toHaveTextContent('Skip to content')
  const main = screen.getByTestId('skip-main')
  expect(link).toHaveAttribute('href', `#${main.id}`)
  fireEvent.click(link)
  expect(main).toHaveFocus()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})
