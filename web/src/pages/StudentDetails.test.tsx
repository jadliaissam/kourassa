import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MemberDetails, MemberGrades } from '../workspace/member-details-api'

// The professor's page for one student (M1-T20).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const D: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Amina Benali', email: 'amina@etu.test', status: 'active', joined_at: '2026-01-10T10:00:00Z',
    institutional_id: 'R130045', institutional_id_confirmed: true, institutional_email: 'amina@uni.test', roster_matched: true,
    groups: [{ id: 'td1', kind: 'td', name: 'TD1' }],
  },
  attendance: {
    rate: 0.5,
    groups: [{ group_id: 'td1', group_name: 'TD1', group_kind: 'td', rate: 0.5 }, { group_id: 'tp1', group_name: 'TD1', group_kind: 'tp', rate: 0 }],
    records: [
      { session_id: 's2', opened_at: '2026-01-16T09:00:00Z', session_status: 'closed', group_name: '', group_kind: '', status: 'excused', source: 'manual', checked_in_at: null, correction_reason: 'Certificat' },
      { session_id: 's1', opened_at: '2026-01-15T09:00:00Z', session_status: 'closed', group_name: 'TD1', group_kind: 'td', status: 'present', source: 'qr', checked_in_at: '2026-01-15T09:02:00Z', correction_reason: null },
    ],
  },
  participation: { plus: 2, minus: 1, net: 1 },
  note: null,
}

// The student's line of the gradebook and their attempts (M3-T17).
const G: MemberGrades = {
  listed: true,
  rules: { scale: 20, pass_mark: 10 },
  categories: [{ id: 'cc', name: 'Contrôle continu', weight: 40, average: 18 }, { id: 'ex', name: 'Examen', weight: 60, average: 15 }],
  columns: [
    { id: 'q1', kind: 'quiz', title: 'Quiz 1', category_id: 'cc', replaces_id: null, max_points: 10, published_at: '2026-01-20T10:00:00Z',
      cell: { status: 'graded', value: 18, overridden: true, raw: 16, reason: 'erreur de barème' } },
    { id: 'q2', kind: 'quiz', title: 'Quiz 2', category_id: 'cc', replaces_id: null, max_points: 10, published_at: null, cell: { status: 'pending', value: null } },
    { id: 'e1', kind: 'manual', title: 'Examen écrit', category_id: 'ex', replaces_id: null, max_points: 40, published_at: null, cell: { status: 'graded', value: 6.25, points: 12.5, counts: 15 } },
    { id: 'r1', kind: 'manual', title: 'Rattrapage', category_id: 'ex', replaces_id: 'e1', max_points: 20, published_at: null, cell: { status: 'graded', value: 15, points: 15 } },
    { id: 'm2', kind: 'manual', title: 'Oral', category_id: null, replaces_id: null, max_points: 20, published_at: null, cell: { status: 'missing', value: 0 } },
  ],
  final: 16.2,
  final_rounded: 16,
  passed: true,
  quizzes: [
    {
      quiz_id: 'q1', title: 'Quiz 1',
      attempts: [
        { id: 'a1', attempt_no: 1, state: 'scored', started_at: '2026-01-18T09:00:00Z', submitted_at: '2026-01-18T09:20:00Z', score: 6, total: 10,
          devices: [{ at: '2026-01-18T09:00:00Z', device: 1 }, { at: '2026-01-18T09:05:00Z', device: 2 }, { at: '2026-01-18T09:10:00Z', device: 1 }], device_switch: true },
        { id: 'a2', attempt_no: 2, state: 'scored', started_at: '2026-01-19T09:00:00Z', submitted_at: '2026-01-19T09:10:00Z', score: 8.5, total: 10,
          devices: [{ at: '2026-01-19T09:00:00Z', device: 2 }], device_switch: false },
      ],
    },
    { quiz_id: 'q2', title: 'Quiz 2', attempts: [{ id: 'a3', attempt_no: 1, state: 'in_progress', started_at: '2026-01-21T09:00:00Z', submitted_at: null, score: null, total: 8, devices: [], device_switch: false }] },
  ],
}

