import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, inZone, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MaterialNode, ReleaseMode } from '../workspace/materials-api'

// The class's Materials tab (M2-T06): each section and chapter hidden,
// visible now, or opening on a date in the org's zone.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}

function backend({ failProgress = false, zone = 'Africa/Casablanca' } = {}) {
  const rel = (mode: ReleaseMode, opens_at: string | null = null) => ({ mode, opens_at, released_at: null })
  const state: Record<string, { mode: ReleaseMode; opens_at: string | null }> = { a: rel('hidden'), a1: rel('visible') }
  const tree = (): MaterialNode[] => [
    {
      id: 'a', title: 'Intro', items: 2, release: { ...state.a!, released_at: null }, visible: state.a!.mode === 'visible',
      chapters: [{ id: 'a1', title: 'Histoire', items: 1, release: { ...state.a1!, released_at: null }, visible: state.a!.mode === 'visible' && state.a1!.mode === 'visible' }],
    },
  ]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/materials': () => json(200, { course_id: 'c1', sections: tree() }),
      'GET /app/classes/k/progress': () =>
        failProgress
          ? json(500, { error: { code: 'internal', message: 'x' } })
          : json(200, {
              students: 30,
              items: [
                { id: 'i1', section_id: 'a', kind: 'page', title: 'Bienvenue', done: 12 },
                { id: 'i2', section_id: 'a', kind: 'link', title: 'Wikipédia', done: 0 },
                { id: 'i3', section_id: 'a1', kind: 'video', title: 'Cours 1', done: 3 },
              ],
            }),
      'PUT /app/classes/k/materials/*': (init, url) => {
        const b = JSON.parse(String(init!.body)) as { mode: ReleaseMode; opens_at?: string }
        const id = url.pathname.split('/').pop()!
        // The server reads the wall clock in the org's zone.
        state[id] = { mode: b.mode, opens_at: b.opens_at ? wallToInstant(b.opens_at, zone) : null }
        return json(200, { release: { ...state[id], released_at: null } })
      },
    },
  })
  return inZone(api, zone)
}

test('the Materials tab: a chapter waits for its section; visible now; a date in the org zone', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=materials')
  expect(await screen.findByTestId('materials-node-a-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Masqué (section masquée)')
  // Each item's done count among the class's current students (M2-T08).
  expect(await screen.findByTestId('materials-item-i1-done')).toHaveTextContent('12 / 30 terminé')
  expect(screen.getByTestId('materials-item-i2-done')).toHaveTextContent('0 / 30 terminé')
  expect(screen.getByTestId('materials-node-a1-progress')).toHaveTextContent('Cours 1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('materials-node-a-mode'), { target: { value: 'visible' } })
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Visible'))
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Visible')
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a')[0]![1]!.body))).toEqual({ mode: 'visible' })

  // A date: chosen, then saved (local time, the server reads it in the org zone).
  fireEvent.change(screen.getByTestId('materials-node-a1-mode'), { target: { value: 'scheduled' } })
  expect(screen.getByTestId('materials-node-a1-date-label')).toHaveTextContent('Africa/Casablanca')
  expect(calls('PUT /app/classes/k/materials/a1')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('materials-node-a1-date'), { target: { value: '2026-11-20T08:00' } })
  fireEvent.click(screen.getByTestId('materials-node-a1-save'))
  await waitFor(() => expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Ouvre le'))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a1')[0]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2026-11-20T08:00' })
})

test('the release settings still show when the progress counts fail', async () => {
  backend({ failProgress: true })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=materials')
  expect(await screen.findByTestId('materials-progress-error')).toHaveTextContent('Les compteurs de progression n’ont pas pu être chargés.')
  expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-a1-mode')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-a-progress')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC−10) is 19:00 UTC: the
// default zone (Casablanca, UTC+0) would show and send 19:00.
test('a date in a Pacific/Honolulu org: 09:00 is stored as 09:00 Honolulu and shows 09:00 again, sent back unchanged', async () => {
  const { calls } = backend({ zone: 'Pacific/Honolulu' })
  renderApp('/workspace/org-a/classes/k?tab=materials')
  fireEvent.change(await screen.findByTestId('materials-node-a-mode'), { target: { value: 'visible' } })
  await waitFor(() => expect(screen.getByTestId('materials-node-a-status')).toHaveTextContent('Visible'))
  fireEvent.change(screen.getByTestId('materials-node-a1-mode'), { target: { value: 'scheduled' } })
  expect(screen.getByTestId('materials-node-a1-date-label')).toHaveTextContent('Pacific/Honolulu')
  fireEvent.change(screen.getByTestId('materials-node-a1-date'), { target: { value: '2026-11-20T09:00' } })
  fireEvent.click(screen.getByTestId('materials-node-a1-save'))
  await waitFor(() => expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Ouvre le 20 nov. 2026, 09:00'))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a1')[0]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2026-11-20T09:00' })
  // The row starts over from the stored instant: 09:00 Honolulu again, and the same wall clock goes back.
  expect(screen.getByTestId('materials-node-a1-date')).toHaveValue('2026-11-20T09:00')
  fireEvent.click(screen.getByTestId('materials-node-a1-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/a1')).toHaveLength(2))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a1')[1]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2026-11-20T09:00' })
})

