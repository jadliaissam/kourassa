import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MemberDetails } from '../workspace/member-details-api'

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
