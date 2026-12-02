import { fireEvent, screen } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { block, LIGHT, names } from '../test/tokens-css'

test('the kit gallery renders every component with unique test ids (dev only route)', async () => {
  const { container } = renderApp('/dev/kit')
  expect(await screen.findByTestId('kit-gallery')).toBeInTheDocument()
  for (const id of ['tokens', 'buttons', 'icon-buttons', 'fields', 'search', 'menus', 'badges', 'avatars', 'cards', 'icons', 'overlays', 'tabs', 'table', 'states']) {
    expect(screen.getByTestId(`kit-section-${id}`)).toBeInTheDocument()
  }
  // The kit primitives (UX0-T04), every variant in a light and a dark panel.
  for (const theme of ['light', 'dark']) {
    for (const id of ['buttons', 'icon-buttons', 'fields', 'search', 'menus', 'badges', 'avatars', 'tabs', 'cards', 'icons']) {
      expect(screen.getByTestId(`kit-${theme}-${id}`)).toHaveClass(theme)
    }
    for (const v of ['primary', 'dark', 'secondary', 'ghost', 'danger-text', 'danger-outline']) {
      expect(screen.getByTestId(`kit-${theme}-buttons-md-${v}`)).toBeInTheDocument()
      expect(screen.getByTestId(`kit-${theme}-buttons-sm-${v}`)).toBeInTheDocument()
    }
    expect(screen.getByTestId(`kit-${theme}-buttons-on-dark-group`)).toBeInTheDocument()
    expect(screen.getByTestId(`kit-${theme}-buttons-lg-primary`)).toBeInTheDocument()
    expect(screen.getByTestId(`kit-${theme}-icons-users-icon`)).toBeInTheDocument()
    expect(screen.getByTestId(`kit-${theme}-avatars-online-more`)).toHaveTextContent('+8 en ligne')
  }
  // The kit additions (UX0-T05), every variant in a light and a dark panel.
  const additions = ['switches', 'segmented', 'chips', 'radio-cards', 'stats', 'progress', 'answer-tiles', 'room-cards', 'list-rows', 'selection', 'steppers', 'banners', 'codes', 'days', 'pagination', 'empty-state']
  for (const id of additions) expect(screen.getByTestId(`kit-section-${id}`)).toBeInTheDocument()
  for (const theme of ['light', 'dark']) {
    const p = (id: string) => `kit-${theme}-${id}`
    for (const id of additions) expect(screen.getByTestId(p(id))).toHaveClass(theme)
    expect(screen.getByTestId(p('switches-absences'))).toHaveAttribute('role', 'switch')
    expect(screen.getByTestId(p('switches-bare-on'))).toBeChecked()
    for (const id of ['presence', 'calendar', 'students']) expect(screen.getByTestId(p(`segmented-${id}`))).toHaveAttribute('role', 'tablist')
    expect(screen.getByTestId(p('segmented-language'))).toHaveAttribute('role', 'radiogroup')
    expect(screen.getByTestId(p('segmented-students-requests-count'))).toHaveTextContent('3')
    expect(screen.getByTestId(p('chips-all'))).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId(p('chips-all-count'))).toHaveTextContent('38')
    expect(screen.getByTestId(p('answer-tiles-tile-a'))).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId(p('answer-tiles-tile-typing'))).toHaveTextContent('en cours d’écriture')
    expect(screen.getByTestId(p('room-cards-cell-a1'))).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId(p('room-cards-card-b-asking'))).toHaveAttribute('aria-label', 'Demande de l’aide')
    expect(screen.getByTestId(p('answer-tiles-chip-1'))).toHaveAttribute('aria-label', 'Exercice 1 : rendu')
    expect(screen.getByTestId(p('chips-gi2-swatch'))).toHaveClass('bg-category-cc')
    for (const g of ['ratt', 'see', 'decision', 'reason']) expect(screen.getByTestId(p(`radio-cards-${g}`)).tagName).toBe('FIELDSET')
    expect(screen.getByTestId(p('radio-cards-decision-delete-icon'))).toBeInTheDocument()
    expect(screen.getByTestId(p('stats-quiz-value'))).toHaveTextContent('13,4/20')
    expect(screen.getByTestId(p('stats-students-note-dot'))).toBeInTheDocument()
    for (const tone of ['accent', 'success', 'danger', 'warning', 'lg', 'stacked', 'labs']) expect(screen.getByTestId(p(`progress-${tone}`))).toHaveAttribute('role', 'progressbar')
    expect(screen.getByTestId(p('list-rows-entity-ar-chevron'))).toBeInTheDocument()
    expect(screen.getByTestId(p('list-rows-item-d2-title'))).toHaveClass('text-heading')
    expect(screen.getByTestId(p('selection-bar'))).toHaveAttribute('role', 'group')
    expect(screen.getByTestId(p('selection-remove'))).toHaveClass('text-inverse-danger-fg')
    for (const id of ['single', 'points', 'phone']) expect(screen.getByTestId(p(`steppers-${id}`))).toHaveAttribute('role', 'group')
    for (const tone of ['warning', 'danger', 'info', 'success']) expect(screen.getByTestId(p(`banners-${tone}`))).toBeInTheDocument()
    for (const size of ['md', 'lg', 'xl']) expect(screen.getByTestId(p(`codes-${size}`))).toHaveClass('font-mono')
    expect(screen.getByTestId(p('days-today'))).toHaveAccessibleName('jeudi 19 novembre')
    expect(screen.getByTestId(p('pagination-pages-range'))).toHaveTextContent('1–10 sur 36')
    expect(screen.getByTestId(p('pagination-all-count'))).toHaveTextContent('12 sur 38 · Afficher tout')
    expect(screen.getByTestId(p('empty-state-state-title'))).toHaveTextContent('Aucun devoir')
  }
  // Overlays, phone patterns and layout (UX0-T06), in both themes.
  const overlays = ['tooltips', 'dialogs', 'sheets', 'app-headers', 'action-bars', 'bottom-navs', 'breadcrumbs', 'page-headers']
  for (const id of overlays) expect(screen.getByTestId(`kit-section-${id}`)).toBeInTheDocument()
  for (const theme of ['light', 'dark']) {
    const p = (id: string) => `kit-${theme}-${id}`
    for (const id of overlays) expect(screen.getByTestId(p(id))).toHaveClass(theme)
    expect(screen.getByTestId(p('app-headers-back-header-back'))).toHaveAccessibleName('Retour')
    expect(screen.getByTestId(p('app-headers-root-header-title'))).toHaveClass('text-title-root')
    expect(screen.getByTestId(p('action-bars-two-bar'))).toContainElement(screen.getByTestId(p('action-bars-two-publish')))
    expect(screen.getByTestId(p('bottom-navs-app-nav-item-classes'))).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId(p('bottom-navs-sections-nav-item-assignments-badge'))).toHaveTextContent('12')
    expect(screen.getByTestId(p('breadcrumbs-trail-nav-item-here'))).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId(p('page-headers-detail-header-meta-2'))).toHaveTextContent('à rendre')
    fireEvent.focus(screen.getByTestId(p('tooltips-warning-trigger')))
    expect(screen.getByTestId(p('tooltips-warning-reason'))).toHaveTextContent('Absences non justifiées : 4 (seuil : 2)')
    fireEvent.click(screen.getByTestId(p('dialogs-open-publish')))
    expect((screen.getByTestId(p('dialogs-publish')) as HTMLDialogElement).open).toBe(true)
    expect(screen.getByTestId(p('dialogs-publish-footer-note'))).toHaveTextContent('32 étudiants')
    fireEvent.click(screen.getByTestId(p('dialogs-publish-close')))
    fireEvent.click(screen.getByTestId(p('sheets-open-report')))
    expect(screen.getByTestId(p('sheets-report-grabber'))).toBeInTheDocument()
    fireEvent.click(screen.getByTestId(p('sheets-report-close')))
  }
  expect(screen.getByTestId('kit-table-row-b2')).toBeInTheDocument()
  // Every design token, in a light and a dark panel.
  expect(screen.getByTestId('kit-tokens-light')).toHaveClass('light')
  expect(screen.getByTestId('kit-tokens-dark')).toHaveClass('dark')
  for (const theme of ['light', 'dark']) {
    for (const name of ['canvas', 'surface-subtle', 'divider', 'fg-secondary', 'accent-soft', 'todo-fg', 'danger-border', 'category-tp', 'projection-bg', 'danger-faint', 'warning-banner-border', 'cyan-fg', 'draft']) {
      expect(screen.getByTestId(`kit-tokens-${theme}-swatch-${name}`)).toBeInTheDocument()
    }
    expect(screen.getByTestId(`kit-tokens-${theme}-avatar-sand`)).toBeInTheDocument()
    expect(screen.getByTestId(`kit-tokens-${theme}-elevation-glow`)).toBeInTheDocument()
  }
  // No alias of index.css is missing from the gallery.
  const missing = names(block(LIGHT))
    .map((n) => n.slice(2))
    .filter((n) => !n.startsWith('elevation-') && !n.startsWith('avatar-'))
    .filter((n) => !screen.queryByTestId(`kit-tokens-light-swatch-${n}`) || !screen.queryByTestId(`kit-tokens-dark-swatch-${n}`))
  expect(missing).toEqual([])
  expect(screen.getByTestId('kit-type-title-1-sample')).toHaveClass('font-display', 'text-title-1')
  expect(screen.getByTestId('kit-radius-control')).toHaveClass('rounded-control')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('kit-toast-info'))
  expect(screen.getByTestId('kit-toasts-item-1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('kit-open-modal'))
  expect((screen.getByTestId('kit-modal') as HTMLDialogElement).open).toBe(true)
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  // The whole gallery (~2.5 s alone) runs longer when the suite loads the machine.
}, 20_000)

