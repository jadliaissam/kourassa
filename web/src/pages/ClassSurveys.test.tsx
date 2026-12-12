import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Survey, SurveyForm } from '../workspace/surveys-api'

// The class's Polls tab, the professor's side (SV-T03): the list, the
// create dialog with a template, the access mode and the public link, the
// form builder (palette, settings, logic, the institutional-ID guard, the
// lock), the preview and open and close.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (archived: string | null = null) => ({
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const FORM: SurveyForm = {
  pages: [
    {
      id: 'p1', title: 'Cours', description: '', logic: null,
      questions: [
        {
          id: 'q1', key: 'satisfied', type: 'single_choice', label: 'Satisfait ?', help: '', placeholder: '', required: true, default_value: null, institutional_id: false, settings: {},
          options: [{ id: 'o1', value: '1', label: 'Oui' }, { id: 'o2', value: '2', label: 'Non' }], rows: [], logic: null,
        },
        { id: 'q2', key: 'why', type: 'long_text', label: 'Pourquoi ?', help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null },
      ],
    },
  ],
}
const survey = (patch: Partial<Survey> = {}): Survey => ({
  id: 's1', class_id: 'k', title: 'Évaluation', description: '', thanks_message: '', status: 'draft', state: 'draft', opens_at: null, closes_at: null, timezone: 'Africa/Casablanca',
  anonymous: false, max_responses: 1, allow_edit: false, allow_draft: true, group_ids: [], reminder_hours: null, access: 'signin', public_link: null, public_allowed: true, locked: false,
  template: null, counts: { class: 0, public: 0, drafts: 0, questions: 2 }, form: FORM, opened_at: null, closed_at: null, created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', ...patch,
})
const LINK = { token: 'tok123', path: '/s/tok123', paused: false, cap: 500, proof_of_work: true, answering: true }

