import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { overviewFixture } from '../test/overview'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { SchoolClass } from '../workspace/classes-api'
import { hoursText, parseHours } from '../workspace/hours'
import type { ClassOverview, OverviewHours } from '../workspace/overview-api'

stubDesktopViewport()

// Teaching hours (H-T04): the allocation at creation and in the settings, the
// overview's breakdown, and its re-read on attendance.session.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'MPE8NWM6',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false }, absence_limit: null,
  allocated_cours_minutes: 1800, allocated_td_minutes: null, allocated_tp_minutes: 50,
}

const row = (over: Partial<OverviewHours> & Pick<OverviewHours, 'type'>): OverviewHours => ({
  allocated_minutes: null, done_minutes: 0, remaining_minutes: null, over_minutes: null, sessions: 0, to_verify: 0, to_verify_minutes: 0, cancelled: 0, ...over,
})

const BREAKDOWN: OverviewHours[] = [
  row({ type: 'cours', allocated_minutes: 1800, done_minutes: 450, remaining_minutes: 1350, over_minutes: 0, sessions: 5, to_verify: 2, to_verify_minutes: 180, cancelled: 1 }),
  row({ type: 'td', allocated_minutes: 600, done_minutes: 720, remaining_minutes: 0, over_minutes: 120, sessions: 6 }),
  row({ type: 'tp', done_minutes: 90, sessions: 1 }),
]

function backend({ cls = CLASS, hours = BREAKDOWN, overview = {} as Partial<ClassOverview>, account = PROF, refuse = '' } = {}) {
  const current = structuredClone(cls)
  const bodies: Record<string, unknown>[] = []
  const save = (init: RequestInit | undefined) => {
    const body = JSON.parse(String(init!.body)) as Partial<SchoolClass>
    bodies.push(body as Record<string, unknown>)
    if (refuse) return apiError(400, refuse)
    Object.assign(current, body)
    return json(200, { class: current })
  }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses': () => json(200, { courses: [{ id: 'algo', title: 'Algorithmique', description: '', language: 'fr', created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z' }], next: '' }),
      'GET /app/years': () => json(200, { years: [{ id: 'y1', label: '2025-2026', starts_on: '2025-09-01', ends_on: '2026-08-31', semesters: [{ id: 's1', year_id: 'y1', label: 'S1', starts_on: '2025-09-01', ends_on: '2026-01-31' }] }] }),
      'GET /app/classes': () => json(200, { classes: [], next: '' }),
      'POST /app/classes': save,
      'GET /app/classes/k': () => json(200, { class: current }),
      'PUT /app/classes/k': save,
      'GET /app/classes/k/overview': () => json(200, overviewFixture({ hours, ...overview })),
    },
  })
  return { ...api, bodies }
}

const text = (id: string) => screen.getByTestId(id).textContent!.replace(/[\u202f\u00a0]/g, ' ')
const type = (id: string, value: string) => fireEvent.change(screen.getByTestId(id), { target: { value } })

test('hours are read as whole minutes between 0 and 1000 h', () => {
  expect(['', ' ', '0', '30', '1,5', '1.25', '0,1', '1000'].map(parseHours)).toEqual([null, null, 0, 1800, 90, 75, 6, 60000])
  expect(['-1', '1,01', '0.001', '1000,5', '1001', 'abc', '1,', ',5', '1e3'].map(parseHours)).toEqual(Array(9).fill(undefined))
  expect([hoursText(null, 'fr'), hoursText(90, 'fr'), hoursText(90, 'ar'), hoursText(0, 'fr'), hoursText(50, 'fr')]).toEqual(['', '1,5', '1.5', '0', '0,8333'])
})

async function openCreate() {
  renderApp('/workspace/org-a')
  fireEvent.click(await screen.findByTestId('classes-new'))
  type('class-new-title', 'L3 Info')
  await screen.findByTestId('class-new-course-option-algo')
  type('class-new-course', 'algo')
  await screen.findByTestId('class-new-semester-option-s1')
  type('class-new-semester', 's1')
}

