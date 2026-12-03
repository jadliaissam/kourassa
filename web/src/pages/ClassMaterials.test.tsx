import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, vi } from 'vitest'
import { renderApp } from '../test/renderApp'
import { type NodeSpec, supportsBackend } from '../test/supportsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The class's Supports tab (M2-T06, UX6-T02, UX6-T05) at a desktop width: the
// overview, the one-click visibility switch and its schedule popover, the
// undo toast, the student view, bulk release, the notification switch and the
// "not finished" card. The phone layout is in ClassMaterialsPhone.test.tsx.
stubDesktopViewport()

afterEach(() => {
  vi.useRealTimers()
})

const URL = '/workspace/org-a/classes/k?tab=materials'
const specs = (): NodeSpec[] => [
  {
    id: 'a', title: 'Intro', mode: 'hidden', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }, { id: 'i2', title: 'Wikipédia', kind: 'link' }],
    chapters: [{ id: 'a1', title: 'Histoire', mode: 'visible', items: [{ id: 'i3', title: 'Cours 1', kind: 'video', done: 3 }] }],
  },
  { id: 'b', title: 'Tris', mode: 'visible', items: [{ id: 'i4', title: 'Tri fusion', done: 30 }], chapters: [{ id: 'b1', title: 'Rapide', mode: 'scheduled', opens_at: '2030-01-01T09:00:00Z' }] },
]
const body = (calls: (k: string) => [unknown, RequestInit?][], key: string, n = 0) => JSON.parse(String(calls(key)[n]![1]!.body)) as Record<string, unknown>
const undo = () => document.querySelector<HTMLButtonElement>('[data-testid^="toasts-action-"]')!

