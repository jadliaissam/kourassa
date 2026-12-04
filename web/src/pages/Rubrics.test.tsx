import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Rubric, RubricCriterion, RubricInput, RubricUse, RubricUses } from '../workspace/rubrics-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]

const total = (cs: RubricCriterion[]) => cs.reduce((t, c) => t + Math.max(...c.levels.map((l) => l.points)), 0)

const rubric = (over: Partial<Rubric> & Pick<Rubric, 'id' | 'title'>): Rubric => {
  const criteria = over.criteria ?? [
    { id: 'c1', title: 'Fond', description: '', levels: [{ id: 'l1', title: 'Faible', description: '', points: 0 }, { id: 'l2', title: 'Bon', description: '', points: 2 }] },
    { id: 'c2', title: 'Forme', description: '', levels: [{ id: 'l3', title: 'Faible', description: '', points: 1 }, { id: 'l4', title: 'Soignée', description: '', points: 3 }] },
  ]
  return { description: '', rev: 1, created_at: '2026-11-10T10:00:00Z', updated_at: '2026-11-10T10:00:00Z', ...over, criteria, total_points: total(criteria) }
}

/** An in-memory rubric library with the server's rev rule. */
function rubricsBackend(initial: Rubric[], usesOf: Record<string, RubricUses> = {}, usesRead: RubricUse[] = []) {
  const rubrics = structuredClone(initial)
  let n = 0
  const ided = (b: RubricInput) => b.criteria.map((c) => ({ ...c, id: c.id ?? `nc${++n}`, levels: c.levels.map((l) => ({ ...l, id: l.id ?? `nl${++n}` })) }))
  const find = (url: URL) => rubrics.find((x) => x.id === url.pathname.split('/')[3])
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/rubrics': () =>
        json(200, { rubrics: rubrics.map((r) => ({ id: r.id, title: r.title, criteria_count: r.criteria.length, level_count: Math.max(...r.criteria.map((c) => c.levels.length)), total_points: r.total_points, updated_at: r.updated_at, uses: usesOf[r.id] ?? { assignments: 0, questions: 0, recent: [] } })) }),
      'GET /app/rubrics/templates': () => json(200, { templates: [{ key: 'report', language: 'fr', title: 'Rapport', description: 'Un rapport', criteria: [{ title: 'Fond', description: '', levels: [{ title: 'Bien', description: '', points: 20 }] }], total_points: 20 }] }),
      'POST /app/rubrics/from-template': () => {
        const r = rubric({ id: `r${++n}`, title: 'Rapport' })
        rubrics.unshift(r)
        return json(201, { rubric: r })
      },
      'POST /app/rubrics/import/csv': () => json(400, { error: { code: 'invalid_csv', message: 'invalid' }, errors: [{ line: 3, code: 'invalid_points', message: 'Points invalides.' }] }),
      'POST /app/rubrics': (init) => {
        const b = JSON.parse(String(init!.body)) as RubricInput
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const r = rubric({ ...b, id: `r${++n}`, criteria: ided(b) })
        rubrics.unshift(r)
        return json(201, { rubric: r })
      },
      'GET /app/rubrics/*': (_init, url) => {
        const r = find(url)
        return r ? json(200, { rubric: r, uses: usesRead }) : apiError(404, 'not_found')
      },
      'PUT /app/rubrics/*': (init, url) => {
        const r = find(url)!
        const b = JSON.parse(String(init!.body)) as RubricInput & { rev: number }
        if (b.rev !== r.rev) return json(409, { error: { code: 'rubric_changed', message: 'changed' }, rubric: r })
        const criteria = ided(b)
        Object.assign(r, { title: b.title, description: b.description, criteria, total_points: total(criteria), rev: r.rev + 1, updated_at: '2026-11-14T09:00:00Z' })
        return json(200, { rubric: r })
      },
      'DELETE /app/rubrics/*': (_init, url) => {
        rubrics.splice(rubrics.indexOf(find(url)!), 1)
        return new Response(null, { status: 204 })
      },
      'POST /app/rubrics/*/duplicate': (_init, url) => {
        const src = rubrics.find((x) => x.id === url.pathname.split('/')[3])!
        const r = rubric({ ...structuredClone(src), id: `r${++n}`, title: `Copie de ${src.title}`, rev: 1 })
        rubrics.unshift(r)
        return json(201, { rubric: r })
      },
    },
  })
  const body = (key: string, i = 0) => JSON.parse(String(calls(key)[i]![1]!.body)) as RubricInput & { rev?: number }
  return { rubrics, calls, body }
}

