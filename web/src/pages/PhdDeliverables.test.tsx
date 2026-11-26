import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe as shownOf } from '../app/notification-kinds'
import type { Account } from '../auth/session'
import { translate } from '../i18n/translate'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { phdDeliverableHref, type PhdDeliverable, type PhdRecord } from '../workspace/phd-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = {
  ...PROFESSOR,
  id: 'stu-1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina Bennani',
  active_org_id: 'org-a',
  email_verified: true,
}

const RECORD: PhdRecord = {
  id: 'phd-1',
  org_id: 'org-a',
  supervisor_id: PROF.id,
  supervisor_name: 'Nadia Prof',
  role: 'supervisor',
  student: { id: 'stu-1', display_name: 'Amina Bennani' },
  title: 'Apprentissage profond appliqué',
  abstract_md: '',
  laboratory: '',
  specialty: '',
  enrollment_year: 2025,
  state: 'active',
  started_on: null,
  defended_on: null,
  read_only: false,
  created_at: '2026-11-10T10:00:00Z',
  updated_at: '2026-11-10T10:00:00Z',
  cosupervisors: [],
}

function entry(over: Partial<PhdDeliverable> = {}): PhdDeliverable {
  return {
    id: 'd-sup',
    phd_id: 'phd-1',
    kind: 'journal',
    title: 'Article du directeur',
    venue: 'Revue IA',
    year: 2026,
    status: 'draft',
    doi_or_url: '10.1000/xyz<1>#a?b',
    authors_text: 'A. Bennani',
    notes_md: '',
    created_by_role: 'supervisor',
    created_at: '2026-11-20T10:00:00Z',
    updated_at: '2026-11-20T10:00:00Z',
    ...over,
  }
}

const BY_STUDENT = entry({
  id: 'd-stu',
  kind: 'conference',
  title: 'Communication de la doctorante',
  venue: '',
  year: null,
  doi_or_url: 'HTTPS://example.org/a',
  created_by_role: 'student',
})

const change = (testId: string, value: string) => fireEvent.change(screen.getByTestId(testId), { target: { value } })
const click = (testId: string) => fireEvent.click(screen.getByTestId(testId))
const body = (init: RequestInit | undefined) => JSON.parse(String(init!.body)) as Record<string, unknown>
const checkIds = (container: HTMLElement) => {
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
}

interface Options {
  record?: PhdRecord
  account?: Account
  writeError?: () => string
}

function setup(side: 'student' | 'supervisor', entries: PhdDeliverable[], opts: Options = {}) {
  const student = side === 'student'
  const base = student ? '/app/me/phd/phd-1' : '/app/phd/phd-1'
  const fail = () => {
    const code = opts.writeError?.()
    if (!code) return null
    return apiError(code.startsWith('invalid') ? 400 : code === 'not_author' ? 403 : 409, code)
  }
  const patch = (id: string) => (init: RequestInit | undefined) => {
    const failed = fail()
    if (failed) return failed
    const i = entries.findIndex((e) => e.id === id)
    entries[i] = { ...entries[i]!, ...(body(init) as Partial<PhdDeliverable>) }
    return json(200, { deliverable: entries[i] })
  }
  const remove = (id: string) => () => {
    const failed = fail()
    if (failed) return failed
    entries.splice(
      entries.findIndex((e) => e.id === id),
      1,
    )
    return new Response(null, { status: 204 })
  }
  const api = fakeApi({
    account: opts.account ?? (student ? STUDENT : PROF),
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      [`GET ${base}`]: () => json(200, { phd: opts.record ?? RECORD }),
      [`GET ${base}/stages`]: () => json(200, { stages: [] }),
      [`GET ${base}/reports`]: () => json(200, { reports: [] }),
      [`GET ${base}/comments`]: () => json(200, { comments: [], next: '' }),
      'GET /app/phd/professors': () => json(200, { professors: [] }),
      [`GET ${base}/deliverables`]: () => json(200, { deliverables: [...entries] }),
      [`POST ${base}/deliverables`]: (init) => {
        const failed = fail()
        if (failed) return failed
        const created = entry({ ...(body(init) as Partial<PhdDeliverable>), id: 'd-new', created_by_role: side })
        entries.unshift(created)
        return json(201, { deliverable: created })
      },
      [`PATCH ${base}/deliverables/d-sup`]: patch('d-sup'),
      [`PATCH ${base}/deliverables/d-stu`]: patch('d-stu'),
      [`DELETE ${base}/deliverables/d-sup`]: remove('d-sup'),
      [`DELETE ${base}/deliverables/d-stu`]: remove('d-stu'),
    },
  })
  const view = renderApp(student ? '/home/phd/phd-1' : '/workspace/org-a/phd/phd-1')
  return { ...api, ...view, base }
}