function backend(initial: Survey[] | 'fail', archived: string | null = null) {
  let items = initial === 'fail' ? [] : initial
  const calls: { key: string; body: unknown }[] = []
  const swap = (id: string, patch: Partial<Survey>) => {
    items = items.map((x) => (x.id === id ? { ...x, ...patch } : x))
    return items.find((x) => x.id === id)!
  }
  const idOf = (url: URL) => decodeURIComponent(url.pathname.split('/')[5]!)
  const body = (init: RequestInit | undefined) => JSON.parse(String(init?.body ?? 'null')) as Record<string, unknown>
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls(archived) }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ id: 'g1', kind: 'td', name: 'TD1', members: 3 }] }),
      'GET /app/surveys/templates': () => json(200, { templates: [{ key: 'exit_ticket', title: 'Ticket de sortie', description: 'Trois questions.', questions: 3 }] }),
      'GET /app/classes/k/surveys': () => (initial === 'fail' ? apiError(500, 'internal') : json(200, { surveys: items.map((s) => ({ ...s, form: undefined })), public_allowed: true })),
      'POST /app/classes/k/surveys': (init) => {
        const b = body(init)
        calls.push({ key: 'create', body: b })
        const s = survey({ id: 'new1', title: String(b.title), counts: { class: 0, public: 0, drafts: 0, questions: 0 }, form: { pages: [{ id: 'np', title: '', description: '', logic: null, questions: [] }] } })
        items = [...items, s]
        return json(201, { survey: s })
      },
      'GET /app/classes/k/surveys/*': (_i, url) => json(200, { survey: items.find((x) => x.id === idOf(url)) }),
      'PUT /app/classes/k/surveys/*': (init, url) => {
        const b = body(init)
        calls.push({ key: 'settings', body: b })
        return json(200, { survey: swap(idOf(url), { title: String(b.title) }) })
      },
      'PUT /app/classes/k/surveys/*/form': (init, url) => {
        const b = body(init) as unknown as SurveyForm
        calls.push({ key: 'form', body: b })
        // The server gives ids to the new items.
        const form: SurveyForm = { pages: b.pages.map((p, i) => ({ ...p, id: p.id ?? `np${i}`, questions: p.questions.map((q, j) => ({ ...q, id: q.id ?? `nq${i}${j}`, settings: q.settings ?? {} })) })) }
        return json(200, { survey: swap(idOf(url), { form, counts: { class: 0, public: 0, drafts: 0, questions: form.pages.flatMap((p) => p.questions).length } }) })
      },
      'PUT /app/classes/k/surveys/*/access': (init, url) => {
        const b = body(init)
        calls.push({ key: 'access', body: b })
        const access = b.access as Survey['access']
        return json(200, { survey: swap(idOf(url), { access, public_link: access === 'signin' ? null : { ...LINK, cap: Number(b.public_cap), proof_of_work: Boolean(b.proof_of_work) } }) })
      },
      'PUT /app/classes/k/surveys/*/public-link': (init, url) => {
        const b = body(init)
        calls.push({ key: 'pause', body: b })
        const cur = items.find((x) => x.id === idOf(url))!
        return json(200, { survey: swap(idOf(url), { public_link: { ...cur.public_link!, paused: Boolean(b.paused) } }) })
      },
      'POST /app/classes/k/surveys/*/public-link/token': (_i, url) => {
        calls.push({ key: 'regenerate', body: null })
        const cur = items.find((x) => x.id === idOf(url))!
        return json(200, { survey: swap(idOf(url), { public_link: { ...cur.public_link!, token: 'newtok', path: '/s/newtok' } }) })
      },
      'POST /app/classes/k/surveys/*/open': (_i, url) => {
        calls.push({ key: 'open', body: null })
        return json(200, { survey: swap(idOf(url), { status: 'open', state: 'open' }) })
      },
      'POST /app/classes/k/surveys/*/close': (_i, url) => {
        calls.push({ key: 'close', body: null })
        return json(200, { survey: swap(idOf(url), { status: 'closed', state: 'closed' }) })
      },
      'DELETE /app/classes/k/surveys/*': (_i, url) => {
        items = items.filter((x) => x.id !== idOf(url))
        return new Response(null, { status: 204 })
      },
    },
  })
  return { api, calls }
}