test('while the org zone is unknown, no date field is drawn', async () => {
  const api = backend({ zone: 'Pacific/Honolulu' })
  // The org list never answers: the zone stays unknown.
  const before = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) => (String(input).endsWith('/app/me/orgs') ? new Promise<Response>(() => {}) : before(input, init)))
  renderApp('/workspace/org-a/classes/k?tab=materials')
  expect(await screen.findByTestId('materials-node-a-zone-loading')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-a1-date')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-a1-mode')).not.toBeInTheDocument()
  expect(api.calls('PUT /app/classes/k/materials/a1')).toHaveLength(0)
})

// M10-T06b: the mode "Après un élément".
function afterItemBackend(failWith?: { status: number; code: string }) {
  const rel = (mode: ReleaseMode, extra = {}) => ({ mode, opens_at: null, released_at: null, ...extra })
  const sections: MaterialNode[] = [
    { id: 'a', title: 'Intro', items: 2, release: rel('visible'), visible: true },
    { id: 'b', title: 'Tris', items: 1, release: rel('hidden'), visible: false },
    { id: 'c', title: 'Graphes', items: 1, release: rel('hidden'), visible: false },
    {
      id: 'd', title: 'Arbres', items: 0, visible: false,
      release: rel('after_item', { opens_at: '2026-12-01T09:00:00Z', prerequisite_item_id: 'i1', prerequisite_title: 'Bienvenue' }),
    },
  ]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/materials': () => json(200, { course_id: 'c1', sections }),
      'GET /app/classes/k/progress': () =>
        json(200, {
          students: 30,
          items: [
            { id: 'i1', section_id: 'a', kind: 'page', title: 'Bienvenue', done: 12 },
            { id: 'i2', section_id: 'a', kind: 'link', title: 'Wikipédia', done: 0 },
            { id: 'i3', section_id: 'b', kind: 'video', title: 'Cours tris', done: 3 },
            { id: 'i4', section_id: 'c', kind: 'video', title: 'Cours graphes', done: 3 },
          ],
        }),
      'PUT /app/classes/k/materials/*': () =>
        failWith ? json(failWith.status, { error: { code: failWith.code, message: 'x' } }) : json(200, { release: rel('after_item') }),
    },
  })
  return inZone(api, 'Africa/Casablanca')
}

