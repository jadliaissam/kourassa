import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import { useRef, useState } from 'react'
import { PageHeader } from '../layouts/PageHeader'
import { PageContainer } from '../layouts/PageContainer'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { BottomSheet } from './BottomSheet'
import { BackLink, Breadcrumb } from './Breadcrumb'
import { Button } from './Button'
import { Dialog } from './Dialog'
import { IconButton } from './IconButton'
import { MobileAppHeader } from './MobileAppHeader'
import { MobileBottomNav } from './MobileBottomNav'
import { Modal } from './Modal'
import { StickyActionBar } from './StickyActionBar'
import { DESKTOP_QUERY, useIsPhone } from './useIsPhone'

type Kind = 'dialog' | 'sheet'

function Harness({ kind, busy = false, withInitial = false }: { kind: Kind; busy?: boolean; withInitial?: boolean }) {
  const [open, setOpen] = useState(false)
  const second = useRef<HTMLButtonElement>(null)
  const props = {
    testId: 'ov',
    open,
    onClose: () => setOpen(false),
    title: 'Nouvelle colonne',
    closeLabel: 'Fermer',
    busy,
    initialFocus: withInitial ? second : undefined,
  }
  const body = (
    <>
      <button data-testid="ov-first" type="button">
        Un
      </button>
      <button data-testid="ov-second" type="button" ref={second}>
        Deux
      </button>
    </>
  )
  return (
    <>
      <button data-testid="opener" type="button" onClick={() => setOpen(true)}>
        open
      </button>
      {kind === 'dialog' ? (
        <Dialog {...props} footer={<Button testId="ov-ok">Ajouter</Button>}>
          {body}
        </Dialog>
      ) : (
        <BottomSheet {...props} footer={<Button testId="ov-ok">Ajouter</Button>}>
          {body}
        </BottomSheet>
      )}
    </>
  )
}

function openFromButton() {
  const opener = screen.getByTestId('opener')
  opener.focus()
  fireEvent.click(opener)
  return screen.getByTestId('ov') as HTMLDialogElement
}

describe.each<Kind>(['dialog', 'sheet'])('%s modal behaviour', (kind) => {
  test('is a labelled modal dialog; focus goes inside and Tab wraps both ways', () => {
    render(<Harness kind={kind} />)
    const dialog = openFromButton()
    expect(dialog.open).toBe(true)
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(dialog).toHaveAccessibleName('Nouvelle colonne')
    // The first focusable inside (the close button, first in the header), as browsers pick.
    expect(screen.getByTestId('ov-close')).toHaveFocus()
    expect(screen.getByTestId('ov-close')).toHaveAccessibleName('Fermer')

    // Tab on the last element comes back to the first; Shift+Tab on the first goes to the last.
    screen.getByTestId('ov-ok').focus()
    fireEvent.keyDown(screen.getByTestId('ov-ok'), { key: 'Tab' })
    expect(screen.getByTestId('ov-close')).toHaveFocus()
    fireEvent.keyDown(screen.getByTestId('ov-close'), { key: 'Tab', shiftKey: true })
    expect(screen.getByTestId('ov-ok')).toHaveFocus()
    // In the middle, Tab is left to the browser (not prevented).
    screen.getByTestId('ov-first').focus()
    expect(fireEvent.keyDown(screen.getByTestId('ov-first'), { key: 'Tab' })).toBe(true)
  })

  test('Escape closes it and the focus returns to the opener; the page scroll is locked meanwhile', async () => {
    render(<Harness kind={kind} />)
    const html = document.documentElement
    html.style.overflow = 'auto'
    const dialog = openFromButton()
    expect(html.style.overflow).toBe('hidden')
    fireEvent.keyDown(screen.getByTestId('ov-first'), { key: 'Escape' })
    expect(dialog.open).toBe(false)
    expect(screen.queryByTestId('ov-body')).not.toBeInTheDocument()
    expect(screen.getByTestId('opener')).toHaveFocus()
    expect(html.style.overflow).toBe('auto')
    html.style.overflow = ''
  })

  test('the focus returns to the opener only after the dialog is closed (the page is inert before)', () => {
    render(<Harness kind={kind} />)
    const dialog = openFromButton()
    const opener = screen.getByTestId('opener')
    let openWhenFocused: boolean | null = null
    opener.addEventListener('focus', () => {
      openWhenFocused = dialog.open
    })
    fireEvent.keyDown(screen.getByTestId('ov-first'), { key: 'Escape' })
    expect(opener).toHaveFocus()
    expect(openWhenFocused).toBe(false)
  })

  test('an Escape an inner control used (a menu, a search field) does not close it', () => {
    render(<Harness kind={kind} />)
    const dialog = openFromButton()
    const first = screen.getByTestId('ov-first')
    first.addEventListener('keydown', (e) => e.preventDefault())
    fireEvent.keyDown(first, { key: 'Escape' })
    expect(dialog.open).toBe(true)
  })

  test('while busy, Escape and the close button do nothing', () => {
    render(<Harness kind={kind} busy />)
    const dialog = openFromButton()
    expect(screen.getByTestId('ov-close')).toBeDisabled()
    fireEvent.keyDown(screen.getByTestId('ov-first'), { key: 'Escape' })
    expect(dialog.open).toBe(true)
  })

  test('the close button and the scrim close it; initialFocus is honoured', async () => {
    render(<Harness kind={kind} withInitial />)
    let dialog = openFromButton()
    expect(screen.getByTestId('ov-second')).toHaveFocus()
    fireEvent.click(screen.getByTestId('ov-close'))
    expect(dialog.open).toBe(false)
    expect(screen.getByTestId('opener')).toHaveFocus()

    dialog = openFromButton()
    fireEvent.mouseDown(dialog)
    fireEvent.click(dialog)
    expect(dialog.open).toBe(false)
  })
})