test.each([
  ['supervisor', 'phd-deliverable', 'd-sup', 'd-stu'],
  ['student', 'student-phd-deliverable', 'd-stu', 'd-sup'],
] as const)('%s: adds, edits any entry and deletes only its own side’s', async (side, prefix, own, other) => {
  const { calls, container, base } = setup(side, [entry(), { ...BY_STUDENT }])

  expect(await screen.findByTestId(`${prefix}-edit-toggle-${other}`)).toBeInTheDocument()
  expect(screen.getByTestId(`${prefix}-delete-${own}`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${prefix}-delete-${other}`)).not.toBeInTheDocument()
  checkIds(container)

  click(`${prefix}-new`)
  expect(screen.getByTestId(`${prefix}-create-submit`)).toBeDisabled()
  change(`${prefix}-create-title`, 'Nouvelle communication')
  change(`${prefix}-create-kind`, 'conference')
  change(`${prefix}-create-year`, '2027')
  checkIds(container)
  click(`${prefix}-create-submit`)
  expect(await screen.findByTestId(`${prefix}-title-d-new`)).toHaveTextContent('Nouvelle communication')
  expect(body(calls(`POST ${base}/deliverables`)[0]![1])).toEqual({
    kind: 'conference',
    title: 'Nouvelle communication',
    venue: '',
    year: 2027,
    status: 'draft',
    doi_or_url: '',
    authors_text: '',
    notes_md: '',
  })

  // An edit sends only what changed; an emptied year clears it.
  click(`${prefix}-edit-toggle-d-sup`)
  change(`${prefix}-edit-d-sup-status`, 'accepted')
  change(`${prefix}-edit-d-sup-year`, '')
  checkIds(container)
  click(`${prefix}-edit-d-sup-submit`)
  await waitFor(() => expect(screen.getByTestId(`${prefix}-status-d-sup`)).toHaveTextContent('Accepté'))
  expect(body(calls(`PATCH ${base}/deliverables/d-sup`)[0]![1])).toEqual({ status: 'accepted', year: null })

  click(`${prefix}-delete-${own}`)
  click(`${prefix}-delete-modal-submit`)
  await waitFor(() => expect(screen.queryByTestId(`${prefix}-${own}`)).not.toBeInTheDocument())
  expect(calls(`DELETE ${base}/deliverables/${own}`)).toHaveLength(1)
})

test('write errors are shown by their code, and a non-numeric year is not sent', async () => {
  let code = 'invalid_doi_or_url'
  const { calls, base } = setup('student', [{ ...BY_STUDENT }], { writeError: () => code })

  fireEvent.click(await screen.findByTestId('student-phd-deliverable-new'))
  change('student-phd-deliverable-create-title', 'Titre')
  change('student-phd-deliverable-create-year', '20x6')
  click('student-phd-deliverable-create-submit')
  expect(screen.getByTestId('student-phd-deliverable-create-year-error')).toHaveTextContent('entre 1990 et 2100')
  expect(calls(`POST ${base}/deliverables`)).toHaveLength(0)

  change('student-phd-deliverable-create-year', '2026')
  click('student-phd-deliverable-create-submit')
  expect(await screen.findByTestId('student-phd-deliverable-create-link-error')).toHaveTextContent('adresse http(s)')

  for (const [next, text] of [
    ['deliverable_limit', 'maximum 100'],
    ['phd_archived', 'archivé'],
    ['supervisor_inactive', 'n’est plus actif'],
  ] as const) {
    code = next
    click('student-phd-deliverable-create-submit')
    await waitFor(() => expect(screen.getByTestId('student-phd-deliverable-create-error')).toHaveTextContent(text))
  }

  code = 'not_author'
  click('student-phd-deliverable-delete-d-stu')
  click('student-phd-deliverable-delete-modal-submit')
  expect(await screen.findByTestId('student-phd-deliverable-delete-modal-error')).toHaveTextContent('Seule la partie')
})

test('only a DOI or an http(s) URL becomes a link', async () => {
  const unsafe = ['javascript:alert(1)', 'data:text/html,x', '//evil.test/a', '/app/logout', 'ftp://x.test', ' https://x.test']
  const { container } = setup('supervisor', [
    entry(),
    BY_STUDENT,
    ...unsafe.map((v, i) => entry({ id: `bad-${i}`, doi_or_url: v })),
  ])

  const doi = await screen.findByTestId('phd-deliverable-link-d-sup')
  expect(doi).toHaveAttribute('href', 'https://doi.org/10.1000/xyz%3C1%3E%23a%3Fb')
  expect(doi).toHaveAttribute('rel', 'noopener noreferrer')
  expect(screen.getByTestId('phd-deliverable-link-d-stu')).toHaveAttribute('href', 'HTTPS://example.org/a')
  unsafe.forEach((v, i) => {
    expect(screen.queryByTestId(`phd-deliverable-link-bad-${i}`)).not.toBeInTheDocument()
    expect(screen.getByTestId(`phd-deliverable-link-text-bad-${i}`).textContent).toBe(v)
    expect(phdDeliverableHref(v)).toBeNull()
  })
  checkIds(container)
})

test.each([
  ['a co-supervisor', 'supervisor', { record: { ...RECORD, role: 'cosupervisor' as const, supervisor_id: 'prof-9' } }],
  ['an archived record (professor)', 'supervisor', { record: { ...RECORD, state: 'archived' as const, read_only: true } }],
  ['impersonation (professor)', 'supervisor', { account: { ...PROF, impersonator_id: 'admin-1' } }],
  ['a read-only record (student)', 'student', { record: { ...RECORD, read_only: true } }],
  ['impersonation (student)', 'student', { account: { ...STUDENT, impersonator_id: 'admin-1' } }],
] as const)('%s only reads', async (_name, side, opts) => {
  const { container } = setup(side, [entry(), BY_STUDENT], opts)
  const prefix = side === 'student' ? 'student-phd-deliverable' : 'phd-deliverable'

  expect(await screen.findByTestId(`${prefix}-link-d-sup`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${prefix}-new`)).not.toBeInTheDocument()
  for (const id of ['d-sup', 'd-stu']) {
    expect(screen.queryByTestId(`${prefix}-edit-toggle-${id}`)).not.toBeInTheDocument()
    expect(screen.queryByTestId(`${prefix}-delete-${id}`)).not.toBeInTheDocument()
  }
  checkIds(container)
})

