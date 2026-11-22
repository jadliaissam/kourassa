import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach } from 'vitest'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { DESKTOP_QUERY } from '../ui/useIsPhone'
import { AppShell, type NavItem } from './AppShell'
import { AuthLayout } from './AuthLayout'
import { PageHeader } from './PageHeader'

const NAV: NavItem[] = [
  { id: 'classes', label: 'Classes', href: '#classes', icon: 'classes' },
  { id: 'grades', label: 'Grades', href: '#grades', icon: 'grades' },
  { id: 'me', label: 'Me', href: '#me', icon: 'me' },
]
const LABELS = { nav: 'Main', skip: 'Skip to content' }

/** jsdom's matchMedia matches nothing (a phone); this one says whether the 768px query matches. */
function screenIs(kind: 'desktop' | 'phone') {
  vi.stubGlobal(
    'matchMedia',
    (query: string) => ({
      matches: kind === 'desktop' && query === DESKTOP_QUERY,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    }),
  )
}
afterEach(() => vi.unstubAllGlobals())

const shell = (props: Partial<React.ComponentProps<typeof AppShell>> = {}) => (
  <AppShell testId="shell" brand="Kourassa" brandMark="K" nav={NAV} activeId="grades" labels={LABELS} {...props}>
    <p data-testid="shell-content">Page</p>
  </AppShell>
)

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

test('desktop: the header, the icon rail and the page content; no sidebar left', () => {
  screenIs('desktop')
  const { container } = render(
    shell({
      headerStart: <span data-testid="shell-org">Org</span>,
      headerActions: <button data-testid="shell-act">Act</button>,
    }),
  )
  expect(screen.getByTestId('shell-main')).toContainElement(screen.getByTestId('shell-content'))
  const rail = screen.getByTestId('shell-rail')
  expect(rail).toHaveAttribute('aria-label', 'Main')
  expect(rail).toHaveClass('hidden', 'md:flex', 'w-16')
  expect(within(rail).getAllByRole('link').map((a) => a.textContent)).toEqual(['Classes', 'Grades', 'Me'])
  expect(screen.getByTestId('shell-rail-item-grades')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('shell-rail-item-grades')).toHaveClass('bg-surface', 'text-accent', 'border-border')
  expect(screen.getByTestId('shell-rail-item-classes')).not.toHaveAttribute('aria-current')
  expect(screen.getByTestId('shell-rail-item-classes')).toHaveClass('size-11', 'text-fg-muted')
  // The label is a tooltip on hover and keyboard focus, and the link's name.
  expect(screen.getByTestId('shell-rail-item-me')).toHaveAccessibleName('Me')
  expect(screen.getByTestId('shell-rail-item-me-label')).toHaveClass('opacity-0', 'group-hover:opacity-100', 'group-focus-visible:opacity-100')
  // The header: the logo links to the first entry; the slots show what they are given.
  const bar = screen.getByTestId('shell-topbar')
  expect(bar).toHaveClass('md:sticky', 'md:top-[var(--banner-h,0px)]')
  expect(screen.getByTestId('shell-topbar-brand')).toHaveAttribute('href', '#classes')
  expect(screen.getByTestId('shell-topbar-brand')).toHaveAccessibleName('Kourassa')
  expect(screen.getByTestId('shell-topbar-start')).toContainElement(screen.getByTestId('shell-org'))
  expect(screen.getByTestId('shell-topbar-actions')).toContainElement(screen.getByTestId('shell-act'))
  // The search slot is empty until UX1-T02: nothing is drawn.
  expect(screen.queryByTestId('shell-topbar-search')).not.toBeInTheDocument()
  // The sidebar, its toggle, the drawer and the stored state are gone.
  for (const gone of ['shell-sidebar', 'shell-sidebar-toggle', 'shell-menu', 'shell-drawer', 'shell-tabbar']) {
    expect(screen.queryByTestId(gone)).not.toBeInTheDocument()
  }
  expect(screen.getByTestId('shell')).not.toHaveAttribute('data-sidebar')
  expect(localStorage.getItem('kourassa.sidebar')).toBeNull()
  expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the search slot shows what the page gives it', () => {
  screenIs('desktop')
  render(shell({ search: <input data-testid="shell-search-field" aria-label="Search" /> }))
  expect(screen.getByTestId('shell-topbar-search')).toContainElement(screen.getByTestId('shell-search-field'))
})

