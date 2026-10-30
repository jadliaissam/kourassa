import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Semester, Year } from '../admin/years-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const ORG = {
  id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca', locale_default: 'fr', upload_max_bytes: null,
  upload_types: null, grade_email_enabled: true, archived_at: null, created_at: '2026-10-30T08:00:00Z',
}

/** An in-memory years backend for org-a; `bodies` records request bodies by action. */
function yearsBackend(initial: Year[]) {
  const years = structuredClone(initial)
  const bodies: Record<string, unknown[]> = {}
  const body = (key: string, init?: RequestInit) => {
    const b = init?.body ? JSON.parse(String(init.body)) : undefined
    ;(bodies[key] ??= []).push(b)
    return b
  }
  const seg = (url: URL, i: number) => url.pathname.split('/')[i]!
  let n = 0
  fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/*': () => json(200, { org: ORG }),
      'GET /app/admin/orgs/*/years': () => json(200, { years }),
      'POST /app/admin/orgs/*/years': (init) => {
        const p = body('createYear', init)
        if (p.label === 'clash') return apiError(409, 'year_overlap')
        const y: Year = { id: `y${++n}`, ...p, semesters: [] }
        years.unshift(y)
        return json(201, { year: y })
      },
      'PUT /app/admin/orgs/*/years/*': (init, url) => {
        const y = years.find((y) => y.id === seg(url, 6))!
        Object.assign(y, body('updateYear', init))
        return json(200, { year: y })
      },
      'DELETE /app/admin/orgs/*/years/*': (_init, url) => {
        const i = years.findIndex((y) => y.id === seg(url, 6))
        if (years[i]!.semesters.length) return apiError(409, 'year_has_semesters')
        years.splice(i, 1)
        body('deleteYear')
        return new Response(null, { status: 204 })
      },
      'POST /app/admin/orgs/*/years/*/semesters': (init, url) => {
        const y = years.find((y) => y.id === seg(url, 6))!
        const s: Semester = { id: `s${++n}`, year_id: y.id, ...body('createSemester', init) }
        y.semesters.push(s)
        return json(201, { semester: s })
      },
      'PUT /app/admin/orgs/*/years/*/semesters/*': (init, url) => {
        const s = years.flatMap((y) => y.semesters).find((s) => s.id === seg(url, 8))!
        Object.assign(s, body('updateSemester', init))
        return json(200, { semester: s })
      },
      'DELETE /app/admin/orgs/*/years/*/semesters/*': (_init, url) => {
        for (const y of years) y.semesters = y.semesters.filter((s) => s.id !== seg(url, 8))
        body('deleteSemester')
        return new Response(null, { status: 204 })
      },
    },
  })
  return { years, bodies }
}

const Y2526: Year = {
  id: 'y-a', label: '2025-2026', starts_on: '2025-09-01', ends_on: '2026-08-31',
  semesters: [{ id: 's-a', year_id: 'y-a', label: 'S1', starts_on: '2025-09-15', ends_on: '2026-01-31' }],
}

function fill(prefix: string, label: string, starts: string, ends: string) {
  fireEvent.change(screen.getByTestId(`${prefix}-label`), { target: { value: label } })
  fireEvent.change(screen.getByTestId(`${prefix}-starts`), { target: { value: starts } })
  fireEvent.change(screen.getByTestId(`${prefix}-ends`), { target: { value: ends } })
}