test('the layout demos render', async () => {
  // jsdom's matchMedia matches nothing: /dev/shell shows its phone page.
  const shell = renderApp('/dev/shell')
  expect(await screen.findByTestId('shell-phone-header')).toBeInTheDocument()
  expect(screen.getByTestId('shell-phone-nav')).toBeInTheDocument()
  expect(screen.getByTestId('shell-phone-actions')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('shell-phone-more'))
  expect((screen.getByTestId('shell-sheet') as HTMLDialogElement).open).toBe(true)
  expectNoDuplicateTestIds(shell.container)
  expectEveryElementHasTestId(shell.container)
  shell.unmount()

  const { container, unmount } = renderApp('/dev/app-shell')
  expect(await screen.findByTestId('demo-shell-rail')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  unmount()

  const student = renderApp('/dev/student-shell')
  expect(await screen.findByTestId('demo-student-tabbar')).toBeInTheDocument()
  expectNoDuplicateTestIds(student.container)
  student.unmount()

  const auth = renderApp('/dev/auth')
  expect(await screen.findByTestId('demo-auth-card')).toBeInTheDocument()
  expectNoDuplicateTestIds(auth.container)
  expectEveryElementHasTestId(auth.container)
})

test('/dev/shell from 768px: the desktop page, with the phone page in a frame under it', async () => {
  const original = window.matchMedia
  window.matchMedia = ((query: string) => ({ ...original(query), matches: query === '(min-width: 48rem)' })) as typeof window.matchMedia
  try {
    const { container } = renderApp('/dev/shell')
    expect(await screen.findByTestId('shell-desktop-header')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('shell-desktop-add'))
    expect(screen.getByTestId('shell-desktop-column')).toHaveClass('max-w-page')
    expect(screen.getByTestId('shell-desktop-crumbs-item-here')).toHaveAttribute('aria-current', 'page')
    expect((screen.getByTestId('shell-dialog') as HTMLDialogElement).open).toBe(true)
    expect(screen.getByTestId('shell-demo-phone')).toContainElement(screen.getByTestId('shell-phone-nav'))
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  } finally {
    window.matchMedia = original
  }
})

