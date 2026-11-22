import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { type NodeSpec, supportsBackend } from '../test/supportsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The class's Supports tab (M2-T06, UX6-T02) at a desktop width: the overview,
// the release controls, bulk release, the notification switch and the
// "not finished" card. The phone layout is in ClassMaterialsPhone.test.tsx.
stubDesktopViewport()

const URL = '/workspace/org-a/classes/k?tab=materials'
const specs = (): NodeSpec[] => [
  {
    id: 'a', title: 'Intro', mode: 'hidden', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }, { id: 'i2', title: 'Wikipédia', kind: 'link' }],
    chapters: [{ id: 'a1', title: 'Histoire', mode: 'visible', items: [{ id: 'i3', title: 'Cours 1', kind: 'video', done: 3 }] }],
  },
  { id: 'b', title: 'Tris', mode: 'visible', items: [{ id: 'i4', title: 'Tri fusion', done: 30 }], chapters: [{ id: 'b1', title: 'Rapide', mode: 'scheduled', opens_at: '2030-01-01T09:00:00Z' }] },
]
const edit = async (n: string) => fireEvent.click(await screen.findByTestId(`materials-node-${n}-edit`))

test('the overview: progress, counts, state pills, completion, and items on demand', async () => {
  supportsBackend({ specs: specs() })
  const { container } = renderApp(URL)
  expect(await screen.findByTestId('materials-node-a-status')).toHaveTextContent('Masqué')
  // The chapter of a hidden section says why it is not shown.
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Masqué (section masquée)')
  expect(screen.getByTestId('materials-node-a1-held')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Visible')
  expect(screen.getByTestId('materials-node-b1-status')).toHaveTextContent('Ouvre le 1 janv. 2030, 09:00')
  expect(screen.getByTestId('materials-progress-percent')).toHaveTextContent('100')
  expect(screen.getByTestId('materials-progress-detail')).toHaveTextContent('30 / 30 marqués terminés · contenus visibles : 1 · étudiants : 30')
  expect(screen.getByTestId('materials-filters-visible-count')).toHaveTextContent('1')
  expect(screen.getByTestId('materials-filters-scheduled-count')).toHaveTextContent('1')
  expect(screen.getByTestId('materials-filters-hidden-count')).toHaveTextContent('2')
  expect(screen.queryByTestId('materials-filters-after_item')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-node-b-completed')).toHaveTextContent('30 / 30 terminé')
  // The items of a node open on their own button, with done count and percent.
  expect(screen.queryByTestId('materials-item-i1-done')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-node-a-items-toggle'))
  expect(screen.getByTestId('materials-item-i1-done')).toHaveTextContent('12 / 30 terminé')
  expect(screen.getByTestId('materials-item-i1-pct')).toHaveTextContent('40 %')
  expect(screen.getByTestId('materials-item-i2-done')).toHaveTextContent('0 / 30 terminé')
  expect(screen.queryByTestId('materials-item-i2-last')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-item-i1-last')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a filter narrows the list to the matching sections and chapters', async () => {
  supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-filters-scheduled'))
  expect(screen.getByTestId('materials-section-b')).toBeInTheDocument()
  expect(screen.getByTestId('materials-chapter-b1')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-section-a')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-chapter-a1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('materials-toggle-all'))
  expect(screen.queryByTestId('materials-chapter-b1')).not.toBeInTheDocument()
})

test('an empty course', async () => {
  supportsBackend({ specs: [] })
  renderApp(URL)
  expect(await screen.findByTestId('materials-empty')).toBeInTheDocument()
  expect(screen.getByTestId('materials-progress-none')).toHaveTextContent('Aucun contenu')
  expect(screen.queryByTestId('materials-not-finished')).not.toBeInTheDocument()
})

test('a release: a chapter waits for its section; visible now; a date in the org zone', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  await edit('a')
  fireEvent.change(screen.getByTestId('materials-node-a-mode'), { target: { value: 'visible' } })
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Visible'))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a')[0]![1]!.body))).toEqual({ mode: 'visible' })
  expect(screen.queryByTestId('materials-node-a1-held')).not.toBeInTheDocument()

  await edit('a1')
  fireEvent.change(screen.getByTestId('materials-node-a1-mode'), { target: { value: 'scheduled' } })
  expect(screen.getByTestId('materials-node-a1-date-label')).toHaveTextContent('Africa/Casablanca')
  expect(calls('PUT /app/classes/k/materials/a1')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('materials-node-a1-date'), { target: { value: '2030-11-20T08:00' } })
  fireEvent.click(screen.getByTestId('materials-node-a1-save'))
  await waitFor(() => expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Ouvre le 20 nov. 2030, 08:00'))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a1')[0]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2030-11-20T08:00' })
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC-10) is 19:00 UTC.
test('a date in a Pacific/Honolulu org shows and is sent back as the same wall clock', async () => {
  const { calls } = supportsBackend({ specs: specs(), zone: 'Pacific/Honolulu' })
  renderApp(URL)
  await edit('b1')
  fireEvent.change(await screen.findByTestId('materials-node-b1-date'), { target: { value: '2030-11-20T09:00' } })
  fireEvent.click(screen.getByTestId('materials-node-b1-save'))
  await waitFor(() => expect(screen.getByTestId('materials-node-b1-status')).toHaveTextContent('Ouvre le 20 nov. 2030, 09:00'))
  expect(screen.getByTestId('materials-node-b1-date')).toHaveValue('2030-11-20T09:00')
  fireEvent.click(screen.getByTestId('materials-node-b1-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/b1')).toHaveLength(2))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/b1')[1]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2030-11-20T09:00' })
})