test('the nav leads to the library; the list shows each rubric, and an empty library says so', async () => {
  rubricsBackend([rubric({ id: 'a', title: 'Rapport de stage' })])
  const { container } = renderApp('/workspace/org-a/rubrics')
  expect(await screen.findByTestId('rubrics-link-a')).toHaveTextContent('Rapport de stage')
  expect(screen.getByTestId('rubrics-criteria-a')).toHaveTextContent('2')
  expect(screen.getByTestId('rubrics-total-a')).toHaveTextContent('5 pts')
  expect(screen.getByTestId('rubrics-updated-a')).toBeInTheDocument()
  expect(screen.getAllByRole('link', { name: 'Grilles' }).length).toBeGreaterThan(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('an empty library', async () => {
  rubricsBackend([])
  renderApp('/workspace/org-a/rubrics')
  expect(await screen.findByTestId('rubrics-empty')).toHaveTextContent('Aucune grille')
})

test('a new rubric starts from the template; criteria and levels are added, moved and removed; the total follows; create returns to the list', async () => {
  const { body } = rubricsBackend([])
  const { container } = renderApp('/workspace/org-a/rubrics')
  fireEvent.click(await screen.findByTestId('rubrics-new'))
  fireEvent.click(await screen.findByTestId('rubrics-new-blank'))

  // The template: one criterion of four levels, 0 to 3 points.
  expect(await screen.findByTestId('rubric-c0-title')).toHaveValue('Critère 1')
  expect(['rubric-c0-l0-title', 'rubric-c0-l1-title', 'rubric-c0-l2-title', 'rubric-c0-l3-title'].map((id) => (screen.getByTestId(id) as HTMLInputElement).value)).toEqual([
    'Insuffisant',
    'Passable',
    'Bien',
    'Très bien',
  ])
  expect(screen.getByTestId('rubric-c0-l3-points')).toHaveValue(3)
  expect(screen.getByTestId('rubric-total')).toHaveTextContent('Total : 3 pts')
  expect(screen.getByTestId('rubric-c0-remove')).toBeDisabled()
  expect(screen.getByTestId('rubric-c0-up')).toHaveAccessibleName('Monter le critère 1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('rubric-title'), { target: { value: 'Exposé' } })
  fireEvent.change(screen.getByTestId('rubric-c0-title'), { target: { value: 'Contenu' } })
  // A second criterion (from the template), renamed, and its top level at 4.5.
  fireEvent.click(screen.getByTestId('rubric-add-criterion'))
  fireEvent.change(screen.getByTestId('rubric-c1-title'), { target: { value: 'Oral' } })
  fireEvent.change(screen.getByTestId('rubric-c1-l3-points'), { target: { value: '4.5' } })
  expect(screen.getByTestId('rubric-c1-max')).toHaveTextContent('4,5')
  expect(screen.getByTestId('rubric-total')).toHaveTextContent('7,5 pts')

  // A level added (one point above the highest), moved to the top, another removed.
  fireEvent.click(screen.getByTestId('rubric-c0-add-level'))
  expect(screen.getByTestId('rubric-c0-l4-points')).toHaveValue(4)
  fireEvent.change(screen.getByTestId('rubric-c0-l4-title'), { target: { value: 'Excellent' } })
  expect(screen.getByTestId('rubric-c0-l4-down')).toBeDisabled()
  fireEvent.click(screen.getByTestId('rubric-c0-l4-up'))
  fireEvent.click(screen.getByTestId('rubric-c0-l3-up'))
  fireEvent.click(screen.getByTestId('rubric-c0-l2-up'))
  fireEvent.click(screen.getByTestId('rubric-c0-l1-up'))
  expect(screen.getByTestId('rubric-c0-l0-title')).toHaveValue('Excellent')
  expect(screen.getByTestId('rubric-c0-l0-up')).toBeDisabled()
  fireEvent.click(screen.getByTestId('rubric-c0-l1-remove'))
  expect(screen.getByTestId('rubric-total')).toHaveTextContent('8,5 pts')

  // The criteria swapped.
  fireEvent.click(screen.getByTestId('rubric-c1-up'))
  expect(screen.getByTestId('rubric-c0-title')).toHaveValue('Oral')
  expect(screen.getByTestId('rubric-c1-title')).toHaveValue('Contenu')
  // A third criterion, then removed.
  fireEvent.click(screen.getByTestId('rubric-add-criterion'))
  fireEvent.click(screen.getByTestId('rubric-c2-remove'))
  expect(screen.queryByTestId('rubric-c2')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByText('Grille créée.')).toBeInTheDocument()
  expect(await screen.findByTestId('rubrics-link-r1')).toHaveTextContent('Exposé')
  const sent = body('POST /app/rubrics')
  expect(sent.title).toBe('Exposé')
  expect(sent.criteria.map((c) => c.title)).toEqual(['Oral', 'Contenu'])
  expect(sent.criteria[1]!.levels.map((l) => [l.title, l.points])).toEqual([
    ['Excellent', 4],
    ['Passable', 1],
    ['Bien', 2],
    ['Très bien', 3],
  ])
  // No client keys reach the server; new parts have no id.
  expect(Object.keys(sent.criteria[0]!).sort()).toEqual(['description', 'levels', 'title'])
  expect(screen.getByTestId('rubrics-total-r1')).toHaveTextContent('8,5 pts')
})

test('a refused create shows the server message and keeps the form', async () => {
  rubricsBackend([])
  renderApp('/workspace/org-a/rubrics/new')
  fireEvent.change(await screen.findByTestId('rubric-title'), { target: { value: '  ' } })
  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByTestId('rubric-save-error')).toHaveTextContent('Un titre de 1 à 200 caractères')
  expect(screen.getByTestId('rubric-c0-title')).toHaveValue('Critère 1')
})

test('editing saves the whole document with its revision and stays on the page', async () => {
  const { body, calls } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  const { container } = renderApp('/workspace/org-a/rubrics/a')
  expect(await screen.findByTestId('rubric-header')).toHaveTextContent('Rapport')
  expect(screen.getByTestId('rubric-save')).toBeDisabled()
  expect(screen.getByTestId('rubric-total')).toHaveTextContent('5 pts')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('rubric-c0-l1-points'), { target: { value: '4' } })
  fireEvent.click(screen.getByTestId('rubric-c1-up'))
  expect(screen.getByTestId('rubric-total')).toHaveTextContent('7 pts')
  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByText('Grille enregistrée.')).toBeInTheDocument()
  const sent = body('PUT /app/rubrics/a')
  expect(sent.rev).toBe(1)
  expect(sent.criteria.map((c) => c.id)).toEqual(['c2', 'c1'])
  expect(sent.criteria[1]!.levels[1]).toEqual({ id: 'l2', title: 'Bon', description: '', points: 4 })
  await waitFor(() => expect(screen.getByTestId('rubric-save')).toBeDisabled())

  // The next save goes from the new revision.
  fireEvent.change(screen.getByTestId('rubric-title'), { target: { value: 'Rapport final' } })
  fireEvent.click(screen.getByTestId('rubric-save'))
  await waitFor(() => expect(calls('PUT /app/rubrics/a')).toHaveLength(2))
  expect(body('PUT /app/rubrics/a', 1).rev).toBe(2)
})

test('a rubric changed elsewhere: the conflict is shown, the edits are kept, and the next save replaces it', async () => {
  const { rubrics, body } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.change(await screen.findByTestId('rubric-title'), { target: { value: 'Ma version' } })
  // Another tab saved meanwhile.
  Object.assign(rubrics[0]!, { title: 'Leur version', rev: 2 })
  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByTestId('rubric-changed-note')).toHaveTextContent('modifiée ailleurs')
  expect(screen.getByTestId('rubric-title')).toHaveValue('Ma version')
  expect(screen.queryByTestId('rubric-save-error')).not.toBeInTheDocument()
  // The page names the stored rubric, and so does the delete dialog.
  expect(screen.getByTestId('rubric-header')).toHaveTextContent('Leur version')
  fireEvent.click(screen.getByTestId('rubric-delete'))
  expect(await screen.findByTestId('rubric-delete-confirm-message')).toHaveTextContent('« Leur version »')
  fireEvent.click(screen.getByTestId('rubric-delete-confirm-cancel'))

  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByText('Grille enregistrée.')).toBeInTheDocument()
  expect(body('PUT /app/rubrics/a', 1).rev).toBe(2)
  expect(rubrics[0]!.title).toBe('Ma version')
  expect(screen.queryByTestId('rubric-changed')).not.toBeInTheDocument()
})

