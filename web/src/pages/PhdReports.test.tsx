import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { FakeXhr, installFakeXhr, uploadsSent } from '../test/fakeXhr'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { PhdRecord, PhdReport } from '../workspace/phd-api'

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

function report(over: Partial<PhdReport> = {}): PhdReport {
  return {
    id: 'rep-1',
    phd_id: 'phd-1',
    year_label: '2025-2026',
    summary_md: 'Première année.',
    state: 'submitted',
    reviewer_note_md: '',
    reviewed_at: null,
    reviewed_by: null,
    reviewer_name: '',
    files: [{ id: 'f-old', name: 'rapport.pdf', mime: 'application/pdf', size: 2048 }],
    created_at: '2026-11-20T10:00:00Z',
    updated_at: '2026-11-20T10:00:00Z',
    ...over,
  }
}

const REVIEWED = report({
  id: 'rep-0',
  year_label: '2024-2025',
  state: 'reviewed',
  reviewer_note_md: 'Bon travail.',
  reviewed_at: '2026-11-21T10:00:00Z',
  reviewed_by: PROF.id,
  reviewer_name: 'Nadia Prof',
  files: [],
})

const change = (testId: string, value: string) => fireEvent.change(screen.getByTestId(testId), { target: { value } })
const click = (testId: string) => fireEvent.click(screen.getByTestId(testId))
const body = (init: RequestInit | undefined) => JSON.parse(String(init!.body)) as Record<string, unknown>

const checkIds = (container: HTMLElement) => {
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
}

function studentApi(
  reports: PhdReport[],
  opts: { record?: PhdRecord; account?: Account; postError?: () => string; patchError?: () => string; fileError?: () => string } = {},
) {
  let seq = 0
  return fakeApi({
    account: opts.account ?? STUDENT,
    routes: {
      'GET /app/me/phd/phd-1': () => json(200, { phd: opts.record ?? RECORD }),
      'GET /app/me/phd/phd-1/stages': () => json(200, { stages: [] }),
      'GET /app/me/phd/phd-1/comments': () => json(200, { comments: [], next: '' }),
      'GET /app/me/phd/phd-1/reports': () => json(200, { reports }),
      'POST /app/files': (init) => {
        const code = opts.fileError?.()
        if (code) return apiError(400, code)
        const b = body(init) as { purpose: string; name: string; size: number }
        const id = `f-${++seq}`
        return json(201, {
          file: { id, purpose: b.purpose, name: b.name, mime: 'application/pdf', size: b.size, url: '', created_at: '' },
          upload: { method: 'PUT', url: `https://bucket.example/${id}`, headers: {}, expires_at: '' },
        })
      },
      'POST /app/me/phd/phd-1/reports': (init) => {
        const code = opts.postError?.()
        if (code) return apiError(code.startsWith('invalid') ? 400 : 409, code)
        const b = body(init) as { year_label: string; summary_md: string; file_ids: string[] }
        const created = report({
          id: 'rep-2',
          year_label: b.year_label,
          summary_md: b.summary_md,
          files: b.file_ids.map((id) => ({ id, name: 'nouveau.pdf', mime: 'application/pdf', size: 2048 })),
        })
        reports.unshift(created)
        return json(201, { report: created })
      },
      'PATCH /app/me/phd/phd-1/reports/rep-1': (init) => {
        const code = opts.patchError?.()
        if (code) {
          reports[0] = { ...REVIEWED, id: 'rep-1' }
          return apiError(409, code)
        }
        reports[0] = { ...reports[0]!, ...(body(init) as { summary_md?: string }) }
        return json(200, { report: reports[0] })
      },
    },
  })
}

function profApi(reports: PhdReport[], record: PhdRecord = RECORD, reviewError?: () => string) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/phd/phd-1': () => json(200, { phd: record }),
      'GET /app/phd/phd-1/stages': () => json(200, { stages: [] }),
      'GET /app/phd/phd-1/comments': () => json(200, { comments: [], next: '' }),
      'GET /app/phd/professors': () => json(200, { professors: [] }),
      'GET /app/phd/phd-1/reports': () => json(200, { reports }),
      'PUT /app/phd/phd-1/reports/rep-1/review': (init) => {
        const code = reviewError?.()
        if (code) return apiError(code === 'invalid_note' ? 400 : 409, code)
        const note = String(body(init).reviewer_note_md)
        reports[0] = { ...REVIEWED, id: 'rep-1', year_label: '2025-2026', reviewer_note_md: note }
        return json(200, { report: reports[0] })
      },
    },
  })
}