test('grades and attempts: the gradebook line with drafts, the attempts with their times, scores and device log', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, D),
      'GET /app/classes/k/members/m1/grades': () => json(200, G),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-grades-final-value')).toHaveTextContent('16 / 20')
  expect(screen.getByTestId('student-details-grades-title')).toHaveTextContent('Notes et tentatives')
  expect(screen.getByTestId('student-details-grades-average-cc-value')).toHaveTextContent('18')
  expect(screen.getByTestId('student-details-grades-average-ex-label')).toHaveTextContent('Examen')
  // Each column: its category, the cell on 20, published or draft; the override with its reason.
  expect(screen.getByTestId('student-details-grade-q1-value')).toHaveTextContent('18 / 20')
  expect(screen.getByTestId('student-details-grade-q1-category')).toHaveTextContent('Contrôle continu')
  expect(screen.getByTestId('student-details-grade-q1-override')).toHaveTextContent('Dérogation : erreur de barème')
  expect(screen.getByTestId('student-details-grade-q1-published')).toHaveTextContent('Publiée')
  expect(screen.getByTestId('student-details-grade-q2-status')).toHaveTextContent('En attente')
  expect(screen.getByTestId('student-details-grade-q2-published')).toHaveTextContent('Brouillon')
  // Under the pass mark by itself, not with the rattrapage that counts.
  expect(screen.getByTestId('student-details-grade-e1-value')).toHaveTextContent('6,25 / 20')
  expect(screen.getByTestId('student-details-grade-e1-value')).not.toHaveClass('text-danger-fg')
  expect(screen.getByTestId('student-details-grade-e1-counts')).toHaveTextContent('Avec le rattrapage, compte 15 / 20')
  expect(screen.getByTestId('student-details-grade-r1-category')).toHaveTextContent('Rattrapage')
  expect(screen.getByTestId('student-details-grade-m2-status')).toHaveTextContent('Absent · compte 0')
  expect(screen.getByTestId('student-details-grade-m2-category')).toHaveTextContent('Hors catégorie (ne compte pas)')
  // The attempts: number, state, times, the score in points, the device log and its switch.
  expect(screen.getByTestId('student-details-quiz-q1-title')).toHaveTextContent('Quiz 1')
  expect(screen.getByTestId('student-details-attempt-a1-no')).toHaveTextContent('Tentative 1')
  expect(screen.getByTestId('student-details-attempt-a1-score')).toHaveTextContent('6 / 10 pts')
  expect(screen.getByTestId('student-details-attempt-a1-state')).toHaveTextContent('Notée')
  expect(screen.getByTestId('student-details-attempt-a1-times')).toHaveTextContent(/Commencée le .*18 janv.* · remise le .*18 janv/)
  expect(screen.getByTestId('student-details-attempt-a1-switch')).toHaveTextContent('Changement d’appareil')
  expect([...screen.getByTestId('student-details-attempt-a1-devices').children].map((li) => li.textContent!.split(' · ')[0])).toEqual(['Appareil 1', 'Appareil 2', 'Appareil 1'])
  expect(screen.getByTestId('student-details-attempt-a2-score')).toHaveTextContent('8,5 / 10 pts')
  expect(screen.queryByTestId('student-details-attempt-a2-switch')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-details-attempt-a3-state')).toHaveTextContent('En cours')
  expect(screen.queryByTestId('student-details-attempt-a3-score')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-details-attempt-a3-devices')).not.toBeInTheDocument()
  // Read-only: no control in the section.
  expect(screen.getByTestId('student-details-grades').querySelector('button, input, select, textarea, a')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('grades and attempts: a member the gradebook does not list keeps their attempts; a failed final is marked; nothing yet', async () => {
  let grades: MemberGrades = { ...G, listed: false, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [G.quizzes[0]!] }
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, { ...D, member: { ...D.member, status: 'removed' } }),
      'GET /app/classes/k/members/m1/grades': () => json(200, grades),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
    },
  })
  const first = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-grades-unlisted')).toHaveTextContent('ne figure pas dans le carnet de notes')
  expect(screen.queryByTestId('student-details-grades-columns')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-details-attempt-a1-score')).toBeInTheDocument()
  expectEveryElementHasTestId(first.container)
  first.unmount()

  grades = { ...G, final: 8, final_rounded: 8, passed: false, quizzes: [] }
  const second = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-grades-final-value')).toHaveClass('text-danger-fg')
  expect(screen.getByTestId('student-details-attempts-empty')).toHaveTextContent('Aucune tentative.')
  second.unmount()

  grades = { ...G, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [] }
  const third = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-grades-empty')).toHaveTextContent('Le carnet de notes n’a pas encore de colonne.')
  expectEveryElementHasTestId(third.container)
})