test('while the org zone is unknown, no date field and no control is drawn', async () => {
  const api = supportsBackend({ specs: specs(), zone: 'Pacific/Honolulu' })
  const before = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) => (String(input).endsWith('/app/me/orgs') ? new Promise<Response>(() => {}) : before(input, init)))
  renderApp(URL)
  expect(await screen.findByTestId('materials-zone-loading')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-a-edit')).not.toBeInTheDocument()
})

// M10-T06b: the mode "Après un élément".
const afterSpecs = (): NodeSpec[] => [
  { id: 'a', title: 'Intro', mode: 'visible', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }, { id: 'i2', title: 'Wikipédia', kind: 'link' }] },
  { id: 'b', title: 'Tris', mode: 'hidden', items: [{ id: 'i3', title: 'Cours tris' }] },
  { id: 'c', title: 'Graphes', mode: 'hidden', items: [{ id: 'i4', title: 'Cours graphes' }] },
  { id: 'd', title: 'Arbres', mode: 'after_item', opens_at: '2026-12-01T09:00:00Z', prerequisite: { id: 'i1', title: 'Bienvenue' } },
]

test('after an item: only items of earlier visible or scheduled sections, grouped; the saved rule shows', async () => {
  const { calls } = supportsBackend({ specs: afterSpecs() })
  const { container } = renderApp(URL)
  expect(await screen.findByTestId('materials-node-d-rule')).toHaveTextContent('S’ouvre après « Bienvenue », pas avant le')
  expect(screen.getByTestId('materials-node-d-status')).toHaveTextContent('Après un élément')
  expect(screen.getByTestId('materials-filters-after_item-count')).toHaveTextContent('1')
  await edit('c')
  fireEvent.change(screen.getByTestId('materials-node-c-mode'), { target: { value: 'after_item' } })
  expect(calls('PUT /app/classes/k/materials/c')).toHaveLength(0)
  expect(screen.getByTestId('materials-node-c-save')).toBeDisabled()
  expect(screen.getByTestId('materials-node-c-prerequisite-option-i1')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-c-prerequisite-option-i2')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-c-prerequisite-option-i3')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-c-prerequisite-option-i4')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-node-c-prerequisite-group-0')).toHaveAttribute('label', 'Intro')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('materials-node-c-prerequisite'), { target: { value: 'i2' } })
  fireEvent.change(screen.getByTestId('materials-node-c-date'), { target: { value: '2026-12-02T10:30' } })
  fireEvent.click(screen.getByTestId('materials-node-c-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/c')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/c')[0]![1]!.body))).toEqual({ mode: 'after_item', prerequisite_item_id: 'i2', opens_at: '2026-12-02T10:30' })
  // The first section has no earlier section: nothing to choose.
  await edit('a')
  fireEvent.change(screen.getByTestId('materials-node-a-mode'), { target: { value: 'after_item' } })
  expect(screen.getByTestId('materials-node-a-prerequisite-hint')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-save')).toBeDisabled()
})