test('after a conflict, the stored version can be loaded instead', async () => {
  const { rubrics } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.change(await screen.findByTestId('rubric-title'), { target: { value: 'Ma version' } })
  Object.assign(rubrics[0]!, { title: 'Leur version', rev: 2 })
  fireEvent.click(screen.getByTestId('rubric-save'))
  fireEvent.click(await screen.findByTestId('rubric-changed-reload'))
  expect(screen.getByTestId('rubric-title')).toHaveValue('Leur version')
  expect(screen.getByTestId('rubric-save')).toBeDisabled()
})

test('delete asks first, then returns to the list', async () => {
  const { calls } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' }), rubric({ id: 'b', title: 'Exposé' })])
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.click(await screen.findByTestId('rubric-delete'))
  const dialog = await screen.findByTestId('rubric-delete-confirm')
  expect(within(dialog).getByTestId('rubric-delete-confirm-message')).toHaveTextContent('« Rapport » sera supprimée')
  fireEvent.click(within(dialog).getByTestId('rubric-delete-confirm-cancel'))
  await waitFor(() => expect(screen.queryByTestId('rubric-delete-confirm-message')).not.toBeInTheDocument())
  expect(calls('DELETE /app/rubrics/a')).toHaveLength(0)

  fireEvent.click(screen.getByTestId('rubric-delete'))
  fireEvent.click(await screen.findByTestId('rubric-delete-confirm-submit'))
  expect(await screen.findByText('Grille supprimée.')).toBeInTheDocument()
  expect(await screen.findByTestId('rubrics-link-b')).toBeInTheDocument()
  expect(screen.queryByTestId('rubrics-link-a')).not.toBeInTheDocument()
  expect(calls('DELETE /app/rubrics/a')).toHaveLength(1)
})