test('student: uploads a file and submits a yearly report', async () => {
  installFakeXhr()
  const { calls } = studentApi([])
  const { container } = renderApp('/home/phd/phd-1')

  expect(await screen.findByTestId('student-phd-reports-empty')).toBeInTheDocument()
  click('student-phd-report-new')
  expect(screen.getByTestId('student-phd-report-create-submit')).toBeDisabled()

  const file = new File([new Uint8Array(2048)], 'nouveau.pdf', { type: 'application/pdf' })
  fireEvent.change(screen.getByTestId('student-phd-report-create-file-input'), { target: { files: [file] } })
  await uploadsSent(1)
  expect(body(calls('POST /app/files')[0]![1])).toEqual({ purpose: 'phd_report', name: 'nouveau.pdf', size: 2048 })
  act(() => FakeXhr.instances[0]!.progress(1024, 2048))
  expect(await screen.findByTestId('student-phd-report-create-upload-progress')).toHaveTextContent('50 %')
  act(() => FakeXhr.instances[0]!.respond(200))
  expect(await screen.findByTestId('student-phd-report-create-staged-file-f-1')).toHaveTextContent('nouveau.pdf')

  change('student-phd-report-create-year', '2025-2026')
  change('student-phd-report-create-summary', 'Avancement de la première année.')
  checkIds(container)
  click('student-phd-report-create-submit')

  expect(await screen.findByTestId('student-phd-report-year-rep-2')).toHaveTextContent('2025-2026')
  expect(body(calls('POST /app/me/phd/phd-1/reports')[0]![1])).toEqual({
    year_label: '2025-2026',
    summary_md: 'Avancement de la première année.',
    file_ids: ['f-1'],
  })
  expect(screen.getByTestId('student-phd-report-file-link-rep-2-f-1')).toHaveAttribute(
    'href',
    '/app/me/phd/phd-1/reports/files/f-1/download',
  )
  expect(screen.queryByTestId('student-phd-report-create-form')).not.toBeInTheDocument()
  checkIds(container)
})

test('student: submission and upload errors are shown by their code', async () => {
  let postCode = 'report_exists'
  studentApi([], { postError: () => postCode, fileError: () => 'type_not_allowed' })
  const { container } = renderApp('/home/phd/phd-1')

  fireEvent.click(await screen.findByTestId('student-phd-report-new'))
  change('student-phd-report-create-year', '2025-2026')
  change('student-phd-report-create-summary', 'Texte')

  fireEvent.change(screen.getByTestId('student-phd-report-create-file-input'), {
    target: { files: [new File(['x'], 'image.png')] },
  })
  expect(await screen.findByTestId('student-phd-report-create-upload-error')).toHaveTextContent('Type de fichier non autorisé.')

  click('student-phd-report-create-submit')
  expect(await screen.findByTestId('student-phd-report-create-year-error')).toHaveTextContent('Un rapport existe déjà')

  postCode = 'invalid_year_label'
  click('student-phd-report-create-submit')
  await waitFor(() =>
    expect(screen.getByTestId('student-phd-report-create-year-error')).toHaveTextContent('année universitaire valide'),
  )

  for (const [code, text] of [
    ['upload_missing', 'n\'est pas arrivé'],
    ['report_limit', 'maximum 20 rapports'],
    ['phd_archived', 'archivé'],
    ['supervisor_inactive', 'n’est plus actif'],
  ] as const) {
    postCode = code
    click('student-phd-report-create-submit')
    await waitFor(() => expect(screen.getByTestId('student-phd-report-create-error')).toHaveTextContent(text))
  }
  checkIds(container)
})