test('after an item: a chapter under a hidden section shows the section badge, a scheduled date is not carried into "Pas avant"', async () => {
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
  expect(await screen.findByTestId('materials-node-hc-status')).toHaveTextContent('Masqué (section masquée)')
  expect(screen.getByTestId('materials-node-ha-status')).toHaveTextContent('Masqué (section masquée)')
  await edit('b')
  expect(screen.getByTestId('materials-node-b-date')).not.toHaveValue('')
  fireEvent.change(screen.getByTestId('materials-node-b-mode'), { target: { value: 'after_item' } })
  expect(screen.getByTestId('materials-node-b-date')).toHaveValue('')
})

test.each([
  ['invalid_prerequisite', 400, 'Cet élément n’appartient pas au cours de la classe.'],
  ['prerequisite_not_earlier', 400, 'Choisissez un élément d’une section située avant celle-ci dans le cours.'],
  ['prerequisite_hidden', 409, 'La section de cet élément doit d’abord être visible ou programmée pour tous les étudiants de la classe.'],
  ['prerequisite_in_use', 409, 'Un autre contenu de la classe s’ouvre après un élément de cette section : modifiez d’abord celui-là.'],
])('after an item: the refusal %s is explained and the picker stays open', async (code, status, message) => {
  const api = supportsBackend({ specs: afterSpecs() })
  const base = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) =>
    init?.method === 'PUT' && String(input).endsWith('/materials/c') ? Promise.resolve(new Response(JSON.stringify({ error: { code, message: 'x' } }), { status, headers: { 'Content-Type': 'application/json' } })) : base(input, init),
  )
  renderApp(URL)
  await edit('c')
  fireEvent.change(screen.getByTestId('materials-node-c-mode'), { target: { value: 'after_item' } })
  fireEvent.change(screen.getByTestId('materials-node-c-prerequisite'), { target: { value: 'i1' } })
  fireEvent.click(screen.getByTestId('materials-node-c-save'))
  expect(await screen.findByTestId('materials-node-c-error')).toHaveTextContent(message)
  expect(screen.getByTestId('materials-node-c-mode')).toHaveValue('after_item')
  expect(screen.getByTestId('materials-node-c-prerequisite')).toHaveValue('i1')
})

test('hide all: a confirmation explains it, then one call; the pills follow the refetch', async () => {
  const { calls } = supportsBackend({ specs: specs(), bulkChanged: 3 })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-hide-all'))
  expect(screen.getByTestId('materials-bulk-confirm-message')).toHaveTextContent('Toutes les sections et tous les chapitres redeviennent invisibles')
  expect(calls('POST /app/classes/k/materials/release')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/materials/release')[0]![1]!.body))).toEqual({ mode: 'hidden' })
  await waitFor(() => expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Masqué'))
  expect(await screen.findByText('3 sections ou chapitres sont maintenant masqués.')).toBeInTheDocument()
})

test('show all for one section sends its id; cancelling sends nothing; the notification line follows the switch', async () => {
  const { calls } = supportsBackend({ specs: specs(), notify: false })
  renderApp(URL)
  await edit('a')
  fireEvent.click(screen.getByTestId('materials-node-a-show-all'))
  expect(screen.getByTestId('materials-bulk-confirm-notify')).toHaveTextContent('ne seront pas prévenus')
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-cancel'))
  expect(calls('POST /app/classes/k/materials/release')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('materials-node-a-show-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/materials/release')[0]![1]!.body))).toEqual({ mode: 'visible', section_id: 'a' })
})

test('a bulk hide refused with prerequisite_in_use says why in the dialog, which stays open', async () => {
  supportsBackend({ specs: afterSpecs(), bulkError: { status: 409, code: 'prerequisite_in_use' } })
  renderApp(URL)
  await edit('a')
  fireEvent.click(screen.getByTestId('materials-node-a-hide-all'))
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
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/settings')[0]![1]!.body))).toEqual({ notify_on_release: false })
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
  await edit('a')
  expect(screen.getByTestId('materials-node-a-mode')).toBeDisabled()
  expect(screen.getByTestId('materials-node-a-show-all')).toBeDisabled()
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