test('duplicate makes a copy and returns to the list', async () => {
  const { calls } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.click(await screen.findByTestId('rubric-duplicate'))
  expect(await screen.findByText('Grille dupliquée.')).toBeInTheDocument()
  expect(await screen.findByTestId('rubrics-link-r1')).toHaveTextContent('Copie de Rapport')
  expect(calls('POST /app/rubrics/a/duplicate')).toHaveLength(1)
})

test('the library cap is said plainly', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/rubrics/*': () => json(200, { rubric: rubric({ id: 'a', title: 'Rapport' }) }),
      'POST /app/rubrics/*/duplicate': () => apiError(409, 'too_many_rubrics'),
    },
  })
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.click(await screen.findByTestId('rubric-duplicate'))
  expect(await screen.findByTestId('rubric-duplicate-error')).toHaveTextContent('200 grilles')
})

test('a rubric that is not mine is a not-found message', async () => {
  rubricsBackend([])
  renderApp('/workspace/org-a/rubrics/nope')
  expect(await screen.findByTestId('rubric-missing')).toHaveTextContent("Cette grille n'existe pas")
})

test('after a conflict, "Annuler" takes the stored version, never the one first opened', async () => {
  const { rubrics, calls } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  fireEvent.change(await screen.findByTestId('rubric-title'), { target: { value: 'Ma version' } })
  Object.assign(rubrics[0]!, { title: 'Leur version', rev: 2 })
  fireEvent.click(screen.getByTestId('rubric-save'))
  await screen.findByTestId('rubric-changed')
  fireEvent.click(screen.getByTestId('rubric-reset'))
  expect(screen.getByTestId('rubric-title')).toHaveValue('Leur version')
  expect(screen.queryByTestId('rubric-changed')).not.toBeInTheDocument()
  expect(screen.getByTestId('rubric-save')).toBeDisabled()
  expect(calls('PUT /app/rubrics/a')).toHaveLength(1)
})