test('the years list shows each year with its period and semester count', async () => {
  yearsBackend([Y2526])
  const { container } = renderApp('/admin/orgs/org-a/years')

  expect(await screen.findByTestId('years-link-y-a')).toHaveTextContent('2025-2026')
  expect(screen.getByTestId('years-dates-y-a')).toHaveTextContent('1 sept. 2025 – 31 août 2026')
  expect(screen.getByTestId('years-table-cell-y-a-semesters')).toHaveTextContent('1')
  expect(await screen.findByTestId('years-back')).toHaveTextContent('UH2')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('creating a year stays on the list; an overlap is shown under the dates', async () => {
  const { bodies } = yearsBackend([Y2526])
  const { app } = renderApp('/admin/orgs/org-a/years')

  fireEvent.click(await screen.findByTestId('years-new'))
  expectNoDuplicateTestIds(document.body)
  fill('year-create', 'clash', '2026-01-01', '2026-12-31')
  fireEvent.click(screen.getByTestId('year-create-submit'))
  expect(await screen.findByTestId('year-create-ends-error')).toHaveTextContent('chevauchent une autre année')

  fill('year-create', ' 2026-2027 ', '2026-09-01', '2027-08-31')
  fireEvent.click(screen.getByTestId('year-create-submit'))
  expect(await screen.findByTestId('years-link-y1')).toHaveTextContent('2026-2027')
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years')
  expect(bodies.createYear![1]).toEqual({ label: '2026-2027', starts_on: '2026-09-01', ends_on: '2027-08-31' })
})

test('editing a year stays on its page; deleting it returns to the list', async () => {
  const { bodies } = yearsBackend([{ ...Y2526, semesters: [] }])
  const { app, container } = renderApp('/admin/orgs/org-a/years/y-a')

  await screen.findByTestId('year-form')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  expect(screen.getByTestId('year-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('year-label'), { target: { value: '2025/2026' } })
  expect(screen.getByTestId('year-delete')).toBeDisabled()
  fireEvent.click(screen.getByTestId('year-save'))

  expect(await screen.findByText('Année enregistrée.')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years/y-a')
  await waitFor(() => expect(screen.getByTestId('year-header-title')).toHaveTextContent('2025/2026'))
  expect(bodies.updateYear).toEqual([{ label: '2025/2026', starts_on: '2025-09-01', ends_on: '2026-08-31' }])

  fireEvent.click(screen.getByTestId('year-delete'))
  fireEvent.click(within(screen.getByTestId('year-delete-confirm')).getByTestId('year-delete-confirm-submit'))
  expect(await screen.findByTestId('years-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('year-missing')).not.toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years')
  expect(app.router.state.location.search).toEqual({})
})

test('a year with semesters cannot be deleted: the reason is shown and the button is off', async () => {
  yearsBackend([Y2526])
  const { app } = renderApp('/admin/orgs/org-a/years/y-a')

  fireEvent.click(await screen.findByTestId('year-delete'))
  expect(screen.getByTestId('year-delete-confirm-message')).toHaveTextContent("Supprimez d'abord les semestres")
  expect(screen.getByTestId('year-delete-confirm-submit')).toBeDisabled()
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years/y-a')
})

test('semesters: create returns to the year page, edit stays on the semester, delete returns to the year', async () => {
  const { bodies } = yearsBackend([Y2526])
  const { app, container } = renderApp('/admin/orgs/org-a/years/y-a')

  fireEvent.click(await screen.findByTestId('semesters-new'))
  expectNoDuplicateTestIds(container)
  fill('semester-create', 'S2', '2026-02-01', '2026-06-30')
  fireEvent.click(screen.getByTestId('semester-create-submit'))
  expect(await screen.findByText('S2', { selector: 'a' })).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years/y-a')
  expect(bodies.createSemester).toEqual([{ label: 'S2', starts_on: '2026-02-01', ends_on: '2026-06-30' }])

  fireEvent.click(screen.getByTestId('semesters-link-s-a'))
  await screen.findByTestId('semester-form')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  fireEvent.change(screen.getByTestId('semester-label'), { target: { value: 'Semestre 1' } })
  fireEvent.click(screen.getByTestId('semester-save'))
  expect(await screen.findByText('Semestre enregistré.')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years/y-a/semesters/s-a')
  await waitFor(() => expect(screen.getByTestId('semester-header-title')).toHaveTextContent('Semestre 1'))

  fireEvent.click(screen.getByTestId('semester-delete'))
  fireEvent.click(screen.getByTestId('semester-delete-confirm-submit'))
  await screen.findByTestId('year-form')
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/years/y-a')
  await waitFor(() => expect(screen.queryByTestId('semesters-link-s-a')).not.toBeInTheDocument())
})

test('an unknown year or semester says so', async () => {
  yearsBackend([Y2526])
  renderApp('/admin/orgs/org-a/years/nope/semesters/nope')
  expect(await screen.findByTestId('semester-missing-title')).toHaveTextContent('Semestre introuvable')
})