test('stacked overlays keep the scroll locked until the last one closes', () => {
  function Two() {
    const [a, setA] = useState(true)
    const [b, setB] = useState(true)
    return (
      <>
        <button data-testid="close-a" onClick={() => setA(false)}>
          a
        </button>
        <button data-testid="close-b" onClick={() => setB(false)}>
          b
        </button>
        <Dialog testId="dlg-a" open={a} onClose={() => setA(false)} title="A" closeLabel="Fermer">
          <p data-testid="dlg-a-text">A</p>
        </Dialog>
        <BottomSheet testId="dlg-b" open={b} onClose={() => setB(false)} title="B" closeLabel="Fermer">
          <p data-testid="dlg-b-text">B</p>
        </BottomSheet>
      </>
    )
  }
  render(<Two />)
  const html = document.documentElement
  expect(html.style.overflow).toBe('hidden')
  fireEvent.click(screen.getByTestId('close-a'))
  expect(html.style.overflow).toBe('hidden')
  fireEvent.click(screen.getByTestId('close-b'))
  expect(html.style.overflow).toBe('')
})

test('dialog parts: icon tile, description, footer note, sizes; Modal is the same component', () => {
  const { container, rerender } = render(
    <Dialog
      testId="pub"
      open
      onClose={() => {}}
      title="Publier les notes"
      closeLabel="Fermer"
      icon="send"
      description="Chaque étudiant concerné reçoit un seul e-mail."
      footerNote="32 étudiants recevront un e-mail"
      footer={<Button testId="pub-ok">Publier 3 colonnes</Button>}
      size="lg"
    >
      <p data-testid="pub-text">…</p>
    </Dialog>,
  )
  const dialog = screen.getByTestId('pub')
  expect(dialog).toHaveClass('rounded-dialog', 'shadow-lg')
  expect(dialog.className).toContain('40rem')
  expect(dialog).toHaveAccessibleDescription('Chaque étudiant concerné reçoit un seul e-mail.')
  expect(screen.getByTestId('pub-title')).toHaveClass('font-display', 'text-title-dialog')
  expect(screen.getByTestId('pub-icon')).toHaveClass('size-10', 'bg-accent-subtle')
  expect(screen.getByTestId('pub-footer')).toHaveClass('bg-surface-subtle', 'border-divider')
  expect(screen.getByTestId('pub-footer-note')).toHaveTextContent('32 étudiants')
  expect(screen.getByTestId('pub-close')).toHaveClass('size-9')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(
    <Modal testId="pub" open onClose={() => {}} title="Archiver ?" closeLabel="Fermer">
      <p data-testid="pub-text-2">…</p>
    </Modal>,
  )
  expect(screen.getByTestId('pub').className).toContain('37.5rem')
  expect(screen.queryByTestId('pub-footer')).not.toBeInTheDocument()
})