test('the overview: progress, counts, state pills, inherited state, completion; items are read-only under their parent', async () => {
  supportsBackend({ specs: specs() })
  const { container } = renderApp(URL)
  // The first render of the file also loads the route's modules: a longer wait.
  expect(await screen.findByTestId('materials-node-a-status', {}, { timeout: 10_000 })).toHaveTextContent('Masqué')
  // The chapter of a hidden section carries the inherited state: a lock and its tooltip.
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-a1-status-wrap')).toHaveAttribute('title', 'Hérité : l’élément parent est masqué')
  expect(screen.getByTestId('materials-node-a1-status-icon')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-status-wrap')).toHaveAttribute('title', 'Invisible pour les étudiants')
  expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Visible')
  expect(screen.getByTestId('materials-node-b1-status')).toHaveTextContent('Ouvre le 1 janv. 2030, 09:00')
  expect(screen.getByTestId('materials-progress-percent')).toHaveTextContent('100')
  expect(screen.getByTestId('materials-progress-detail')).toHaveTextContent('30 / 30 marqués terminés · 1 contenu visible · 30 étudiants')
  expect(screen.getByTestId('materials-filters-all-count')).toHaveTextContent('4')
  expect(screen.getByTestId('materials-filters-visible-count')).toHaveTextContent('1')
  expect(screen.getByTestId('materials-filters-scheduled-count')).toHaveTextContent('1')
  expect(screen.getByTestId('materials-filters-hidden-count')).toHaveTextContent('2')
  expect(screen.queryByTestId('materials-filters-after_item')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-node-b-completed')).toHaveTextContent('30 / 30 terminé')
  expect(screen.getByTestId('materials-node-a-note')).toHaveTextContent('Section masquée')
  // Items: listed with their kind and progress, pill of the parent, no control of their own.
  expect(screen.getByTestId('materials-item-i1-done')).toHaveTextContent('12 / 30 terminé')
  expect(screen.getByTestId('materials-item-i1-pct')).toHaveTextContent('40 %')
  expect(screen.getByTestId('materials-item-i2-kind-label')).toHaveTextContent('Lien')
  expect(screen.getByTestId('materials-item-i2-done')).toHaveTextContent('0 / 30 terminé')
  expect(screen.queryByTestId('materials-item-i2-last')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-item-i1-last')).toBeInTheDocument()
  expect(screen.getByTestId('materials-item-i1-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-item-i1-status-wrap')).toHaveAttribute('title', 'Hérité : l’élément parent est masqué')
  expect(screen.getByTestId('materials-item-i4-status')).toHaveTextContent('Visible')
  expect(screen.queryByTestId('materials-item-i1-vis')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-edit-course')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a chapter under a scheduled section inherits its date', async () => {
  supportsBackend({
    specs: [{ id: 's', title: 'Plus tard', mode: 'scheduled', opens_at: '2030-02-01T08:00:00Z', chapters: [{ id: 'c', title: 'Tôt', mode: 'scheduled', opens_at: '2030-01-01T08:00:00Z' }, { id: 'v', title: 'Libre', mode: 'visible' }] }],
  })
  renderApp(URL)
  expect(await screen.findByTestId('materials-node-c-status')).toHaveTextContent('Ouvre le 1 févr. 2030, 08:00')
  expect(screen.getByTestId('materials-node-c-status-wrap').getAttribute('title')).toContain('Hérité : suit la publication du parent')
  expect(screen.getByTestId('materials-node-v-status')).toHaveTextContent('Ouvre le 1 févr. 2030, 08:00')
  expect(screen.getByTestId('materials-filters-scheduled-count')).toHaveTextContent('3')
})

test('a filter narrows the list to the matching sections and chapters', async () => {
  supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-filters-scheduled'))
  expect(screen.getByTestId('materials-section-b')).toBeInTheDocument()
  expect(screen.getByTestId('materials-chapter-b1')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-section-a')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-chapter-a1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-filters-hidden'))
  expect(screen.getByTestId('materials-section-a')).toBeInTheDocument()
  expect(screen.getByTestId('materials-chapter-a1')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-section-b')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-filters-all'))
  fireEvent.click(screen.getByTestId('materials-toggle-all'))
  expect(screen.queryByTestId('materials-chapter-b1')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-toggle-all')).toHaveTextContent('Tout déplier')
  fireEvent.click(screen.getByTestId('materials-toggle-all'))
  expect(screen.getByTestId('materials-chapter-b1')).toBeInTheDocument()
})

test('an empty course', async () => {
  supportsBackend({ specs: [] })
  renderApp(URL)
  expect(await screen.findByTestId('materials-empty')).toBeInTheDocument()
  expect(screen.getByTestId('materials-empty-edit')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expect(screen.getByTestId('materials-progress-none')).toHaveTextContent('Aucun contenu')
  expect(screen.queryByTestId('materials-not-finished')).not.toBeInTheDocument()
})

test('an empty section and an empty chapter point to the course page', async () => {
  supportsBackend({ specs: [{ id: 's', title: 'Vide', mode: 'visible', chapters: [{ id: 'c', title: 'Aussi vide', mode: 'visible' }] }, { id: 'e', title: 'Rien', mode: 'visible' }] })
  renderApp(URL)
  expect(await screen.findByTestId('materials-node-c-empty')).toHaveTextContent('Chapitre vide')
  expect(screen.getByTestId('materials-node-c-empty-edit')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expect(screen.getByTestId('materials-node-e-empty')).toHaveTextContent('Section vide')
})

test('visible now: one PUT, the pill follows, and the undo restores the previous release with the same PUT', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  const toggle = await screen.findByTestId('materials-node-a-vis-visible')
  expect(screen.getByTestId('materials-node-a-vis-hidden')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(toggle)
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Visible'))
  expect(body(calls, 'PUT /app/classes/k/materials/a')).toEqual({ mode: 'visible' })
  expect(screen.getByTestId('materials-node-a1-status-wrap')).not.toHaveAttribute('title', 'Hérité : l’élément parent est masqué')
  expect(await screen.findByText('« Intro » est visible pour les étudiants.')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-vis-visible')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(undo())
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/a')).toHaveLength(2))
  expect(body(calls, 'PUT /app/classes/k/materials/a', 1)).toEqual({ mode: 'hidden' })
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Masqué'))
  expect(await screen.findByText('Modification annulée.')).toBeInTheDocument()
})

test('hiding says that the content goes with it; clicking the current state sends nothing', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a-vis-hidden'))
  expect(calls('PUT /app/classes/k/materials/a')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-node-b-vis-hidden'))
  await waitFor(() => expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Masqué'))
  expect(await screen.findByText('« Tris » est masqué pour les étudiants, avec tout son contenu.')).toBeInTheDocument()
  expect(body(calls, 'PUT /app/classes/k/materials/b')).toEqual({ mode: 'hidden' })
})

test('the schedule popover: quick picks come from today in the org zone, then Programmer sends the date', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  // Thursday 2026-12-03, 23:30 in Honolulu is already Friday in UTC: the day is the org's.
  vi.setSystemTime(new Date('2026-12-04T09:30:00Z'))
  const { calls } = supportsBackend({ specs: specs(), zone: 'Pacific/Honolulu' })
  const { container } = renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a-vis-scheduled'))
  expect(screen.getByTestId('materials-node-a-sched')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-sched-hint')).toHaveTextContent('« Intro » apparaîtra automatiquement')
  expect(screen.getByTestId('materials-node-a-sched-zone')).toHaveTextContent('Pacific/Honolulu')
  // Today (Honolulu) is Thursday 3 December: tomorrow, next Monday, in a week.
  expect(screen.getByTestId('materials-node-a-sched-date')).toHaveValue('2026-12-04')
  fireEvent.click(screen.getByTestId('materials-node-a-sched-quick-monday'))
  expect(screen.getByTestId('materials-node-a-sched-date')).toHaveValue('2026-12-07')
  expect(screen.getByTestId('materials-node-a-sched-time')).toHaveValue('08:00')
  fireEvent.click(screen.getByTestId('materials-node-a-sched-quick-week'))
  expect(screen.getByTestId('materials-node-a-sched-date')).toHaveValue('2026-12-10')
  fireEvent.click(screen.getByTestId('materials-node-a-sched-quick-tomorrow'))
  expect(screen.getByTestId('materials-node-a-sched-quick-tomorrow')).toHaveAttribute('aria-pressed', 'true')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('materials-node-a-sched-time'), { target: { value: '09:15' } })
  expect(calls('PUT /app/classes/k/materials/a')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-node-a-sched-confirm'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/a')).toHaveLength(1))
  expect(body(calls, 'PUT /app/classes/k/materials/a')).toEqual({ mode: 'scheduled', opens_at: '2026-12-04T09:15' })
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Ouvre le 4 déc. 2026, 09:15'))
  expect(screen.queryByTestId('materials-node-a-sched')).not.toBeInTheDocument()
  expect(await screen.findByText(/« Intro » sera publié le 4 déc\. 2026, 09:15, avec tout son contenu\./)).toBeInTheDocument()
  // Reopened, it starts from the saved wall clock, and Annuler closes it with no call.
  fireEvent.click(screen.getByTestId('materials-node-a-vis-scheduled'))
  expect(screen.getByTestId('materials-node-a-sched-date')).toHaveValue('2026-12-04')
  expect(screen.getByTestId('materials-node-a-sched-time')).toHaveValue('09:15')
  fireEvent.click(screen.getByTestId('materials-node-a-sched-cancel'))
  expect(screen.queryByTestId('materials-node-a-sched')).not.toBeInTheDocument()
  expect(calls('PUT /app/classes/k/materials/a')).toHaveLength(1)
})

test('the schedule popover closes on Escape and on a click outside', async () => {
  supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a-vis-scheduled'))
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByTestId('materials-node-a-sched')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-node-a-vis-scheduled'))
  fireEvent.pointerDown(screen.getByTestId('materials-title'))
  expect(screen.queryByTestId('materials-node-a-sched')).not.toBeInTheDocument()
})

test('a scheduled date is undone to the date before', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-b1-vis-scheduled'))
  fireEvent.change(screen.getByTestId('materials-node-b1-sched-date'), { target: { value: '2030-11-20' } })
  fireEvent.change(screen.getByTestId('materials-node-b1-sched-time'), { target: { value: '08:00' } })
  fireEvent.click(screen.getByTestId('materials-node-b1-sched-confirm'))
  await waitFor(() => expect(screen.getByTestId('materials-node-b1-status')).toHaveTextContent('Ouvre le 20 nov. 2030, 08:00'))
  fireEvent.click(undo())
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/b1')).toHaveLength(2))
  expect(body(calls, 'PUT /app/classes/k/materials/b1', 1)).toEqual({ mode: 'scheduled', opens_at: '2030-01-01T09:00' })
  await waitFor(() => expect(screen.getByTestId('materials-node-b1-status')).toHaveTextContent('Ouvre le 1 janv. 2030, 09:00'))
})

test('while the org zone is unknown, no date field and no control is drawn', async () => {
  const api = supportsBackend({ specs: specs(), zone: 'Pacific/Honolulu' })
  const before = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) => (String(input).endsWith('/app/me/orgs') ? new Promise<Response>(() => {}) : before(input, init)))
  renderApp(URL)
  expect(await screen.findByTestId('materials-zone-loading')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-a-vis-scheduled')).not.toBeInTheDocument()
})

// M10-T06b: "Après un élément", now inside the schedule popover.
const afterSpecs = (): NodeSpec[] => [
  { id: 'a', title: 'Intro', mode: 'visible', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }, { id: 'i2', title: 'Wikipédia', kind: 'link' }] },
  { id: 'b', title: 'Tris', mode: 'hidden', items: [{ id: 'i3', title: 'Cours tris' }] },
  { id: 'c', title: 'Graphes', mode: 'hidden', items: [{ id: 'i4', title: 'Cours graphes' }] },
  { id: 'd', title: 'Arbres', mode: 'after_item', opens_at: '2026-12-01T09:00:00Z', prerequisite: { id: 'i1', title: 'Bienvenue' } },
]
const openAfter = async (n: string) => {
  fireEvent.click(await screen.findByTestId(`materials-node-${n}-vis-scheduled`))
  fireEvent.click(screen.getByTestId(`materials-node-${n}-sched-mode-after`))
}

test('after an item: only items of earlier visible or scheduled sections, grouped; the saved rule shows', async () => {
  const { calls } = supportsBackend({ specs: afterSpecs() })
  const { container } = renderApp(URL)
  expect(await screen.findByTestId('materials-node-d-rule')).toHaveTextContent('S’ouvre après « Bienvenue », pas avant le')
  expect(screen.getByTestId('materials-node-d-status')).toHaveTextContent('Après un élément')
  expect(screen.getByTestId('materials-filters-after_item-count')).toHaveTextContent('1')
  await openAfter('c')
  expect(calls('PUT /app/classes/k/materials/c')).toHaveLength(0)
  expect(screen.getByTestId('materials-node-c-sched-confirm')).toBeDisabled()
  expect(screen.getByTestId('materials-node-c-sched-prerequisite-option-i1')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-c-sched-prerequisite-option-i2')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-c-sched-prerequisite-option-i3')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-c-sched-prerequisite-option-i4')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-node-c-sched-prerequisite-group-0')).toHaveAttribute('label', 'Intro')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('materials-node-c-sched-prerequisite'), { target: { value: 'i2' } })
  fireEvent.change(screen.getByTestId('materials-node-c-sched-notbefore'), { target: { value: '2026-12-02T10:30' } })
  fireEvent.click(screen.getByTestId('materials-node-c-sched-confirm'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/c')).toHaveLength(1))
  expect(body(calls, 'PUT /app/classes/k/materials/c')).toEqual({ mode: 'after_item', prerequisite_item_id: 'i2', opens_at: '2026-12-02T10:30' })
  expect(await screen.findByText('« Graphes » s’ouvrira après « Wikipédia », avec tout son contenu.')).toBeInTheDocument()
  // The first section has no earlier section: nothing to choose.
  await openAfter('a')
  expect(screen.getByTestId('materials-node-a-sched-prerequisite-hint')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-sched-confirm')).toBeDisabled()
})

test('after an item: the popover opens on the saved rule, a scheduled date is not carried into "Pas avant"', async () => {
  supportsBackend({
    specs: [
      { id: 'a', title: 'Intro', mode: 'visible', items: [{ id: 'i1', title: 'Bienvenue' }] },
      {
        id: 'h', title: 'Masquée', mode: 'hidden', items: [],
        chapters: [{ id: 'hc', title: 'Ch', mode: 'visible' }, { id: 'ha', title: 'Ch après', mode: 'after_item', prerequisite: { id: 'i1', title: 'Bienvenue' } }],
      },
      { id: 'b', title: 'Tris', mode: 'scheduled', opens_at: '2030-01-01T10:00:00Z' },
    ],
  })
  renderApp(URL)
  expect(await screen.findByTestId('materials-node-hc-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-ha-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-ha-status-wrap')).toHaveAttribute('title', 'Hérité : l’élément parent est masqué')
  fireEvent.click(screen.getByTestId('materials-node-ha-vis-scheduled'))
  expect(screen.getByTestId('materials-node-ha-sched-prerequisite')).toHaveValue('i1')
  fireEvent.click(screen.getByTestId('materials-node-ha-sched-cancel'))
  fireEvent.click(screen.getByTestId('materials-node-b-vis-scheduled'))
  expect(screen.getByTestId('materials-node-b-sched-date')).toHaveValue('2030-01-01')
  fireEvent.click(screen.getByTestId('materials-node-b-sched-mode-after'))
  expect(screen.getByTestId('materials-node-b-sched-notbefore')).toHaveValue('')
})

test.each([
  ['invalid_prerequisite', 400, 'Cet élément n’appartient pas au cours de la classe.'],
  ['prerequisite_not_earlier', 400, 'Choisissez un élément d’une section située avant celle-ci dans le cours.'],
  ['prerequisite_hidden', 409, 'La section de cet élément doit d’abord être visible ou programmée pour tous les étudiants de la classe.'],
  ['prerequisite_in_use', 409, 'Un autre contenu de la classe s’ouvre après un élément de cette section : modifiez d’abord celui-là.'],
])('after an item: the refusal %s is explained and the popover stays open', async (code, status, message) => {
  const api = supportsBackend({ specs: afterSpecs() })
  const base = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) =>
    init?.method === 'PUT' && String(input).endsWith('/materials/c') ? Promise.resolve(new Response(JSON.stringify({ error: { code, message: 'x' } }), { status, headers: { 'Content-Type': 'application/json' } })) : base(input, init),
  )
  renderApp(URL)
  await openAfter('c')
  fireEvent.change(screen.getByTestId('materials-node-c-sched-prerequisite'), { target: { value: 'i1' } })
  fireEvent.click(screen.getByTestId('materials-node-c-sched-confirm'))
  expect(await screen.findByTestId('materials-node-c-sched-error')).toHaveTextContent(message)
  expect(screen.getByTestId('materials-node-c-sched-prerequisite')).toHaveValue('i1')
  expect(screen.getByTestId('materials-node-c-sched')).toBeInTheDocument()
})