test.each([
  ['created', 'Nouvelle publication « Mon article » dans Thèse IA', 'منشور جديد «Mon article» في Thèse IA'],
  ['status_changed', 'Statut de la publication « Mon article » modifié dans Thèse IA', 'تغيّرت حالة المنشور «Mon article» في Thèse IA'],
])('phd.deliverable %s: fr and ar sentence, student and professor links', (event, fr, ar) => {
  const x = {
    id: 'n-1',
    kind: 'phd.deliverable',
    class_id: null,
    payload: { phd: 'phd-1', phd_title: 'Thèse IA', deliverable: 'd-1', deliverable_title: 'Mon article', kind: 'journal', status: 'draft', event },
    created_at: '2026-11-26T10:00:00Z',
    read_at: null,
  }
  const shown = shownOf(x, STUDENT)
  expect(translate('fr', shown.key, { phd: 'Thèse IA', item: shown.item })).toBe(fr)
  expect(translate('ar', shown.key, { phd: 'Thèse IA', item: shown.item })).toBe(ar)
  expect(shown.target).toEqual({ to: '/home/phd/$phdId', params: { phdId: 'phd-1' } })
  expect(shownOf(x, PROF).target).toEqual({ to: '/workspace/$orgId/phd/$phdId', params: { orgId: 'org-a', phdId: 'phd-1' } })
})