test('after an item: only items of earlier, visible or scheduled sections, grouped by section; the saved rule shows', async () => {
  const { calls } = afterItemBackend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=materials')
  // The saved rule, with its date.
  expect(await screen.findByTestId('materials-node-d-rule')).toHaveTextContent('S’ouvre après « Bienvenue », pas avant le')
  expect(screen.getByTestId('materials-node-d-status')).toHaveTextContent('Après un élément')
  await screen.findByTestId('materials-item-i4-done')

  fireEvent.change(screen.getByTestId('materials-node-c-mode'), { target: { value: 'after_item' } })
  // Nothing is saved until an item is chosen.
  expect(calls('PUT /app/classes/k/materials/c')).toHaveLength(0)
  expect(screen.getByTestId('materials-node-c-save')).toBeDisabled()
  // Section "Tris" is hidden (not released to the class): its item is not offered; "Intro" is, as one group.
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
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/c')[0]![1]!.body))).toEqual({
    mode: 'after_item',
    prerequisite_item_id: 'i2',
    opens_at: '2026-12-02T10:30',
  })

  // The first section has no earlier section: nothing to choose.
  fireEvent.change(screen.getByTestId('materials-node-a-mode'), { target: { value: 'after_item' } })
  expect(screen.getByTestId('materials-node-a-prerequisite-hint')).toBeInTheDocument()
  expect(screen.getByTestId('materials-node-a-save')).toBeDisabled()
})

test.each([
  ['invalid_prerequisite', 400, 'Cet élément n’appartient pas au cours de la classe.'],
  ['prerequisite_not_earlier', 400, 'Choisissez un élément d’une section située avant celle-ci dans le cours.'],
  ['prerequisite_hidden', 409, 'La section de cet élément doit d’abord être visible ou programmée pour tous les étudiants de la classe.'],
  ['prerequisite_in_use', 409, 'Un autre contenu de la classe s’ouvre après un élément de cette section : modifiez d’abord celui-là.'],
])('after an item: the refusal %s is explained', async (code, status, message) => {
  afterItemBackend({ status, code })
  renderApp('/workspace/org-a/classes/k?tab=materials')
  fireEvent.change(await screen.findByTestId('materials-node-c-mode'), { target: { value: 'after_item' } })
  fireEvent.change(await screen.findByTestId('materials-node-c-prerequisite'), { target: { value: 'i1' } })
  fireEvent.click(screen.getByTestId('materials-node-c-save'))
  expect(await screen.findByTestId('materials-node-c-error')).toHaveTextContent(message)
  // The picker stays open for a retry.
  expect(screen.getByTestId('materials-node-c-mode')).toHaveValue('after_item')
  expect(screen.getByTestId('materials-node-c-prerequisite')).toHaveValue('i1')
})

type Progress = () => Response | Promise<Response>
function treeBackend(sections: MaterialNode[], items: { id: string; section_id: string; title: string }[], progress?: Progress) {
  return inZone(
    fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: CLASS }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/materials': () => json(200, { course_id: 'c1', sections }),
        'GET /app/classes/k/progress': progress ?? (() => json(200, { students: 3, items: items.map((i) => ({ ...i, kind: 'page', done: 0 })) })),
      },
    }),
    'Africa/Casablanca',
  )
}
const node = (id: string, title: string, mode: ReleaseMode, chapters?: MaterialNode[], extra = {}): MaterialNode => ({
  id, title, items: 1, release: { mode, opens_at: null, released_at: null, ...extra }, visible: mode === 'visible', chapters,
})
const offered = (n: string) => screen.queryAllByTestId(new RegExp(`^materials-node-${n}-prerequisite-option-`)).map((e) => e.getAttribute('value'))