test('a refusal on the one-click switch is said in a toast and the pill stays', async () => {
  const api = supportsBackend({ specs: afterSpecs() })
  const base = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) =>
    init?.method === 'PUT' && String(input).endsWith('/materials/a')
      ? Promise.resolve(new Response(JSON.stringify({ error: { code: 'prerequisite_in_use', message: 'x' } }), { status: 409, headers: { 'Content-Type': 'application/json' } }))
      : base(input, init),
  )
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a-vis-hidden'))
  expect(await screen.findByText(/Un autre contenu de la classe s’ouvre après un élément de cette section/)).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Visible')
})

test('the student view shows only what the whole class sees, without controls, and can be left', async () => {
  supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-preview'))
  expect(screen.getByTestId('materials-preview-banner')).toHaveTextContent('Vue étudiant.')
  expect(screen.getByTestId('materials-preview-note')).toHaveTextContent('3 éléments masqués ou programmés')
  expect(screen.getByTestId('materials-section-b')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-section-a')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-chapter-b1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-b-vis')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-filters')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-item-i4')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-preview-exit'))
  expect(screen.queryByTestId('materials-preview-banner')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-section-a')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-b-vis')).toBeInTheDocument()
})

test('hide all: a confirmation explains it, then one call; the pills follow the refetch', async () => {
  const { calls } = supportsBackend({ specs: specs(), bulkChanged: 3 })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-hide-all'))
  expect(screen.getByTestId('materials-bulk-confirm-message')).toHaveTextContent('Toutes les sections et tous les chapitres redeviennent invisibles')
  expect(calls('POST /app/classes/k/materials/release')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(body(calls, 'POST /app/classes/k/materials/release')).toEqual({ mode: 'hidden' })
  await waitFor(() => expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Masqué'))
  expect(await screen.findByText('3 sections ou chapitres sont maintenant masqués.')).toBeInTheDocument()
})

test('show all: cancelling sends nothing; the notification line follows the switch', async () => {
  const { calls } = supportsBackend({ specs: specs(), notify: false })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-show-all'))
  expect(screen.getByTestId('materials-bulk-confirm-notify')).toHaveTextContent('ne seront pas prévenus')
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-cancel'))
  expect(calls('POST /app/classes/k/materials/release')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-show-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(body(calls, 'POST /app/classes/k/materials/release')).toEqual({ mode: 'visible' })
})

test('a bulk hide refused with prerequisite_in_use says why in the dialog, which stays open', async () => {
  supportsBackend({ specs: afterSpecs(), bulkError: { status: 409, code: 'prerequisite_in_use' } })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-hide-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  expect(await screen.findByTestId('materials-bulk-confirm-error')).toHaveTextContent('Un autre contenu de la classe s’ouvre après un élément de cette section')
  expect(screen.getByTestId('materials-bulk-confirm')).toBeInTheDocument()
})

test('a bulk call that changes nothing says so', async () => {
  supportsBackend({ specs: specs(), bulkChanged: 0 })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-show-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  expect(await screen.findByText('Rien n’a changé : tout était déjà dans cet état.')).toBeInTheDocument()
})

test('the notification switch: on by default, saved on change', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  const sw = await screen.findByTestId('materials-notify')
  expect(sw).toBeChecked()
  expect(screen.getByTestId('materials-notify-field')).toHaveTextContent('Notifier la classe quand du contenu est publié')
  fireEvent.click(sw)
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/settings')).toHaveLength(1))
  expect(body(calls, 'PUT /app/classes/k/materials/settings')).toEqual({ notify_on_release: false })
  await waitFor(() => expect(screen.getByTestId('materials-notify')).not.toBeChecked())
})

const people = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `m${i}`, display_name: `Étudiant ${i}`, email: `e${i}@x.test` }))