test('bottom sheet parts: grabber, leading, description, footer, a visible 44px close', () => {
  const { container } = render(
    <BottomSheet
      testId="rep"
      open
      onClose={() => {}}
      title="Signaler ce message"
      closeLabel="Fermer"
      leading={<span data-testid="rep-tile">!</span>}
      description="Seul l’enseignant reçoit votre signalement."
      footer={
        <Button testId="rep-send" size="lg">
          Envoyer
        </Button>
      }
    >
      <p data-testid="rep-text">Motifs</p>
    </BottomSheet>,
  )
  expect(screen.getByTestId('rep')).toHaveClass('rounded-t-sheet', 'mt-auto')
  expect(screen.getByTestId('rep-grabber')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('rep-grabber')).toHaveClass('w-10', 'h-1.25', 'bg-border-strong')
  expect(screen.getByTestId('rep-title')).toHaveClass('font-display', 'text-title-3')
  expect(screen.getByTestId('rep-close')).toHaveClass('size-11')
  expect(screen.getByTestId('rep-panel').className).toContain('safe-area-inset-bottom')
  expect(screen.getByTestId('rep')).toHaveAccessibleDescription('Seul l’enseignant reçoit votre signalement.')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

describe('useIsPhone', () => {
  const original = window.matchMedia
  let desktop = true
  let listeners: Array<() => void> = []
  beforeEach(() => {
    desktop = true
    listeners = []
    window.matchMedia = ((query: string) => ({
      get matches() {
        return query === DESKTOP_QUERY ? desktop : false
      },
      media: query,
      onchange: null,
      addEventListener: (_: string, fn: () => void) => listeners.push(fn),
      removeEventListener: (_: string, fn: () => void) => (listeners = listeners.filter((l) => l !== fn)),
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia
  })
  afterEach(() => {
    window.matchMedia = original
  })

  test('splits at 768px (48rem) and follows the window', () => {
    expect(DESKTOP_QUERY).toBe('(min-width: 48rem)')
    const { result, unmount } = renderHook(() => useIsPhone())
    expect(result.current).toBe(false)
    act(() => {
      desktop = false
      listeners.forEach((l) => l())
    })
    expect(result.current).toBe(true)
    act(() => {
      desktop = true
      listeners.forEach((l) => l())
    })
    expect(result.current).toBe(false)
    unmount()
    expect(listeners).toHaveLength(0)
  })

  test('without matchMedia (server, old engines) it is the desktop', () => {
    // @ts-expect-error: an engine without matchMedia
    window.matchMedia = undefined
    const { result } = renderHook(() => useIsPhone())
    expect(result.current).toBe(false)
  })
})

test('mobile app header: back link with SPA routing, context above the title, actions; root variant', () => {
  const onNavigate = vi.fn()
  const { container, rerender } = render(
    <MobileAppHeader
      testId="hdr"
      title="Devoir 1 — Plan de sauvegarde"
      context="Date passée · 06/11 23:59 · 20 pts"
      back={{ label: 'Retour', href: '/devoirs', onNavigate }}
      actions={<IconButton testId="hdr-more" label="Plus" icon="more" size="lg" />}
    />,
  )
  const back = screen.getByTestId('hdr-back')
  expect(back).toHaveAttribute('href', '/devoirs')
  expect(back).toHaveAccessibleName('Retour')
  expect(back).toHaveClass('size-11')
  expect(screen.getByTestId('hdr-back-icon')).toHaveClass('rtl:-scale-x-100')
  expect(fireEvent.click(back)).toBe(false) // prevented: the app routes it
  expect(onNavigate).toHaveBeenCalledOnce()
  fireEvent.click(back, { ctrlKey: true }) // a new tab: left to the browser
  expect(onNavigate).toHaveBeenCalledOnce()
  expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Devoir 1')
  expect(screen.getByTestId('hdr-title')).toHaveClass('text-title-2', 'truncate')
  expect(screen.getByTestId('hdr-text').firstElementChild).toBe(screen.getByTestId('hdr-context'))
  expect(screen.getByTestId('hdr')).toHaveClass('sticky')
  expect(screen.getByTestId('hdr').className).toContain('safe-area-inset-top')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(<MobileAppHeader testId="hdr" title="Classes" context="Université Hassan II — FS" sticky={false} />)
  expect(screen.queryByTestId('hdr-back')).not.toBeInTheDocument()
  expect(screen.getByTestId('hdr-title')).toHaveClass('text-title-root')
  expect(screen.getByTestId('hdr-text').lastElementChild).toBe(screen.getByTestId('hdr-context'))
  expect(screen.getByTestId('hdr')).not.toHaveClass('sticky')
})

test('sticky action bar: bottom, safe area, named group when labelled', () => {
  render(
    <StickyActionBar testId="bar" label="Actions du devoir">
      <Button testId="bar-grade" size="lg">
        Noter les 11 rendus
      </Button>
    </StickyActionBar>,
  )
  const bar = screen.getByTestId('bar')
  expect(bar).toHaveClass('sticky', 'border-t')
  expect(bar.className).toContain('safe-area-inset-bottom')
  expect(screen.getByRole('group', { name: 'Actions du devoir' })).toBe(bar)
})

test('the sticky action bar sits above the bottom nav (--bottom-bar-height), which publishes it while it shows', () => {
  const items = [{ id: 'classes', label: 'Classes', href: '/classes', icon: 'classes' as const }]
  const root = document.documentElement
  render(<StickyActionBar testId="bar">x</StickyActionBar>)
  expect(screen.getByTestId('bar')).toHaveClass('bottom-[var(--bottom-bar-height,0px)]')
  const { rerender, unmount } = render(<MobileBottomNav testId="nav" label="Nav" items={items} activeId="classes" variant="sections" />)
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
  rerender(<MobileBottomNav testId="nav" label="Nav" items={items} activeId="classes" />)
  expect(root.style.getPropertyValue('--bottom-bar-height')).toContain('3rem')
  unmount()
  expect(root.style.getPropertyValue('--bottom-bar-height')).toBe('')
})

test('mobile bottom nav: active item, badge dot and count said in the name, SPA routing', () => {
  const onNavigate = vi.fn()
  const { container, rerender } = render(
    <MobileBottomNav
      testId="nav"
      label="Navigation principale"
      activeId="classes"
      onNavigate={onNavigate}
      items={[
        { id: 'classes', label: 'Classes', href: '/classes', icon: 'classes' },
        { id: 'calendar', label: 'Calendrier', href: '/calendar', icon: 'calendar', badge: { label: 'nouveau' } },
        { id: 'courses', label: 'Cours', href: '/courses', icon: 'fileText' },
      ]}
    />,
  )
  expect(screen.getByRole('navigation', { name: 'Navigation principale' })).toHaveClass('bottom-0')
  expect(screen.getByTestId('nav-item-classes')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('nav-item-classes')).toHaveClass('text-accent', 'min-h-12')
  expect(screen.getByTestId('nav-item-calendar')).not.toHaveAttribute('aria-current')
  expect(screen.getByTestId('nav-item-calendar')).toHaveAccessibleName('Calendrier, nouveau')
  expect(screen.getByTestId('nav-item-calendar-badge')).toHaveClass('size-3', 'bg-danger')
  fireEvent.click(screen.getByTestId('nav-item-courses'))
  expect(onNavigate).toHaveBeenCalledWith(expect.objectContaining({ id: 'courses' }))
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(
    <MobileBottomNav
      testId="nav"
      label="Sections de la classe"
      variant="sections"
      activeId="overview"
      items={[
        { id: 'overview', label: 'Aperçu', href: '#', icon: 'dashboard' },
        { id: 'assignments', label: 'Devoirs', href: '#', icon: 'fileText', badge: { label: '12 à noter', count: '12', tone: 'alert' } },
      ]}
    />,
  )
  expect(screen.getByTestId('nav')).toHaveClass('top-[var(--banner-h,0px)]')
  expect(screen.getByTestId('nav-item-overview-indicator')).toHaveClass('bg-accent')
  expect(screen.getByTestId('nav-item-assignments-badge')).toHaveTextContent('12')
  expect(screen.getByTestId('nav-item-assignments-badge')).toHaveClass('bg-count-alert')
  expect(screen.getByTestId('nav-item-assignments')).toHaveAccessibleName('Devoirs, 12 à noter')
})

test('breadcrumb: links, separators hidden, the current page; back link', () => {
  const onNavigate = vi.fn()
  const { container } = render(
    <>
      <Breadcrumb
        testId="crumbs"
        label="Fil d’Ariane"
        onNavigate={onNavigate}
        items={[
          { id: 'classes', label: 'Classes', href: '/classes' },
          { id: 'class', label: 'L3 Informatique — Algorithmique', href: '/classes/1' },
          { id: 'here', label: 'Discussion' },
        ]}
      />
      <BackLink testId="up" href="/devoirs" label="Devoirs · GI2" />
    </>,
  )
  expect(screen.getByRole('navigation', { name: 'Fil d’Ariane' })).toBeInTheDocument()
  expect(screen.getByTestId('crumbs-item-classes-li').querySelector('[aria-hidden]')).toBeNull()
  expect(screen.getByTestId('crumbs-item-class-sep')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('crumbs-item-here')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('crumbs-item-here')).toHaveClass('text-fg')
  fireEvent.click(screen.getByTestId('crumbs-item-class'))
  expect(onNavigate).toHaveBeenCalledWith(expect.objectContaining({ id: 'class' }))
  expect(screen.getByTestId('up')).toHaveAttribute('href', '/devoirs')
  expect(screen.getByTestId('up-icon')).toHaveClass('rtl:-scale-x-100')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('page header: trail, title aside and meta line; page container column', () => {
  const { container } = render(
    <PageContainer testId="page">
      <PageHeader
        testId="ph"
        title="Devoir 1 — Plan de sauvegarde et de restauration"
        breadcrumb={<BackLink testId="ph-up" href="#" label="Devoirs" />}
        titleAside={<span data-testid="ph-pill">Date passée</span>}
        meta={['20 pts · Contrôle continu', 'à rendre le 06/11/2026 23:59']}
        actions={<Button testId="ph-publish">Publier les notes</Button>}
      />
    </PageContainer>,
  )
  expect(screen.getByTestId('ph-title')).toHaveClass('font-display', 'md:text-title-1')
  expect(screen.getByTestId('ph-crumbs')).toContainElement(screen.getByTestId('ph-up'))
  expect(screen.getByTestId('ph-aside')).toHaveTextContent('Date passée')
  expect(screen.getByTestId('ph-meta-1')).toHaveTextContent('à rendre le')
  expect(screen.getByTestId('page')).toHaveClass('px-4', 'md:px-7', 'pb-10')
  expect(screen.getByTestId('page-column')).toHaveClass('max-w-page', 'mx-auto')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the close event of a native Escape still reaches the caller once', async () => {
  const onClose = vi.fn()
  render(
    <Dialog testId="nat" open onClose={onClose} title="T" closeLabel="Fermer">
      <p data-testid="nat-text">x</p>
    </Dialog>,
  )
  act(() => (screen.getByTestId('nat') as HTMLDialogElement).close())
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
})