test('a new class takes optional hours; an invalid value is explained and nothing is sent', async () => {
  const api = backend()
  await openCreate()
  expect(text('class-new-hours-legend')).toBe('Heures prévues (facultatif)')
  expect(screen.getByTestId('class-new-allocated-cours-minutes')).not.toBeRequired()
  type('class-new-allocated-td-minutes', '1,01')
  fireEvent.click(screen.getByTestId('class-create-submit'))
  expect(text('class-new-allocated-td-minutes-error')).toBe('De 0 à 1000 heures, en minutes entières (par exemple 1,5).')
  expect(screen.getByTestId('class-new-allocated-td-minutes')).toHaveFocus()
  expect(api.bodies).toHaveLength(0)
  type('class-new-allocated-cours-minutes', '30')
  type('class-new-allocated-td-minutes', '1,5')
  expect(screen.queryByTestId('class-new-allocated-td-minutes-error')).not.toBeInTheDocument()
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(screen.getByTestId('class-create-submit'))
  await waitFor(() => expect(api.bodies).toHaveLength(1))
  expect(api.bodies[0]).toMatchObject({ allocated_cours_minutes: 1800, allocated_td_minutes: 90 })
  expect(api.bodies[0]).not.toHaveProperty('allocated_tp_minutes')
})