test('not finished: a count, a list opened on demand, paged with "Afficher plus"', async () => {
  const { calls } = supportsBackend({ specs: specs(), notFinished: people(5), pageSize: 3 })
  renderApp(URL)
  expect(await screen.findByTestId('materials-not-finished-summary')).toHaveTextContent('5 étudiants n’ont rien marqué comme terminé')
  expect(screen.getByTestId('materials-not-finished-head-title')).toHaveTextContent('N’ont rien terminé')
  expect(calls('GET /app/classes/k/materials/not-finished')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-not-finished-toggle'))
  const list = await screen.findByTestId('materials-not-finished-students')
  expect(within(list).getAllByRole('listitem')).toHaveLength(3)
  expect(screen.getByTestId('materials-not-finished-m0-email')).toHaveTextContent('e0@x.test')
  fireEvent.click(screen.getByTestId('materials-not-finished-more'))
  await waitFor(() => expect(within(screen.getByTestId('materials-not-finished-students')).getAllByRole('listitem')).toHaveLength(5))
  expect(screen.queryByTestId('materials-not-finished-more')).not.toBeInTheDocument()
  expect(calls('GET /app/classes/k/materials/not-finished')[1]![0]).toContain('cursor=3')
})

test('not finished: no card when nothing is released or nobody is listed', async () => {
  supportsBackend({ specs: [{ id: 'a', title: 'Intro', mode: 'hidden', items: [{ id: 'i1', title: 'B' }] }], notFinished: people(4) })
  renderApp(URL)
  await screen.findByTestId('materials-node-a-status')
  expect(screen.queryByTestId('materials-not-finished')).not.toBeInTheDocument()
})

test('not finished: no card when the count is 0', async () => {
  supportsBackend({ specs: specs(), notFinished: [] })
  renderApp(URL)
  await screen.findByTestId('materials-node-a-status')
  expect(screen.queryByTestId('materials-not-finished')).not.toBeInTheDocument()
})

test('an archived class: reads only, every control disabled, with the reason', async () => {
  supportsBackend({ specs: specs(), archived: true })
  renderApp(URL)
  expect(await screen.findByTestId('materials-read-only')).toHaveTextContent('Classe archivée')
  expect(await screen.findByTestId('materials-notify')).toBeDisabled()
  expect(screen.getByTestId('materials-show-all')).toBeDisabled()
  expect(screen.getByTestId('materials-hide-all')).toBeDisabled()
  for (const n of ['a', 'a1', 'b', 'b1']) {
    for (const v of ['visible', 'scheduled', 'hidden']) expect(screen.getByTestId(`materials-node-${n}-vis-${v}`)).toBeDisabled()
  }
  // The student view is a read, so it stays available.
  expect(screen.getByTestId('materials-preview')).toBeEnabled()
})

test('a slow overview shows a skeleton, then the screen; a refetch keeps the old numbers on screen', async () => {
  let release: () => void = () => {}
  let slow = true
  const { calls } = supportsBackend({ specs: specs(), overviewDelay: () => (slow ? new Promise<void>((r) => (release = r)) : Promise.resolve()) })
  renderApp(URL)
  expect(await screen.findByTestId('materials-loading')).toBeInTheDocument()
  release()
  expect(await screen.findByTestId('materials-node-a-status')).toBeInTheDocument()
  // A second read in flight: the screen stays.
  slow = true
  fireEvent.click(screen.getByTestId('materials-notify'))
  await waitFor(() => expect(calls('GET /app/classes/k/materials/overview').length).toBeGreaterThan(1))
  expect(screen.getByTestId('materials-node-a-status')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-loading')).not.toBeInTheDocument()
  release()
})
