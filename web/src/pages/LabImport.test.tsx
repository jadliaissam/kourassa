import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { LabSummary } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Lab import between classes (M4-T08): the TP tab's dialog.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (id: string, title: string, archived: string | null = null) => ({
  id, title, course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const lab = (id: string, title: string, kind: LabSummary['kind'], state: LabSummary['state'], exercises: number): LabSummary => ({
  id, kind, title, state, session_id: kind === 'live' ? 'x' : null, session_status: kind === 'live' ? 'closed' : null, session_at: null, opens_at: null, closes_at: null, exercises, updated_at: '',
})
const SESSION = {
  id: 's9', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2026-12-01T09:00:00Z', opened_at: null, ends_at: '2026-12-01T11:00:00Z',
  late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0,
}
const SOURCE = [lab('a', 'TP Index', 'normal', 'closed', 2), lab('b', 'TP Live', 'live', 'closed', 1)]

function backend(answer: () => Response | Promise<Response>, { me = PROF, sessions: initial = [SESSION, { ...SESSION, id: 's0', status: 'closed' }, { ...SESSION, id: 'sx', status: 'cancelled' }] } = {}) {
  let mine: LabSummary[] = []
  let sessions = initial
  const api = fakeApi({
    account: me,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls('k', 'L3 Info') }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions }),
      // The classes list pages: the dialog reads them all.
      'GET /app/classes': (_init, url) =>
        url.searchParams.get('cursor')
          ? json(200, { classes: [cls('old', 'L2 2024', '2025-07-01T00:00:00Z')], next: '' })
          : json(200, { classes: [cls('k', 'L3 Info'), cls('src', 'L3 BD')], next: 'p2' }),
      'GET /app/classes/k/labs': () => json(200, { labs: mine }),
      'GET /app/classes/src/labs': () => json(200, { labs: SOURCE }),
      'GET /app/classes/old/labs': () => json(200, { labs: [] }),
      'POST /app/classes/k/labs/import': async () => {
        const r = await answer()
        if (r.ok) mine = [lab('n2', 'TP Live', 'live', 'draft', 1), lab('n1', 'TP Index', 'normal', 'draft', 2)]
        return r
      },
    },
  })
  return { ...api, closeSessions: () => (sessions = sessions.map((s) => ({ ...s, status: 'closed' }))) }
}

const ok = () => json(201, { labs: [], copied: { labs: 2, exercises: 3, files: 2 } })

test('labs of another class are imported: every class offered, a live lab given a session, the list read again', async () => {
  const { calls } = backend(ok)
  const { container } = renderApp('/workspace/org-a/classes/k?tab=labs')
  expect(await screen.findByTestId('labs-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('labs-import-open'))
  const select = await screen.findByTestId('labs-import-source')
  expect(calls('GET /app/classes').length).toBeGreaterThanOrEqual(2)
  expect(screen.queryByTestId('labs-import-source-option-k')).not.toBeInTheDocument()
  expect(screen.getByTestId('labs-import-source-option-old')).toHaveTextContent('L2 2024 · BD · S1')
  expect(screen.getByTestId('labs-import-submit')).toBeDisabled()
  fireEvent.change(select, { target: { value: 'src' } })
  expect(await screen.findByTestId('labs-import-l-a-hint')).toHaveTextContent('À rendre · Clos · 2 exercices')
  fireEvent.click(screen.getByTestId('labs-import-l-a'))
  expect(screen.getByTestId('labs-import-submit')).toBeEnabled()
  // A live lab ticked: held back until it has a session of this class (planned or open only).
  fireEvent.click(screen.getByTestId('labs-import-l-b'))
  expect(screen.getByTestId('labs-import-submit')).toBeDisabled()
  expect(screen.getByTestId('labs-import-needs-session')).toBeInTheDocument()
  const session = screen.getByTestId('labs-import-l-b-session') as HTMLSelectElement
  await waitFor(() => expect(Array.from(session.options).map((o) => o.value)).toEqual(['', 's9']))
  fireEvent.change(session, { target: { value: 's9' } })
  expect(screen.getByTestId('labs-import-submit')).toBeEnabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('labs-import-submit'))
  expect(await screen.findByText('2 TP importés en brouillon.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/labs/import')[0]![1]!.body))).toEqual({
    source_class_id: 'src', labs: [{ id: 'a', session_id: null }, { id: 'b', session_id: 's9' }],
  })
  expect(await screen.findByTestId('labs-l-n2')).toHaveTextContent('TP Live')
  await waitFor(() => expect(screen.queryByTestId('labs-import-source')).not.toBeInTheDocument())
})