test("a refused allocation shows the server's error under its field", async () => {
  backend({ refuse: 'invalid_allocated_tp_minutes' })
  await openCreate()
  fireEvent.click(screen.getByTestId('class-create-submit'))
  expect(await screen.findByTestId('class-new-allocated-tp-minutes-error')).toHaveTextContent('De 0 à 1000 heures')
  expect(screen.queryByTestId('class-new-allocated-cours-minutes-error')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-create-error')).not.toBeInTheDocument()
})

test('the settings: stored hours, a cleared field removes the allocation, an untouched one keeps its minutes, the overview is read again', async () => {
  const api = backend()
  const { app } = renderApp('/workspace/org-a/classes/k?tab=settings')
  const cours = await screen.findByTestId('class-allocated-cours-minutes')
  expect(cours).toHaveValue('30')
  expect(screen.getByTestId('class-allocated-td-minutes')).toHaveValue('')
  expect(screen.getByTestId('class-allocated-tp-minutes')).toHaveValue('0,8333')
  await waitFor(() => expect(app.queryClient.getQueryData(['classes', 'overview', 'k'])).toBeDefined())
  const reads = api.calls('GET /app/classes/k/overview').length

  // Text that is not an allocation can be "saved" only to be explained.
  type('class-allocated-td-minutes', 'abc')
  fireEvent.click(screen.getByTestId('class-save'))
  expect(screen.getByTestId('class-allocated-td-minutes-error')).toBeInTheDocument()
  expect(api.bodies).toHaveLength(0)
  fireEvent.click(screen.getByTestId('class-reset'))
  expect(screen.getByTestId('class-allocated-td-minutes')).toHaveValue('')
  expect(screen.queryByTestId('class-allocated-td-minutes-error')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-save')).toBeDisabled()

  type('class-allocated-cours-minutes', '')
  type('class-allocated-td-minutes', '12.5')
  fireEvent.click(screen.getByTestId('class-save'))
  await waitFor(() => expect(api.bodies).toHaveLength(1))
  expect(api.bodies[0]).toMatchObject({ allocated_cours_minutes: null, allocated_td_minutes: 750, allocated_tp_minutes: 50 })
  await waitFor(() => expect(screen.getByTestId('class-allocated-td-minutes')).toHaveValue('12,5'))
  await waitFor(() => expect(api.calls('GET /app/classes/k/overview')).toHaveLength(reads + 1))
})

test('the settings of an archived class take no hours', async () => {
  backend({ cls: { ...CLASS, archived_at: '2026-11-01T00:00:00Z' } })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-allocated-cours-minutes')).toBeDisabled()
  expect(screen.getByTestId('class-allocated-td-minutes')).toBeDisabled()
  expect(screen.getByTestId('class-allocated-tp-minutes')).toBeDisabled()
})

test('the overview breaks the hours down per type: remaining or over, counts, and where to confirm', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('overview-hours')
  expect(text('overview-hours-cours-name')).toBe('Cours')
  expect(text('overview-hours-cours-allocated-value')).toBe('30 h')
  expect(text('overview-hours-cours-done-value')).toBe('7 h 30 min')
  expect(text('overview-hours-cours-remaining-value')).toBe('22 h 30 min')
  expect(screen.getByTestId('overview-hours-cours-bar')).toHaveAttribute('aria-valuenow', '25')
  expect(text('overview-hours-cours-sessions')).toBe('5 séances comptées')
  expect(text('overview-hours-cours-to-verify')).toBe('2 séances à confirmer (3 h)')
  expect(screen.getByTestId('overview-hours-cours-to-verify')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=attendance')
  expect(text('overview-hours-cours-cancelled')).toBe('1 séance annulée')
  expect(screen.queryByTestId('overview-hours-cours-over-badge')).not.toBeInTheDocument()
  // Over: said in words with an icon, not by the colour alone.
  expect(text('overview-hours-td-over-badge')).toBe('Dépassement de 2 h')
  expect(screen.getByTestId('overview-hours-td-over-badge-icon')).toBeInTheDocument()
  expect(text('overview-hours-td-over-label')).toBe('Dépassement')
  expect(text('overview-hours-td-over-value')).toBe('2 h')
  expect(screen.queryByTestId('overview-hours-td-remaining')).not.toBeInTheDocument()
  expect(screen.getByTestId('overview-hours-td-bar')).toHaveAttribute('aria-valuetext', expect.stringContaining('dépassement'))
  expect(screen.queryByTestId('overview-hours-td-to-verify')).not.toBeInTheDocument()
  expect(screen.queryByTestId('overview-hours-td-cancelled')).not.toBeInTheDocument()
  // A type without an allocation, next to others that have one.
  expect(text('overview-hours-tp-unallocated')).toBe('Aucune heure prévue')
  expect(text('overview-hours-tp-done-value')).toBe('1 h 30 min')
  expect(screen.queryByTestId('overview-hours-tp-bar')).not.toBeInTheDocument()
  expect(screen.queryByTestId('overview-hours-tp-allocated')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('without any allocation: the time done and the sessions to confirm only, for the listed types', async () => {
  backend({ hours: [row({ type: 'cours', done_minutes: 45, sessions: 1, to_verify: 1, to_verify_minutes: 60, cancelled: 1 }), row({ type: 'td', done_minutes: 60, sessions: 1 })] })
  const { container } = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('overview-hours')
  expect(text('overview-hours-cours-line')).toBe('CoursRéalisé45 min')
  expect(text('overview-hours-cours-to-verify')).toBe('1 séance à confirmer (1 h)')
  expect(screen.getByTestId('overview-hours-cours-to-verify')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=attendance')
  expect(screen.queryByTestId('overview-hours-td-to-verify')).not.toBeInTheDocument()
  expect(screen.queryByTestId('overview-hours-tp')).not.toBeInTheDocument()
  for (const part of ['allocated', 'remaining', 'bar', 'counts', 'sessions', 'cancelled']) expect(screen.queryByTestId(`overview-hours-cours-${part}`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('a read-only class names the sessions to confirm without a link', async () => {
  backend({ overview: { read_only: 'org_archived' } })
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hours-cours-to-verify')).not.toHaveAttribute('href')
})

test('in Arabic the hours are drawn right to left', async () => {
  backend({ account: { ...PROF, locale: 'ar', prefs_saved: true } })
  const { container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hours-head-title')).toHaveTextContent('ساعات التدريس')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(text('overview-hours-td-over-badge')).toContain('تجاوز')
  expect(text('overview-hours-cours-to-verify')).toContain('تنتظر')
  expect(container.textContent).not.toMatch(/NaN|undefined/)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a burst of attendance.session events reads the overview once, with only the overview opened', async () => {
  const api = backend()
  const r = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('overview-hours')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await act(() => new Promise((done) => setTimeout(done, 400)))
  const reads = api.calls('GET /app/classes/k/overview').length
  for (const seq of [1, 2, 3]) {
    act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k', seq, data: { session: `s${seq}`, status: 'closed' } }))
    await act(() => new Promise((done) => setTimeout(done, 50)))
  }
  await waitFor(() => expect(api.calls('GET /app/classes/k/overview')).toHaveLength(reads + 1))
  await act(() => new Promise((done) => setTimeout(done, 500)))
  expect(api.calls('GET /app/classes/k/overview')).toHaveLength(reads + 1)
})