test('identity, attendance with rates, participation and the private note', async () => {
  const notes: unknown[] = []
  const marks: unknown[] = []
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, D),
      'PUT /app/classes/k/members/m1/note': (init) => {
        const b = JSON.parse(String(init?.body)) as { body: string }
        notes.push(b)
        return json(200, { note: { body: b.body.trim(), updated_at: '2026-01-17T10:00:00Z' } })
      },
      'GET /app/classes/k/participation': () =>
        json(200, { marks: [{ id: 'p0', member_id: 'm1', session_id: null, value: -1, tag: 'phone', note: 'Encore', created_at: '2026-01-14T10:00:00Z' }], next: '' }),
      'GET /app/classes/k/participation/totals': () => json(200, { totals: [] }),
      'GET /app/classes/k/members/m1/grades': () => json(200, { ...G, columns: [], categories: [], quizzes: [] }),
      'GET /app/classes/k/members/m1/progress': () =>
        json(200, {
          released: 2,
          done: 1,
          items: [
            { id: 'i1', section_id: 'a', section_title: 'Intro', kind: 'page', title: 'Bienvenue', done_at: '2026-01-12T10:00:00Z' },
            { id: 'i2', section_id: 'a', section_title: 'Intro', kind: 'link', title: 'Wikipédia', done_at: null },
          ],
        }),
      'POST /app/classes/k/participation': (init) => {
        marks.push(JSON.parse(String(init?.body)))
        return json(201, { mark: { id: 'p1', member_id: 'm1', session_id: null, value: 1, tag: null, note: null, created_at: '2026-01-17T10:00:00Z' } })
      },
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-header-title')).toHaveTextContent('Amina Benali')
  expect(screen.getByTestId('student-details-id-value')).toHaveTextContent('R130045 · confirmé')
  expect(screen.getByTestId('student-details-instEmail-value')).toHaveTextContent('amina@uni.test')
  expect(screen.getByTestId('student-details-groups-value')).toHaveTextContent('TD TD1')
  expect(screen.getByTestId('student-details-roster-value')).toHaveTextContent('Rapproché')
  expect(screen.getByTestId('student-details-rate-value')).toHaveTextContent(/50\s?%/)
  // Two groups named alike stay apart.
  expect(screen.getByTestId('student-details-rate-0-label')).toHaveTextContent('TD TD1')
  expect(screen.getByTestId('student-details-rate-1-label')).toHaveTextContent('TP TD1')
  expect(screen.queryByTestId('student-details-phone')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-details-record-s2-reason')).toHaveTextContent('Motif : Certificat')
  expect(screen.getByTestId('student-details-participation-net')).toHaveTextContent('+1')
  expect(screen.getByTestId('student-details-participation-split')).toHaveTextContent('(+2 / −1)')
  // The released materials she marked done (M2-T08).
  expect(await screen.findByTestId('student-details-progress-count')).toHaveTextContent('1 / 2 contenus publiés terminés')
  expect(screen.getByTestId('student-details-progress-i1-status')).toHaveTextContent('Terminé le')
  expect(screen.getByTestId('student-details-progress-i2-status')).toHaveTextContent('Pas encore')
  expect(screen.getByTestId('student-details-progress-i2-section')).toHaveTextContent('Intro')
  // The latest marks, on the page.
  expect(await screen.findByTestId('student-details-mark-p0-text')).toHaveTextContent('Téléphone · Encore')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // The note.
  expect(screen.getByTestId('student-details-note-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('student-details-note-body'), { target: { value: ' Très investie. ' } })
  fireEvent.click(screen.getByTestId('student-details-note-save'))
  await waitFor(() => expect(notes).toEqual([{ body: ' Très investie. ' }]))
  expect(await screen.findByText('Note enregistrée.')).toBeInTheDocument()

  // A mark from the page: no session.
  fireEvent.click(screen.getByTestId('student-details-participation-open'))
  fireEvent.click(await screen.findByTestId('participation-plus-bare'))
  await waitFor(() => expect(marks).toEqual([{ member_id: 'm1', value: 1 }]))
})

test('a student who is not in the class is not found', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/classes/k/members/zz': () => json(404, { error: { code: 'not_found', message: 'x' } }) } })
  renderApp('/workspace/org-a/classes/k/students/zz')
  expect(await screen.findByTestId('student-details-missing')).toBeInTheDocument()
})

test('a member muted in the discussion is marked on her page, also once removed (M8-T04b)', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, { ...D, member: { ...D.member, status: 'removed', chat_muted_at: '2026-11-17T10:00:00Z' } }),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/participation/totals': () => json(200, { totals: [] }),
      'GET /app/classes/k/members/m1/grades': () => json(200, { ...G, columns: [], categories: [], quizzes: [] }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-muted')).toHaveTextContent('Muet dans la discussion')
  expect(screen.getByTestId('student-details-status')).toHaveTextContent('Retiré')
})

test('grades: a cell the category left out is marked "non comptée" with its grade struck', async () => {
  const dropped: MemberGrades = { ...G, columns: [{ ...G.columns[0]!, id: 'd1', cell: { status: 'graded', value: 4, dropped: true } }, { ...G.columns[0]!, id: 'd2', cell: { status: 'graded', value: 14 } }] }
  fakeApi({
    account: { ...PROF, locale: 'fr', prefs_saved: true },
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, D),
      'GET /app/classes/k/members/m1/grades': () => json(200, dropped),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-grade-d1-dropped')).toHaveTextContent('non comptée')
  expect(screen.getByTestId('student-details-grade-d1-dropped-icon')).toBeInTheDocument()
  expect(screen.getByTestId('student-details-grade-d1-value')).toHaveClass('line-through')
  expect(screen.queryByTestId('student-details-grade-d2-dropped')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
