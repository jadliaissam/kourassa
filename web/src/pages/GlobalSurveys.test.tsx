import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Survey, SurveyForm } from '../workspace/surveys-api'
import { defaultValidity, validityProblem } from './survey-form'

// The professor-level "Sondages" (SG-T04): the nav entry, the list, creating
// one, the access panel with its required validity date, the error copy and
// the org switch's off state.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const FORM: SurveyForm = {
  pages: [
    {
      id: 'p1', title: '', description: '', logic: null,
      questions: [{ id: 'q1', key: 'age', type: 'number', label: 'Âge ?', help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null }],
    },
  ],
}
const LINK = { token: 'tok123', path: '/s/tok123', paused: false, cap: 500, proof_of_work: true, answering: true }
const survey = (patch: Partial<Survey> = {}): Survey => ({
  id: 'g1', class_id: null, title: 'Usage du numérique', description: '', thanks_message: '', status: 'draft', state: 'draft', opens_at: null, closes_at: null, timezone: 'Africa/Casablanca',
  anonymous: true, max_responses: 1, allow_edit: false, allow_draft: false, group_ids: [], reminder_hours: null, access: 'public', public_link: LINK, public_allowed: true, locked: false,
  template: null, counts: { class: 0, public: 0, drafts: 0, questions: 1 }, form: FORM, opened_at: null, closed_at: null, created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', ...patch,
})

function backend(initial: Survey[], { allowed = true, openError = '' } = {}) {
  let items = initial
  const calls: { key: string; body: unknown }[] = []
  const idOf = (url: URL) => decodeURIComponent(url.pathname.split('/')[3]!)
  const swap = (id: string, patch: Partial<Survey>) => {
    items = items.map((x) => (x.id === id ? { ...x, ...patch } : x))
    return items.find((x) => x.id === id)!
  }
  const body = (init: RequestInit | undefined) => JSON.parse(String(init?.body ?? 'null')) as Record<string, unknown>
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/surveys/templates': () => json(200, { templates: [] }),
      'GET /app/global-surveys': () => json(200, { surveys: items.map((s) => ({ ...s, form: undefined, public_allowed: allowed })), public_allowed: allowed }),
      'POST /app/global-surveys': (init) => {
        const b = body(init)
        calls.push({ key: 'create', body: b })
        const s = survey({ id: 'new1', title: String(b.title), closes_at: null, counts: { class: 0, public: 0, drafts: 0, questions: 0 }, public_allowed: allowed })
        items = [...items, s]
        return json(201, { survey: s })
      },
      'GET /app/global-surveys/*': (_i, url) => json(200, { survey: { ...items.find((x) => x.id === idOf(url))!, public_allowed: allowed } }),
      'PUT /app/global-surveys/*': (init, url) => {
        const b = body(init)
        calls.push({ key: 'settings', body: b })
        return json(200, { survey: swap(idOf(url), { closes_at: '2027-01-10T22:59:00Z' }) })
      },
      'PUT /app/global-surveys/*/access': (init, url) => {
        const b = body(init)
        calls.push({ key: 'access', body: b })
        return json(200, { survey: swap(idOf(url), { public_link: { ...LINK, cap: Number(b.public_cap), proof_of_work: Boolean(b.proof_of_work) } }) })
      },
      'POST /app/global-surveys/*/open': (_i, url) => {
        calls.push({ key: 'open', body: null })
        if (openError) return apiError(409, openError)
        return json(200, { survey: swap(idOf(url), { status: 'open', state: 'open' }) })
      },
    },
  })
  return { api, calls }
}

describe('the nav entry', () => {
  stubDesktopViewport()

  test('professors see Sondages and it leads to the list', async () => {
    backend([])
    renderApp('/workspace/org-a')
    const entry = await screen.findByTestId('prof-shell-rail-item-surveys')
    expect(entry).toHaveTextContent('Sondages')
    expect(entry).toHaveAttribute('href', '/workspace/org-a/surveys')
  })

  test('students and the platform admin have no such entry', async () => {
    fakeApi({ account: { ...PROFESSOR, kind: 'student', active_org_id: 'org-a', email_verified: true }, routes: { 'GET /app/me/classes': () => json(200, { classes: [] }) } })
    const student = renderApp('/home')
    await screen.findByTestId('home-shell')
    expect(screen.queryByTestId('prof-shell-rail-item-surveys')).toBeNull()
    expect(document.querySelector('[data-testid$="-item-surveys"]')).toBeNull()
    student.unmount()
    fakeApi({ account: ADMIN, routes: { 'GET /app/admin/home': () => json(200, {}) } })
    renderApp('/admin')
    await waitFor(() => expect(screen.queryByTestId('prof-shell-rail-item-surveys')).toBeNull())
  })
})