test('student: revises a submitted report, sending only what changed; a reviewed one is final', async () => {
  const { calls } = studentApi([report(), REVIEWED])
  const { container } = renderApp('/home/phd/phd-1')

  expect(await screen.findByTestId('student-phd-report-reviewer-rep-0')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-phd-report-note-rep-0')).toHaveTextContent('Bon travail.')
  expect(screen.queryByTestId('student-phd-report-edit-toggle-rep-0')).not.toBeInTheDocument()

  click('student-phd-report-edit-toggle-rep-1')
  expect(screen.getByTestId('student-phd-report-edit-rep-1-staged-file-f-old')).toBeInTheDocument()
  change('student-phd-report-edit-rep-1-summary', 'Version corrigée.')
  checkIds(container)
  click('student-phd-report-edit-rep-1-submit')

  expect(await screen.findByTestId('student-phd-report-summary-rep-1')).toHaveTextContent('Version corrigée.')
  expect(body(calls('PATCH /app/me/phd/phd-1/reports/rep-1')[0]![1])).toEqual({ summary_md: 'Version corrigée.' })

  click('student-phd-report-edit-toggle-rep-1')
  click('student-phd-report-edit-rep-1-staged-remove-f-old')
  click('student-phd-report-edit-rep-1-submit')
  await waitFor(() => expect(calls('PATCH /app/me/phd/phd-1/reports/rep-1')).toHaveLength(2))
  expect(body(calls('PATCH /app/me/phd/phd-1/reports/rep-1')[1]![1])).toEqual({ file_ids: [] })
})

test('student: a report reviewed meanwhile shows the refusal and the review', async () => {
  studentApi([report()], { patchError: () => 'report_reviewed' })
  renderApp('/home/phd/phd-1')

  fireEvent.click(await screen.findByTestId('student-phd-report-edit-toggle-rep-1'))
  change('student-phd-report-edit-rep-1-summary', 'Trop tard.')
  click('student-phd-report-edit-rep-1-submit')

  expect(await screen.findByTestId('student-phd-report-edit-rep-1-error')).toHaveTextContent('a été évalué')
  expect(await screen.findByTestId('student-phd-report-note-rep-1')).toHaveTextContent('Bon travail.')
  click('student-phd-report-edit-rep-1-cancel')
  expect(screen.queryByTestId('student-phd-report-edit-toggle-rep-1')).not.toBeInTheDocument()
})

test.each([
  ['a read-only record', { record: { ...RECORD, state: 'archived' as const, read_only: true } }],
  ['impersonation', { account: { ...STUDENT, impersonator_id: 'admin-1' } }],
])('student: %s shows no write controls but keeps downloads', async (_name, opts) => {
  studentApi([report()], opts)
  const { container } = renderApp('/home/phd/phd-1')

  expect(await screen.findByTestId('student-phd-report-file-link-rep-1-f-old')).toBeInTheDocument()
  expect(screen.queryByTestId('student-phd-report-new')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-phd-report-edit-toggle-rep-1')).not.toBeInTheDocument()
  checkIds(container)
})

test('professor: the supervisor downloads, reviews and then updates the note', async () => {
  const { calls } = profApi([report()])
  const { container } = renderApp('/workspace/org-a/phd/phd-1')

  expect(await screen.findByTestId('phd-report-file-link-rep-1-f-old')).toHaveAttribute(
    'href',
    '/app/phd/phd-1/reports/files/f-old/download',
  )
  change('phd-report-review-rep-1-note', 'Continuez ainsi.')
  checkIds(container)
  click('phd-report-review-rep-1-submit')

  expect(await screen.findByTestId('phd-report-note-rep-1')).toHaveTextContent('Continuez ainsi.')
  expect(body(calls('PUT /app/phd/phd-1/reports/rep-1/review')[0]![1])).toEqual({ reviewer_note_md: 'Continuez ainsi.' })
  expect(screen.queryByTestId('phd-report-review-rep-1-form')).not.toBeInTheDocument()

  click('phd-report-note-edit-rep-1')
  expect(screen.getByTestId('phd-report-review-rep-1-note')).toHaveValue('Continuez ainsi.')
  change('phd-report-review-rep-1-note', 'Note revue.')
  click('phd-report-review-rep-1-submit')
  await waitFor(() => expect(screen.getByTestId('phd-report-note-rep-1')).toHaveTextContent('Note revue.'))
  checkIds(container)
})

test('professor: review errors are shown by their code', async () => {
  let code = 'invalid_note'
  profApi([report()], RECORD, () => code)
  renderApp('/workspace/org-a/phd/phd-1')

  fireEvent.click(await screen.findByTestId('phd-report-review-rep-1-submit'))
  expect(await screen.findByTestId('phd-report-review-rep-1-note-error')).toHaveTextContent('dépassent 10 000')

  code = 'org_archived'
  click('phd-report-review-rep-1-submit')
  expect(await screen.findByTestId('phd-report-review-rep-1-error')).toHaveTextContent('établissement est archivé')
})

test.each([
  ['a co-supervisor', { ...RECORD, role: 'cosupervisor' as const, supervisor_id: 'prof-9' }],
  ['an archived record', { ...RECORD, state: 'archived' as const, read_only: true }],
])('professor: %s reads and downloads only', async (_name, record) => {
  profApi([report(), REVIEWED], record)
  const { container } = renderApp('/workspace/org-a/phd/phd-1')

  expect(await screen.findByTestId('phd-report-file-link-rep-1-f-old')).toBeInTheDocument()
  expect(screen.getByTestId('phd-report-note-rep-0')).toHaveTextContent('Bon travail.')
  expect(screen.queryByTestId('phd-report-review-rep-1-form')).not.toBeInTheDocument()
  expect(screen.queryByTestId('phd-report-note-edit-rep-0')).not.toBeInTheDocument()
  checkIds(container)
})