test('a rail badge is drawn on the tile and said in words in the link name', () => {
  screenIs('desktop')
  const { container } = render(
    shell({ nav: [{ ...NAV[0]!, badge: { text: '99+', label: 'plus de 99 non lus' } }, ...NAV.slice(1)] }),
  )
  expect(screen.getByTestId('shell-rail-item-classes-badge')).toHaveTextContent('99+')
  expect(screen.getByTestId('shell-rail-item-classes-badge')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('shell-rail-item-classes')).toHaveAccessibleName('Classes plus de 99 non lus')
  expectEveryElementHasTestId(container)
})

test('a plain click on a nav link is routed, a modified click is left to the browser', () => {
  screenIs('desktop')
  const onNavigate = vi.fn()
  render(shell({ onNavigate }))
  const link = screen.getByTestId('shell-rail-item-grades')
  expect(link).toHaveAttribute('href', '#grades')
  expect(fireEvent.click(link)).toBe(false) // default prevented
  expect(onNavigate).toHaveBeenCalledWith(NAV[1])

  onNavigate.mockClear()
  expect(fireEvent.click(link, { ctrlKey: true })).toBe(true)
  expect(onNavigate).not.toHaveBeenCalled()

  // The logo goes to the first entry the same way.
  expect(fireEvent.click(screen.getByTestId('shell-topbar-brand'))).toBe(false)
  expect(onNavigate).toHaveBeenCalledWith(NAV[0])
})

test('phone: the bottom nav replaces the rail, publishes its height and removes it on unmount', () => {
  screenIs('phone')
  const root = document.documentElement
  const onNavigate = vi.fn()
  const { container, unmount } = render(
    shell({ onNavigate, nav: [{ ...NAV[0]!, badge: { text: '3', label: '3 messages non lus' } }, ...NAV.slice(1)] }),
  )
  const bar = screen.getByTestId('shell-tabbar')
  expect(bar).toHaveAttribute('aria-label', 'Main')
  expect(within(bar).getAllByRole('link').map((a) => a.textContent)).toEqual(['3Classes', 'Grades', 'Me'])
  expect(screen.getByTestId('shell-tabbar-item-grades')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('shell-tabbar-item-classes-badge')).toHaveTextContent('3')
  expect(screen.getByTestId('shell-tabbar-item-classes')).toHaveAccessibleName('Classes, 3 messages non lus')
  // Laid out with a flow-column grid, so RTL mirrors the order without extra code.
  expect(bar).toHaveClass('grid-flow-col', 'sticky', 'bottom-0')
  expect(root.style.getPropertyValue('--bottom-bar-height')).not.toBe('')
  // The rail is hidden below 768px; the wordmark is only the logo's name.
  expect(screen.getByTestId('shell-rail')).toHaveClass('hidden', 'md:flex')
  expect(screen.getByTestId('shell-topbar-brand-name')).toHaveClass('max-md:sr-only')
  fireEvent.click(screen.getByTestId('shell-tabbar-item-me'))
  expect(onNavigate).toHaveBeenCalledWith(NAV[2])
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  unmount()
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
})

test('without entries (the org picker) there is neither a rail nor a bottom nav', () => {
  screenIs('phone')
  render(shell({ nav: [], activeId: '' }))
  expect(screen.queryByTestId('shell-rail')).not.toBeInTheDocument()
  expect(screen.queryByTestId('shell-tabbar')).not.toBeInTheDocument()
  expect(screen.getByTestId('shell-topbar-brand')).toHaveAttribute('href', '/')
})

// WCAG 2.4.1 (accessibility/accessibility): the skip link is the shell's first
// focusable element and moves the focus to <main>.
test.each(['desktop', 'phone'] as const)('the %s shell starts with a skip link to the main content', (kind) => {
  screenIs(kind)
  const { container } = render(shell())
  const link = screen.getByTestId('shell-skip')
  const focusable = container.querySelectorAll('a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])')
  expect(focusable[0]).toBe(link)
  expect(link).toHaveTextContent('Skip to content')
  const main = screen.getByTestId('shell-main')
  expect(link).toHaveAttribute('href', `#${main.id}`)
  fireEvent.click(link)
  expect(main).toHaveFocus()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})