test('the form is read only while a save runs, so nothing typed meanwhile is lost', async () => {
  const { rubrics } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  let release: () => void = () => {}
  const gate = new Promise<void>((r) => (release = r))
  const original = globalThis.fetch
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method === 'PUT') await gate
    return original(input, init)
  }) as typeof fetch
  try {
    renderApp('/workspace/org-a/rubrics/a')
    fireEvent.change(await screen.findByTestId('rubric-title'), { target: { value: 'Rapport 2' } })
    fireEvent.click(screen.getByTestId('rubric-save'))
    await waitFor(() => expect(screen.getByTestId('rubric-fields')).toBeDisabled())
    expect(screen.getByTestId('rubric-title')).toBeDisabled()
    expect(screen.getByTestId('rubric-c0-l0-points')).toBeDisabled()
    expect(screen.getByTestId('rubric-add-criterion')).toBeDisabled()
    release()
    expect(await screen.findByText('Grille enregistrée.')).toBeInTheDocument()
    expect(screen.getByTestId('rubric-title')).not.toBeDisabled()
    expect(screen.getByTestId('rubric-title')).toHaveValue('Rapport 2')
    expect(rubrics[0]!.title).toBe('Rapport 2')
  } finally {
    globalThis.fetch = original
  }
})

test('a move is announced, and the focus stays on an arrow when the pressed one ends disabled', async () => {
  rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  const up = await screen.findByTestId('rubric-c1-up')
  up.focus()
  fireEvent.click(up)
  expect(screen.getByTestId('rubric-c0-title')).toHaveValue('Forme')
  expect(screen.getByTestId('rubric-c0-up')).toBeDisabled()
  await waitFor(() => expect(screen.getByTestId('rubric-c0-down')).toHaveFocus())
  expect(screen.getByTestId('rubric-announce')).toHaveTextContent('Critère déplacé en position 1 sur 2.')

  // Down to the last place: the up arrow takes the focus.
  fireEvent.click(screen.getByTestId('rubric-c0-down'))
  await waitFor(() => expect(screen.getByTestId('rubric-c1-up')).toHaveFocus())
  expect(screen.getByTestId('rubric-announce')).toHaveTextContent('Critère déplacé en position 2 sur 2.')

  // Levels too.
  const down = screen.getByTestId('rubric-c0-l0-down')
  down.focus()
  fireEvent.click(down)
  expect(screen.getByTestId('rubric-c0-l1-title')).toHaveValue('Faible')
  await waitFor(() => expect(screen.getByTestId('rubric-c0-l1-up')).toHaveFocus())
  expect(screen.getByTestId('rubric-announce')).toHaveTextContent('Niveau déplacé en position 2 sur 2 (critère 1).')
})