test('without a session to attach to, a live lab cannot be imported; another class clears the ticks', async () => {
  const { calls } = backend(ok, { sessions: [] })
  renderApp('/workspace/org-a/classes/k?tab=labs')
  fireEvent.click(await screen.findByTestId('labs-import-open'))
  fireEvent.change(await screen.findByTestId('labs-import-source'), { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('labs-import-l-b'))
  expect(screen.getByTestId('labs-import-l-b-session')).toHaveTextContent('Aucune séance prévue')
  expect(screen.getByTestId('labs-import-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('labs-import-source'), { target: { value: 'old' } })
  expect(await screen.findByTestId('labs-import-empty')).toHaveTextContent('Cette classe n’a pas de TP.')
  expect(screen.getByTestId('labs-import-submit')).toBeDisabled()
  expect(calls('POST /app/classes/k/labs/import')).toHaveLength(0)
})

test('the import cannot be closed while it runs, and a refusal is shown in the dialog', async () => {
  let answer: (r: Response) => void = () => {}
  const { calls } = backend(() => new Promise<Response>((resolve) => (answer = resolve)))
  renderApp('/workspace/org-a/classes/k?tab=labs')
  fireEvent.click(await screen.findByTestId('labs-import-open'))
  fireEvent.change(await screen.findByTestId('labs-import-source'), { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('labs-import-l-a'))
  fireEvent.click(screen.getByTestId('labs-import-submit'))
  await waitFor(() => expect(screen.getByTestId('labs-import-cancel')).toBeDisabled())
  expect(screen.getByTestId('labs-import-close')).toBeDisabled()
  const reads = calls('GET /app/classes/src/labs').length
  answer(apiError(409, 'file_gone'))
  expect(await screen.findByTestId('labs-import-error')).toHaveTextContent('rien n’a été importé')
  await waitFor(() => expect(calls('GET /app/classes/src/labs').length).toBeGreaterThan(reads))
  expect(screen.getByTestId('labs-import-cancel')).toBeEnabled()
  expectNoDuplicateTestIds(document.body)
})

test('no import during an impersonation', async () => {
  backend(ok, { me: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp('/workspace/org-a/classes/k?tab=labs')
  expect(await screen.findByTestId('labs-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('labs-import-open')).not.toBeInTheDocument()
})

test('a session closed meanwhile: refused, then asked for again', async () => {
  const b = backend(() => apiError(409, 'session_closed'))
  renderApp('/workspace/org-a/classes/k?tab=labs')
  fireEvent.click(await screen.findByTestId('labs-import-open'))
  fireEvent.change(await screen.findByTestId('labs-import-source'), { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('labs-import-l-b'))
  const session = screen.getByTestId('labs-import-l-b-session') as HTMLSelectElement
  await waitFor(() => expect(Array.from(session.options).map((o) => o.value)).toEqual(['', 's9']))
  fireEvent.change(session, { target: { value: 's9' } })
  b.closeSessions()
  fireEvent.click(screen.getByTestId('labs-import-submit'))
  expect(await screen.findByTestId('labs-import-error')).toHaveTextContent('n’est plus prévue ou ouverte')
  await waitFor(() => expect(screen.getByTestId('labs-import-submit')).toBeDisabled())
  expect(screen.getByTestId('labs-import-needs-session')).toBeInTheDocument()
  expect((screen.getByTestId('labs-import-l-b-session') as HTMLSelectElement).value).toBe('')
  expect(b.calls('POST /app/classes/k/labs/import')).toHaveLength(1)
})

test('the import keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('labs.import.'))
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr).length).toBeGreaterThan(10)
})