test('after an item: chapters in the candidate filter and the badge of a chapter under a hidden parent', async () => {
  treeBackend(
    [
      node('p', 'Parent', 'scheduled', [node('c1', 'Ch 1', 'visible'), node('c2', 'Ch 2', 'hidden'), node('c3', 'Ch 3', 'hidden')], { opens_at: '2030-01-01T00:00:00Z' }),
      node('h', 'Masquée', 'hidden', [{ ...node('hc', 'Ch masqué', 'visible'), visible: false }, node('ha', 'Ch après', 'after_item', undefined, { prerequisite_item_id: 'p1', prerequisite_title: 'P1' })]),
      node('z', 'Fin', 'hidden'),
      node('q', 'Après', 'after_item', [node('qc', 'Ch de après', 'after_item', undefined, { prerequisite_item_id: 'p1', prerequisite_title: 'P1' })], { prerequisite_item_id: 'p1', prerequisite_title: 'P1' }),
    ],
    [
      { id: 'p1', section_id: 'p', title: 'P1' },
      { id: 'c1i', section_id: 'c1', title: 'C1I' },
      { id: 'h1', section_id: 'h', title: 'H1' },
      { id: 'hci', section_id: 'hc', title: 'HCI' },
    ],
  )
  renderApp('/workspace/org-a/classes/k?tab=materials')
  await screen.findByTestId('materials-item-c1i-done')
  // A chapter is offered its own parent's items and the earlier chapters' (a scheduled section counts).
  fireEvent.change(screen.getByTestId('materials-node-c2-mode'), { target: { value: 'after_item' } })
  expect(offered('c2')).toEqual(['p1', 'c1i'])
  // A later section is offered the scheduled one but not the hidden section nor its chapters.
  fireEvent.change(screen.getByTestId('materials-node-z-mode'), { target: { value: 'after_item' } })
  expect(offered('z')).toEqual(['p1', 'c1i'])
  // A chapter under a genuinely hidden parent shows the parent badge, before after_item.
  expect(screen.getByTestId('materials-node-hc-status')).toHaveTextContent('Masqué (section masquée)')
  expect(screen.getByTestId('materials-node-ha-status')).toHaveTextContent('Masqué (section masquée)')
  // Under an after_item parent, an after_item chapter keeps its own badge.
  expect(screen.getByTestId('materials-node-qc-status')).toHaveTextContent('Après un élément')
})

test('after an item: the picker says it is loading, then explains a failure with a retry, never "no item"', async () => {
  let fail = true
  treeBackend(
    [node('a', 'Intro', 'visible'), node('b', 'Tris', 'hidden')],
    [{ id: 'i1', section_id: 'a', title: 'Bienvenue' }],
    () => (fail ? json(500, { error: { code: 'internal', message: 'x' } }) : json(200, { students: 3, items: [{ id: 'i1', section_id: 'a', kind: 'page', title: 'Bienvenue', done: 0 }] })),
  )
  renderApp('/workspace/org-a/classes/k?tab=materials')
  fireEvent.change(await screen.findByTestId('materials-node-b-mode'), { target: { value: 'after_item' } })
  expect(await screen.findByTestId('materials-node-b-prerequisite-error')).toHaveTextContent('Les éléments n’ont pas pu être chargés.')
  expect(screen.queryByTestId('materials-node-b-prerequisite-hint')).not.toBeInTheDocument()
  fail = false
  fireEvent.click(screen.getByTestId('materials-node-b-prerequisite-retry'))
  expect(await screen.findByTestId('materials-node-b-prerequisite-option-i1')).toBeInTheDocument()
  expect(screen.queryByTestId('materials-node-b-prerequisite-error')).not.toBeInTheDocument()
})

test('after an item: while the progress read is pending the picker says so', async () => {
  treeBackend([node('a', 'Intro', 'visible'), node('b', 'Tris', 'hidden')], [], () => new Promise<Response>(() => {}))
  renderApp('/workspace/org-a/classes/k?tab=materials')
  fireEvent.change(await screen.findByTestId('materials-node-b-mode'), { target: { value: 'after_item' } })
  expect(screen.getByTestId('materials-node-b-prerequisite-hint')).toHaveTextContent('Chargement des éléments…')
})

test('after an item: a scheduled date is not carried into "Pas avant"', async () => {
  treeBackend(
    [node('a', 'Intro', 'visible'), node('b', 'Tris', 'scheduled', undefined, { opens_at: '2030-01-01T10:00:00Z' })],
    [{ id: 'i1', section_id: 'a', title: 'Bienvenue' }],
  )
  renderApp('/workspace/org-a/classes/k?tab=materials')
  expect(await screen.findByTestId('materials-node-b-date')).not.toHaveValue('')
  fireEvent.change(screen.getByTestId('materials-node-b-mode'), { target: { value: 'after_item' } })
  expect(screen.getByTestId('materials-node-b-date')).toHaveValue('')
})