describe('the list', () => {
  stubDesktopViewport()

  test('shows state, validity date, responses and link status, without ids twice', async () => {
    backend([survey({ status: 'open', state: 'open', closes_at: '2026-12-31T10:00:00Z', counts: { class: 0, public: 7, drafts: 0, questions: 1 } }), survey({ id: 'g2', title: 'Autre', public_link: { ...LINK, paused: true } })])
    const r = renderApp('/workspace/org-a/surveys')
    expect(await screen.findByTestId('global-surveys-title')).toHaveTextContent('Sondages')
    expect(await screen.findByTestId('global-surveys-s-g1-state')).toHaveTextContent('Ouvert')
    expect(screen.getByTestId('global-surveys-s-g1-responses')).toHaveTextContent('Réponses : 7')
    expect(screen.getByTestId('global-surveys-s-g1-closes')).toHaveTextContent('Valable jusqu')
    expect(screen.getByTestId('global-surveys-s-g1-link')).toBeInTheDocument()
    expect(screen.getByTestId('global-surveys-s-g2-link')).toHaveTextContent('En pause')
    expect(screen.getByTestId('global-surveys-s-g2-closes')).toBeInTheDocument()
    expect(screen.queryByTestId('global-surveys-s-g1-access')).toBeNull()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('the indicators, the state filter (with paused) and the search narrow the list', async () => {
    backend([
      survey({ status: 'open', state: 'open', closes_at: new Date(Date.now() + 2 * 86400000).toISOString(), counts: { class: 0, public: 7, drafts: 0, questions: 1 } }),
      survey({ id: 'g2', title: 'Autre enquête', public_link: { ...LINK, paused: true } }),
    ])
    renderApp('/workspace/org-a/surveys')
    expect(await screen.findByTestId('global-surveys-intro')).toHaveTextContent('sans compte')
    expect(await screen.findByTestId('global-surveys-kpi-open-value')).toHaveTextContent('1')
    expect(screen.getByTestId('global-surveys-kpi-drafts-value')).toHaveTextContent('1')
    expect(screen.getByTestId('global-surveys-kpi-responses-value')).toHaveTextContent('7')
    expect(screen.getByTestId('global-surveys-kpi-soon-value')).toHaveTextContent('1')
    expect(screen.getByTestId('global-surveys-s-g1-cap')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('global-surveys-filter-paused'))
    expect(screen.queryByTestId('global-surveys-s-g1')).toBeNull()
    expect(screen.getByTestId('global-surveys-s-g2')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('global-surveys-filter-all'))
    fireEvent.change(screen.getByTestId('global-surveys-search'), { target: { value: 'zzz' } })
    expect(screen.getByTestId('global-surveys-no-match')).toBeInTheDocument()
  })

  test('a template tile opens the dialog with that template chosen', async () => {
    const { calls } = backend([survey()])
    renderApp('/workspace/org-a/surveys')
    fireEvent.click(await screen.findByTestId('global-surveys-template-blank-pick'))
    expect(screen.getByTestId('global-surveys-form-template-option-blank')).toHaveAttribute('aria-checked', 'true')
    fireEvent.change(screen.getByTestId('global-surveys-form-name'), { target: { value: 'Vide' } })
    fireEvent.click(screen.getByTestId('global-surveys-form-submit'))
    await waitFor(() => expect(calls[0]?.body).toMatchObject({ title: 'Vide' }))
    expect(calls[0]!.body).not.toHaveProperty('template')
  })

  test('empty: explains global surveys are public research surveys', async () => {
    backend([])
    renderApp('/workspace/org-a/surveys')
    const empty = await screen.findByTestId('global-surveys-empty')
    expect(empty).toHaveTextContent('enquête de recherche publique')
    expect(empty).toHaveTextContent('vos étudiants ne le voient pas')
    expect(empty.textContent).not.toMatch(/classe/i)
  })

  test('org switch off: a notice replaces the create button', async () => {
    backend([], { allowed: false })
    renderApp('/workspace/org-a/surveys')
    expect(await screen.findByTestId('global-surveys-off')).toHaveTextContent('administrateur de la plateforme')
    expect(screen.queryByTestId('global-surveys-new')).toBeNull()
    expect(screen.queryByTestId('global-surveys-empty-new')).toBeNull()
  })

  test('create from the dialog sends a global body with the default validity, then opens the detail', async () => {
    const { calls } = backend([])
    renderApp('/workspace/org-a/surveys')
    fireEvent.click(await screen.findByTestId('global-surveys-empty-new'))
    expect(screen.getByTestId('global-surveys-form-submit')).toBeDisabled()
    fireEvent.change(screen.getByTestId('global-surveys-form-name'), { target: { value: 'Enquête' } })
    fireEvent.click(screen.getByTestId('global-surveys-form-submit'))
    expect(await screen.findByTestId('survey-title')).toHaveTextContent('Enquête')
    expect(calls[0]!.body).toMatchObject({ title: 'Enquête', anonymous: true, allow_draft: false, max_responses: 1, group_ids: [], closes_at: defaultValidity() })
  })

  test('a create refused with too_many_surveys shows its message', async () => {
    fakeApi({
      account: PROF,
      routes: {
        'GET /app/surveys/templates': () => json(200, { templates: [] }),
        'GET /app/global-surveys': () => json(200, { surveys: [], public_allowed: true }),
        'POST /app/global-surveys': () => apiError(409, 'too_many_surveys'),
      },
    })
    renderApp('/workspace/org-a/surveys')
    fireEvent.click(await screen.findByTestId('global-surveys-empty-new'))
    fireEvent.change(screen.getByTestId('global-surveys-form-name'), { target: { value: 'X' } })
    fireEvent.click(screen.getByTestId('global-surveys-form-submit'))
    expect(await screen.findByTestId('global-surveys-form-error')).toHaveTextContent('200 sondages')
  })
})

describe('the detail and its access panel', () => {
  stubDesktopViewport()

  test('public only: link, QR, anonymity note and a required validity date prefilled at +30 days', async () => {
    backend([survey()])
    const r = renderApp('/workspace/org-a/surveys/g1')
    expect(await screen.findByTestId('survey-title')).toHaveTextContent('Usage du numérique')
    expect(screen.getByTestId('survey-tab-access')).toHaveTextContent('Accès & partage')
    fireEvent.click(screen.getByTestId('survey-tab-access'))
    expect(screen.getByTestId('survey-publish-step-draft')).toHaveAttribute('aria-current', 'step')
    expect(screen.queryByTestId('survey-access-mode')).toBeNull()
    expect(screen.getByTestId('survey-link-url')).toHaveValue(`${window.location.origin}/s/tok123`)
    expect(screen.getByTestId('survey-access-anonymity')).toBeInTheDocument()
    expect(screen.getByTestId('survey-validity-input')).toHaveValue(defaultValidity())
    expect(screen.getByTestId('survey-validity-input')).toBeRequired()
    expect(screen.getByTestId('survey-validity-needed')).toBeInTheDocument()
    expect(screen.queryByTestId('survey-link-closes')).toBeNull()
    expect(screen.getByTestId('survey-back')).toHaveTextContent('Tous les sondages')
    expect(screen.getByTestId('survey-access').textContent).not.toMatch(/classe|étudiants/i)
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('opening is blocked until the validity date is saved, then the date is sent', async () => {
    const { calls } = backend([survey()])
    renderApp('/workspace/org-a/surveys/g1')
    await screen.findByTestId('survey-title')
    expect(screen.getByTestId('survey-open')).toBeDisabled()
    expect(screen.getByTestId('survey-open-needs-validity')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('survey-open-needs-validity-go'))
    expect(screen.getByTestId('survey-tab-access')).toHaveAttribute('aria-current', 'page')
    fireEvent.click(screen.getByTestId('survey-validity-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'settings')).toBeDefined())
    expect(calls.find((c) => c.key === 'settings')!.body).toMatchObject({ closes_at: defaultValidity(), anonymous: true, max_responses: 1 })
    await waitFor(() => expect(screen.getByTestId('survey-open')).toBeEnabled())
    expect(screen.queryByTestId('survey-open-needs-validity')).toBeNull()
  })

  test('the validity date is checked: empty, passed and more than 366 days', async () => {
    backend([survey()])
    renderApp('/workspace/org-a/surveys/g1')
    fireEvent.click(await screen.findByTestId('survey-tab-access'))
    const input = await screen.findByTestId('survey-validity-input')
    fireEvent.change(input, { target: { value: '' } })
    expect(await screen.findByText('La date de validité est obligatoire.')).toBeInTheDocument()
    expect(screen.getByTestId('survey-validity-save')).toBeDisabled()
    fireEvent.change(input, { target: { value: '2020-01-01T10:00' } })
    expect(await screen.findByText(/est passée/)).toBeInTheDocument()
    fireEvent.change(input, { target: { value: '2099-01-01T10:00' } })
    expect(await screen.findByText(/ne peut pas dépasser 366 jours/)).toBeInTheDocument()
    expect(screen.getByTestId('survey-validity-save')).toBeDisabled()
  })

  test('a quick duration fills the validity date at the end of that day', async () => {
    backend([survey()])
    renderApp('/workspace/org-a/surveys/g1')
    fireEvent.click(await screen.findByTestId('survey-tab-access'))
    fireEvent.click(screen.getByTestId('survey-validity-quick-7'))
    const d = new Date()
    d.setDate(d.getDate() + 7)
    expect((screen.getByTestId('survey-validity-input') as HTMLInputElement).value).toMatch(new RegExp(`^${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}T23:59$`))
    expect(screen.getByTestId('survey-validity-save')).toBeEnabled()
  })

  test('the cap and the proof of work save through the access route', async () => {
    const { calls } = backend([survey({ closes_at: '2026-12-31T10:00:00Z' })])
    renderApp('/workspace/org-a/surveys/g1')
    fireEvent.click(await screen.findByTestId('survey-tab-access'))
    fireEvent.change(await screen.findByTestId('survey-access-cap'), { target: { value: '120' } })
    fireEvent.click(screen.getByTestId('survey-access-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'access')).toBeDefined())
    expect(calls.find((c) => c.key === 'access')!.body).toEqual({ access: 'public', public_cap: 120, proof_of_work: true })
  })

  test('org switch off: a notice on the panel, opening disabled', async () => {
    backend([survey({ closes_at: '2026-12-31T10:00:00Z' })], { allowed: false })
    renderApp('/workspace/org-a/surveys/g1')
    fireEvent.click(await screen.findByTestId('survey-tab-access'))
    expect(await screen.findByTestId('survey-access-org-off')).toHaveTextContent('administrateur de la plateforme')
    expect(screen.getByTestId('survey-open')).toBeDisabled()
  })

  test.each([
    ['public_surveys_off', 'sondages publics'],
    ['too_many_open_surveys', '20 sondages ouverts'],
    ['closes_at_required', 'Valable jusqu'],
    ['survey_read_only', 'lecture seule'],
  ])('opening refused with %s shows its message', async (code, text) => {
    backend([survey({ closes_at: '2026-12-31T10:00:00Z' })], { openError: code })
    renderApp('/workspace/org-a/surveys/g1')
    await screen.findByTestId('survey-title')
    fireEvent.click(screen.getByTestId('survey-open'))
    expect(await screen.findByTestId('survey-action-error')).toHaveTextContent(text)
  })
})

describe('validity helpers', () => {
  const now = new Date(2026, 11, 10, 9, 30)
  test('the default is today + 30 days, end of day', () => {
    expect(defaultValidity(now)).toBe('2027-01-09T23:59')
  })
  test('problems: missing, passed, too far (366 days from max(now, opens))', () => {
    expect(validityProblem('', null, now)).toBe('missing')
    expect(validityProblem('2026-12-01T10:00', null, now)).toBe('passed')
    expect(validityProblem('2027-12-11T09:30', null, now)).toBeNull()
    expect(validityProblem('2027-12-11T09:31', null, now)).toBe('tooFar')
    expect(validityProblem('2028-01-02T10:00', '2027-01-01T10:00', now)).toBeNull()
    expect(validityProblem('2028-01-03T10:00', '2027-01-01T10:00', now)).toBe('tooFar')
  })
})