test('duplicate waits for unsaved edits to be saved', async () => {
  const { calls } = rubricsBackend([rubric({ id: 'a', title: 'Rapport' })])
  renderApp('/workspace/org-a/rubrics/a')
  expect(await screen.findByTestId('rubric-duplicate')).not.toBeDisabled()
  expect(screen.queryByTestId('rubric-duplicate-hint')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('rubric-title'), { target: { value: 'Rapport 2' } })
  expect(screen.getByTestId('rubric-duplicate')).toBeDisabled()
  expect(screen.getByTestId('rubric-duplicate-hint')).toHaveTextContent('ne seraient pas copiées')
  fireEvent.click(screen.getByTestId('rubric-save'))
  expect(await screen.findByText('Grille enregistrée.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('rubric-duplicate')).not.toBeDisabled())
  expect(calls('POST /app/rubrics/a/duplicate')).toHaveLength(0)
})

test('the list shows uses, filters by them and flags a repeated title', async () => {
  rubricsBackend(
    [rubric({ id: 'a', title: 'Rapport' }), rubric({ id: 'b', title: 'Rapport' }), rubric({ id: 'c', title: 'TP' })],
    { a: { assignments: 2, questions: 1, recent: [{ kind: 'assignment', id: 'x', title: 'Devoir 2', context_id: 'k', context_title: 'GI2' }] } },
  )
  const { container } = renderApp('/workspace/org-a/rubrics')
  expect(await screen.findByTestId('rubrics-uses-counts-a')).toHaveTextContent('Devoirs : 2 · Questions : 1')
  expect(screen.getByTestId('rubrics-use-a-assignment-x')).toHaveTextContent('Devoir 2 — GI2')
  expect(screen.getByTestId('rubrics-uses-none-b')).toHaveTextContent('Aucun travail')
  expect(screen.getByTestId('rubrics-levels-a')).toHaveTextContent('2')
  expect(screen.getByTestId('rubrics-duplicate-title-a')).toBeInTheDocument()
  expect(screen.queryByTestId('rubrics-duplicate-title-c')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('rubrics-filter-unused'))
  expect(screen.queryByTestId('rubrics-link-a')).not.toBeInTheDocument()
  expect(screen.getByTestId('rubrics-link-b')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('rubrics-filter-used'))
  expect(screen.getByTestId('rubrics-link-a')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a template makes a rubric and opens it', async () => {
  const { calls } = rubricsBackend([])
  renderApp('/workspace/org-a/rubrics')
  fireEvent.click(await screen.findByTestId('rubrics-new'))
  fireEvent.click(await screen.findByTestId('rubrics-new-template'))
  fireEvent.click(await screen.findByTestId('rubrics-template-report-use'))
  expect(await screen.findByTestId('rubric-form')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/rubrics/from-template')[0]![1]!.body))).toEqual({ key: 'report', language: 'fr' })
})

test('a refused CSV lists the rows', async () => {
  rubricsBackend([])
  renderApp('/workspace/org-a/rubrics')
  fireEvent.click(await screen.findByTestId('rubrics-new'))
  fireEvent.click(await screen.findByTestId('rubrics-new-csv'))
  fireEvent.change(await screen.findByTestId('rubrics-csv-file'), { target: { files: [new File(['a,b,c'], 'grille.csv', { type: 'text/csv' })] } })
  await waitFor(() => expect(screen.getByTestId('rubrics-csv-title')).toHaveValue('grille'))
  fireEvent.click(screen.getByTestId('rubrics-csv-submit'))
  expect(await screen.findByTestId('rubrics-csv-error-0')).toHaveTextContent('Ligne 3 : Points invalides.')
})

test('a rubric lists its uses', async () => {
  rubricsBackend([rubric({ id: 'a', title: 'Rapport' })], {}, [
    { kind: 'assignment', id: 'x', title: 'Devoir 2', context_id: 'k', context_title: 'GI2', attached_at: '2026-11-10T10:00:00Z', source: 'changed', graded: true, archived: true, retired: false },
  ])
  renderApp('/workspace/org-a/rubrics/a')
  expect(await screen.findByTestId('rubric-use-assignment-x-title')).toHaveTextContent('Devoir 2')
  expect(screen.getByTestId('rubric-use-assignment-x-source')).toHaveTextContent('Modifiée depuis')
  expect(screen.getByTestId('rubric-use-assignment-x-graded')).toBeInTheDocument()
  expect(screen.getByTestId('rubric-use-assignment-x-archived')).toBeInTheDocument()
})