const open = async (s: Survey = survey()) => {
  const b = backend([s])
  const r = renderApp('/workspace/org-a/classes/k?tab=surveys')
  fireEvent.click(await screen.findByTestId(`surveys-s-${s.id}-open`))
  await screen.findByTestId('survey-title')
  return { ...b, ...r }
}

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the list: summary, state, access, counts and closing date', async () => {
    backend([survey({ counts: { class: 3, public: 2, drafts: 0, questions: 2 }, status: 'open', state: 'open', access: 'both', public_link: LINK, closes_at: '2026-12-20T10:00:00Z', anonymous: true }), survey({ id: 's2', title: 'Fin de cours' })])
    const r = renderApp('/workspace/org-a/classes/k?tab=surveys')
    expect(await screen.findByTestId('surveys-summary')).toHaveTextContent('Polls : 2')
    expect(screen.getByTestId('surveys-s-s1-open')).toHaveTextContent('Évaluation')
    expect(screen.getByTestId('surveys-s-s1-state')).toHaveTextContent('Ouvert')
    expect(screen.getByTestId('surveys-s-s1-access')).toHaveTextContent('Les deux')
    expect(screen.getByTestId('surveys-s-s1-responses')).toHaveTextContent('Réponses : 5')
    expect(screen.getByTestId('surveys-s-s1-anonymous')).toBeInTheDocument()
    expect(screen.getByTestId('surveys-s-s2-state')).toHaveTextContent('Brouillon')
    expect(screen.getByTestId('surveys-s-s2-closes')).toHaveTextContent('Sans date de clôture')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('empty and failed lists', async () => {
    backend([])
    const r = renderApp('/workspace/org-a/classes/k?tab=surveys')
    expect(await screen.findByTestId('surveys-empty')).toBeInTheDocument()
    r.unmount()
    backend('fail')
    renderApp('/workspace/org-a/classes/k?tab=surveys')
    expect(await screen.findByTestId('surveys-error')).toBeInTheDocument()
  })

  test('an archived class is read only: no new survey, no builder tools', async () => {
    backend([survey()], '2026-11-01T00:00:00Z')
    renderApp('/workspace/org-a/classes/k?tab=surveys')
    expect(await screen.findByTestId('surveys-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('surveys-new')).toBeNull()
    fireEvent.click(await screen.findByTestId('surveys-s-s1-open'))
    await screen.findByTestId('survey-builder')
    expect(screen.queryByTestId('survey-palette')).toBeNull()
    expect(screen.queryByTestId('survey-builder-save')).toBeNull()
    expect(screen.queryByTestId('survey-open')).toBeNull()
  })

  test('create from a template sends the template and the locale, then opens the survey', async () => {
    const { calls } = backend([])
    renderApp('/workspace/org-a/classes/k?tab=surveys')
    fireEvent.click(await screen.findByTestId('surveys-empty-new'))
    expect(screen.getByTestId('surveys-form-submit')).toBeDisabled()
    fireEvent.change(screen.getByTestId('surveys-form-name'), { target: { value: 'Ticket' } })
    await waitFor(() => expect(screen.getByTestId('surveys-form-template-option-exit_ticket')).toBeInTheDocument())
    fireEvent.click(screen.getByTestId('surveys-form-template-option-exit_ticket'))
    expect(screen.getByTestId('surveys-form-template-option-exit_ticket')).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(screen.getByTestId('surveys-form-submit'))
    expect(await screen.findByTestId('survey-title')).toHaveTextContent('Ticket')
    expect(calls[0]!.body).toMatchObject({ title: 'Ticket', template: 'exit_ticket', locale: 'fr', anonymous: false, max_responses: 1 })
  })

  test('the builder: add a question, its key follows the label, save sends the whole form', async () => {
    const { calls } = await open()
    expect(screen.getByTestId('survey-builder-summary')).toHaveTextContent('Pages : 1 · Questions : 2')
    fireEvent.click(screen.getByTestId('survey-palette-short_text'))
    const label = screen.getByTestId(/^survey-q-u\d+-label$/)
    fireEvent.change(label, { target: { value: 'Votre prénom' } })
    expect(screen.getByTestId(/^survey-q-u\d+-key$/)).toHaveValue('votre_prenom')
    expect(screen.getByTestId('survey-builder-dirty')).toBeInTheDocument()
    expect(screen.getByTestId('survey-open')).toBeDisabled()
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
    const sent = calls.find((c) => c.key === 'form')!.body as SurveyForm
    expect(sent.pages[0]!.questions.map((q) => q.key)).toEqual(['satisfied', 'why', 'votre_prenom'])
    expect(sent.pages[0]!.questions[0]!.options).toEqual([{ id: 'o1', value: '1', label: 'Oui' }, { id: 'o2', value: '2', label: 'Non' }])
    await waitFor(() => expect(screen.queryByTestId('survey-builder-dirty')).toBeNull())
    expect(screen.getByTestId('survey-open')).toBeEnabled()
  })

  test('import from JSON: the AI prompt to copy, then the questions join the form and save', async () => {
    const { calls } = await open()
    fireEvent.click(screen.getByTestId('survey-builder-import'))
    const dialog = await screen.findByTestId('survey-import')
    fireEvent.change(screen.getByTestId('survey-import-topic'), { target: { value: 'le cours de réseaux' } })
    expect((screen.getByTestId('survey-import-prompt') as HTMLTextAreaElement).value).toContain('le cours de réseaux')
    expect(screen.getByTestId('survey-import-confirm')).toBeDisabled()
    fireEvent.change(screen.getByTestId('survey-import-json'), { target: { value: '[{"type": "checkbox", "label": "x"}]' } })
    expect(screen.getByTestId('survey-import-error')).toHaveTextContent('Type de question inconnu « checkbox »')
    fireEvent.change(screen.getByTestId('survey-import-json'), {
      target: { value: JSON.stringify({ pages: [{ title: 'Contenu', questions: [{ type: 'rating', key: 'note', label: 'Note du cours', settings: { min: 1, max: 5 } }, { type: 'ranking', label: 'Classez', options: ['A', 'B'] }] }] }) },
    })
    expect(screen.getByTestId('survey-import-footer-note')).toHaveTextContent('Prêt : 1 page(s), 2 question(s).')
    expectNoDuplicateTestIds(dialog)
    expectEveryElementHasTestId(dialog)
    fireEvent.click(screen.getByTestId('survey-import-confirm'))
    await waitFor(() => expect(screen.queryByTestId('survey-import')).toBeNull())
    expect(screen.getByTestId('survey-builder-summary')).toHaveTextContent('Pages : 2 · Questions : 4')
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
    const sent = calls.find((c) => c.key === 'form')!.body as SurveyForm
    expect(sent.pages[1]!.title).toBe('Contenu')
    expect(sent.pages[1]!.questions.map((q) => q.key)).toEqual(['note', 'classez'])
  })

  test('import replace swaps the form', async () => {
    await open()
    fireEvent.click(screen.getByTestId('survey-builder-import'))
    fireEvent.click(await screen.findByTestId('survey-import-mode-replace'))
    fireEvent.change(screen.getByTestId('survey-import-json'), { target: { value: '[{"type": "email", "label": "E-mail"}]' } })
    fireEvent.click(screen.getByTestId('survey-import-confirm'))
    await waitFor(() => expect(screen.getByTestId('survey-builder-summary')).toHaveTextContent('Pages : 1 · Questions : 1'))
  })

  test('a question with no label blocks the save and says why', async () => {
    await open()
    fireEvent.click(screen.getByTestId('survey-palette-number'))
    expect(screen.getByTestId('survey-builder-save')).toBeDisabled()
    expect(screen.getByTestId('survey-builder-problems')).toHaveTextContent('l’intitulé est vide')
  })

  test('validation settings of a text question and a choice question', async () => {
    const { calls } = await open()
    fireEvent.click(screen.getByTestId('survey-q-q2-toggle'))
    fireEvent.change(screen.getByTestId('survey-q-q2-min-length'), { target: { value: '5' } })
    fireEvent.change(screen.getByTestId('survey-q-q2-pattern'), { target: { value: '[a-z]+' } })
    fireEvent.change(screen.getByTestId('survey-q-q2-charset'), { target: { value: 'letters' } })
    fireEvent.click(screen.getByTestId('survey-q-q1-toggle'))
    fireEvent.click(screen.getByTestId('survey-q-q1-options-add'))
    fireEvent.change(screen.getByTestId('survey-q-q1-options-2-label'), { target: { value: 'Peut-être' } })
    fireEvent.click(screen.getByTestId('survey-q-q1-options-0-remove'))
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
    const sent = calls.find((c) => c.key === 'form')!.body as SurveyForm
    expect(sent.pages[0]!.questions[1]!.settings).toEqual({ min_length: 5, pattern: '[a-z]+', charset: 'letters' })
    expect(sent.pages[0]!.questions[0]!.options.map((o) => o.label)).toEqual(['Non', 'Peut-être'])
  })

  test('logic: a rule on an earlier question, sent by key', async () => {
    const { calls } = await open()
    fireEvent.click(screen.getByTestId('survey-q-q2-toggle'))
    fireEvent.click(screen.getByTestId('survey-q-q2-logic-add'))
    expect(screen.getByTestId('survey-q-q2-logic-c0-question')).toHaveValue('satisfied')
    fireEvent.change(screen.getByTestId('survey-q-q2-logic-c0-value'), { target: { value: '2' } })
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
    const sent = calls.find((c) => c.key === 'form')!.body as SurveyForm
    expect(sent.pages[0]!.questions[1]!.logic).toEqual({ action: 'show', when: { question: 'satisfied', op: 'equals', value: '2' } })
  })

  test('the first question cannot take a rule (no earlier question)', async () => {
    await open()
    fireEvent.click(screen.getByTestId('survey-q-q1-toggle'))
    expect(screen.getByTestId('survey-q-q1-logic-add')).toBeDisabled()
    expect(screen.getByTestId('survey-q-q1-logic-none')).toBeInTheDocument()
  })

  test('deleting a question drops the rules that name it', async () => {
    const withRule = survey({ form: { pages: [{ ...FORM.pages[0]!, questions: [FORM.pages[0]!.questions[0]!, { ...FORM.pages[0]!.questions[1]!, logic: { action: 'show', when: { question: 'satisfied', op: 'equals', value: '1' } } }] }] } })
    const { calls } = await open(withRule)
    fireEvent.click(screen.getByTestId('survey-q-q1-remove'))
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
    const sent = calls.find((c) => c.key === 'form')!.body as SurveyForm
    expect(sent.pages[0]!.questions).toHaveLength(1)
    expect(sent.pages[0]!.questions[0]!.logic).toBeNull()
  })

  test('pages: add one, give it a rule on an earlier page and remove it', async () => {
    await open()
    fireEvent.click(screen.getByTestId('survey-page-add'))
    expect(screen.getByTestId('survey-builder-summary')).toHaveTextContent('Pages : 2')
    fireEvent.click(screen.getByTestId('survey-page-logic-add'))
    expect(screen.getByTestId('survey-page-logic-c0-question')).toHaveValue('satisfied')
    fireEvent.click(screen.getByTestId('survey-page-remove'))
    expect(screen.getByTestId('survey-builder-summary')).toHaveTextContent('Pages : 1')
  })

  test('an institutional-ID question is refused on an anonymous survey and on a public one', async () => {
    await open(survey({ anonymous: true }))
    fireEvent.click(screen.getByTestId('survey-q-q1-toggle'))
    // Only a short text asks for the ID: add one.
    fireEvent.click(screen.getByTestId('survey-palette-short_text'))
    const box = screen.getByTestId(/^survey-q-u\d+-institutional-id$/)
    expect(box).toBeDisabled()
    expect(screen.getByTestId(/^survey-q-u\d+-institutional-id-hint$/)).toHaveTextContent('anonyme ou public')
  })

  test('an existing institutional-ID question blocks the save and the anonymous setting', async () => {
    const idForm: SurveyForm = { pages: [{ ...FORM.pages[0]!, questions: [{ ...FORM.pages[0]!.questions[1]!, id: 'q3', key: 'matricule', type: 'short_text', label: 'Matricule', institutional_id: true }] }] }
    await open(survey({ form: idForm, anonymous: true }))
    expect(screen.getByTestId('survey-builder-problems')).toHaveTextContent('matricule est refusé')
    fireEvent.click(screen.getByTestId('survey-q-q3-toggle'))
    expect(screen.getByTestId('survey-q-q3-institutional-error')).toBeInTheDocument()
    fireEvent.change(screen.getByTestId('survey-q-q3-label'), { target: { value: 'Matricule étudiant' } })
    expect(screen.getByTestId('survey-builder-save')).toBeDisabled()
  })

  test('the anonymous switch is refused while a question asks for the ID', async () => {
    const idForm: SurveyForm = { pages: [{ ...FORM.pages[0]!, questions: [{ ...FORM.pages[0]!.questions[1]!, id: 'q3', key: 'matricule', type: 'short_text', label: 'Matricule', institutional_id: true }] }] }
    await open(survey({ form: idForm }))
    fireEvent.click(screen.getByTestId('survey-edit'))
    fireEvent.click(screen.getByTestId('survey-settings-anonymous'))
    expect(screen.getByTestId('survey-settings-id-blocked')).toBeInTheDocument()
    expect(screen.getByTestId('survey-settings-submit')).toBeDisabled()
  })

  test('the settings dialog replaces every field and sends dates as the org wall clock', async () => {
    const { calls } = await open(survey({ closes_at: '2026-12-20T10:00:00Z' }))
    fireEvent.click(screen.getByTestId('survey-edit'))
    await waitFor(() => expect(screen.getByTestId('survey-settings-closes')).toHaveValue('2026-12-20T10:00'))
    fireEvent.change(screen.getByTestId('survey-settings-name'), { target: { value: 'Évaluation 2' } })
    fireEvent.click(screen.getByTestId('survey-settings-group-g1'))
    fireEvent.click(screen.getByTestId('survey-settings-submit'))
    await waitFor(() => expect(calls[0]?.key).toBe('settings'))
    expect(calls[0]!.body).toEqual({
      title: 'Évaluation 2', description: '', thanks_message: '', opens_at: null, closes_at: '2026-12-20T10:00', anonymous: false, max_responses: 1, allow_edit: false, allow_draft: true, group_ids: ['g1'], reminder_hours: null,
    })
  })

  test('a sign-in poll has no sharing: no access tab, no public link', async () => {
    await open()
    expect(screen.getByTestId('survey-tab-form')).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByTestId('survey-tab-access')).toBeNull()
    expect(screen.queryByTestId('survey-access')).toBeNull()
    expect(screen.queryByTestId('survey-link-url')).toBeNull()
  })

  test('an older public poll keeps its access tab: link, QR, pause and regenerate, and can go back to sign-in', async () => {
    const { calls } = await open(survey({ access: 'public', public_link: LINK }))
    fireEvent.click(screen.getByTestId('survey-tab-access'))
    expect(screen.getByTestId('survey-access-anonymity')).toHaveTextContent('anonymes')
    expect(await screen.findByTestId('survey-link-url')).toHaveValue(`${window.location.origin}/s/tok123`)
    expect(screen.getByTestId('survey-link-copy')).toBeInTheDocument()
    expect(await screen.findByTestId('survey-link-qr')).toHaveAttribute('data-value', `${window.location.origin}/s/tok123`)
    expect(screen.getByTestId('survey-link-state')).toHaveTextContent('Répond')
    fireEvent.click(screen.getByTestId('survey-link-pause'))
    await waitFor(() => expect(screen.getByTestId('survey-link-state')).toHaveTextContent('En pause'))
    expect(calls.find((c) => c.key === 'pause')!.body).toEqual({ paused: true })
    fireEvent.click(screen.getByTestId('survey-link-regenerate'))
    fireEvent.click(screen.getByTestId('survey-link-regenerate-confirm-submit'))
    await waitFor(() => expect(screen.getByTestId('survey-link-url')).toHaveValue(`${window.location.origin}/s/newtok`))
    fireEvent.click(screen.getByTestId('survey-access-mode-signin'))
    fireEvent.click(screen.getByTestId('survey-access-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'access')).toBeDefined())
    expect(calls.find((c) => c.key === 'access')!.body).toEqual({ access: 'signin', public_cap: null, proof_of_work: true })
  })

  test('access: an older public poll with a question asking for the ID cannot save its link options', async () => {
    const idForm: SurveyForm = { pages: [{ ...FORM.pages[0]!, questions: [{ ...FORM.pages[0]!.questions[1]!, id: 'q3', key: 'matricule', type: 'short_text', label: 'Matricule', institutional_id: true }] }] }
    await open(survey({ access: 'public', public_link: LINK, form: idForm }))
    fireEvent.click(screen.getByTestId('survey-tab-access'))
    expect(screen.getByTestId('survey-access-id-blocked')).toBeInTheDocument()
    fireEvent.change(screen.getByTestId('survey-access-cap'), { target: { value: '200' } })
    expect(screen.getByTestId('survey-access-save')).toBeDisabled()
  })

  test('a survey with responses: the access and the structure are fixed, the wording is not', async () => {
    const { calls } = await open(survey({ locked: true, counts: { class: 4, public: 0, drafts: 0, questions: 2 } }))
    expect(screen.getByTestId('survey-locked')).toBeInTheDocument()
    expect(screen.queryByTestId('survey-tab-access')).toBeNull()
    expect(screen.queryByTestId('survey-palette')).toBeNull()
    expect(screen.queryByTestId('survey-builder-import')).toBeNull()
    expect(screen.queryByTestId('survey-q-q1-remove')).toBeNull()
    fireEvent.click(screen.getByTestId('survey-q-q1-toggle'))
    expect(screen.getByTestId('survey-q-q1-key')).toBeDisabled()
    expect(screen.queryByTestId('survey-q-q1-options-add')).toBeNull()
    fireEvent.change(screen.getByTestId('survey-q-q1-label'), { target: { value: 'Satisfait du cours ?' } })
    fireEvent.change(screen.getByTestId('survey-q-q1-options-0-label'), { target: { value: 'Tout à fait' } })
    fireEvent.click(screen.getByTestId('survey-builder-save'))
    await waitFor(() => expect(calls.find((c) => c.key === 'form')).toBeDefined())
  })

  test('open and close', async () => {
    const { calls } = await open()
    fireEvent.click(screen.getByTestId('survey-open'))
    await waitFor(() => expect(screen.getByTestId('survey-state')).toHaveTextContent('Ouvert'))
    fireEvent.click(screen.getByTestId('survey-close'))
    await waitFor(() => expect(screen.getByTestId('survey-state')).toHaveTextContent('Clos'))
    expect(calls.map((c) => c.key)).toEqual(['open', 'close'])
    expect(screen.getByTestId('survey-open')).toHaveTextContent('Rouvrir')
  })

  test('the preview shows the form as a student, a rule hiding or showing a question', async () => {
    const ruled = survey({ form: { pages: [{ ...FORM.pages[0]!, questions: [FORM.pages[0]!.questions[0]!, { ...FORM.pages[0]!.questions[1]!, logic: { action: 'show', when: { question: 'satisfied', op: 'equals', value: '2' } } }] }] } })
    const { container } = await open(ruled)
    fireEvent.click(screen.getByTestId('survey-builder-preview'))
    expect(await screen.findByTestId('survey-preview-q-satisfied')).toBeInTheDocument()
    expect(screen.queryByTestId('survey-preview-q-why')).toBeNull()
    fireEvent.click(screen.getByTestId('survey-preview-q-satisfied-option-2'))
    expect(screen.getByTestId('survey-preview-q-why')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('survey-preview-q-satisfied-option-1'))
    expect(screen.queryByTestId('survey-preview-q-why')).toBeNull()
    expectNoDuplicateTestIds(container.ownerDocument.body)
  })

  test('the preview of a public survey says answers are anonymous', async () => {
    await open(survey({ access: 'public', public_link: LINK }))
    fireEvent.click(screen.getByTestId('survey-builder-preview'))
    expect(await screen.findByTestId('survey-preview-anonymous')).toHaveTextContent('aucun compte')
    fireEvent.click(within(screen.getByTestId('survey-preview')).getByTestId('survey-preview-done'))
  })

  test('the whole detail screen has a test id on every element and no duplicates', async () => {
    const { container } = await open(survey({ access: 'both', public_link: LINK, status: 'open', state: 'open' }))
    fireEvent.click(screen.getByTestId('survey-q-q1-toggle'))
    fireEvent.click(screen.getByTestId('survey-tab-access'))
    await screen.findByTestId('survey-link-qr')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('delete asks for a confirmation', async () => {
    await open()
    fireEvent.click(screen.getByTestId('survey-more'))
    fireEvent.click(screen.getByTestId('survey-delete'))
    fireEvent.click(screen.getByTestId('survey-delete-confirm-submit'))
    await waitFor(() => expect(screen.queryByTestId('survey-title')).toBeNull())
  })
})
