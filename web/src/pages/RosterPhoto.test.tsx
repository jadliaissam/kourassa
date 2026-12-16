import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { SchoolClass } from '../workspace/classes-api'
import { photoCsv } from '../workspace/roster-api'

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const STUDENTS = [
  { institutional_id: 'D130000001', last_name: 'EL AMRANI', first_name: 'Salma', name_ar: 'سلمى العمراني', email: '', group: 'G1' },
  { institutional_id: '', last_name: 'TAZI', first_name: 'Imane', name_ar: '', email: '', group: 'G2' },
]
const IMPORT = {
  id: 'imp1', file_name: 'liste-photo.csv', headers: ['Code', 'Nom', 'Prénom', 'الاسم الكامل', 'Groupe'], row_count: 2,
  sample: [['D130000001', 'EL AMRANI', 'Salma', 'سلمى العمراني', 'G1']],
  mapping: { institutional_id: 0, name: [1, 2], name_ar: [3], email: null, cours: null, td: 4, tp: null },
}

function backend(request: () => Response) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'GET /app/classes/k/roster': () => json(200, { entries: [], next: '', total: 0, claimed: 0 }),
      'GET /app/ai/keys': () => json(200, { keys: [{ provider: 'gemini', label: '', model: 'm', base_url: null, last4: '1234', updated_at: '', price_in_per_mtok: null, price_out_per_mtok: null }] }),
      'POST /app/files': () =>
        json(201, {
          file: { id: 'p1', purpose: 'roster_photo', name: 'liste.jpg', mime: 'image/jpeg', size: 10, url: '/app/files/p1', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/p1', headers: { 'Content-Type': 'image/jpeg' }, expires_at: '' },
        }),
      'PUT /orgs/p1': () => new Response(null, { status: 200 }),
      'POST /app/classes/k/ai/roster-photo': () => json(202, { id: 'r1', status: 'queued' }),
      'GET /app/ai/requests/r1': request,
      'POST /app/classes/k/roster-imports/inline': () => json(201, { import: IMPORT }),
      'POST /app/classes/k/roster-imports/imp1/discard': () => new Response(null, { status: 204 }),
    },
  })
}

const done = () =>
  json(200, { id: 'r1', kind: 'roster', provider: 'gemini', model: 'm', status: 'done', error_code: null, provider_code: null, tokens_in: 1, tokens_out: 1, created_at: '', finished_at: '', students: STUDENTS })

async function openPhoto() {
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  fireEvent.click(await screen.findByTestId('roster-import-photo'))
  await waitFor(() => expect(screen.getByTestId('roster-photo-provider')).toHaveValue('gemini'))
  fireEvent.change(screen.getByTestId('roster-photo-file'), { target: { files: [new File(['x'.repeat(10)], 'IMG_0001.jpg', { type: 'image/jpeg' })] } })
}

test('a photo is read, checked and fixed, then continues as an import from a CSV', async () => {
  const { calls } = backend(done)
  await openPhoto()
  expect(await screen.findByTestId('roster-photo-review')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/files')[0]![1]!.body))).toMatchObject({ purpose: 'roster_photo' })
  expect(JSON.parse(String(calls('POST /app/classes/k/ai/roster-photo')[0]![1]!.body))).toEqual({ provider: 'gemini', file_id: 'p1' })
  expect(screen.getByTestId('roster-photo-row-0-name_ar')).toHaveValue('سلمى العمراني')
  // TAZI has neither number nor email.
  expect(screen.getByTestId('roster-photo-incomplete')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('roster-photo-row-1-email'), { target: { value: 'imane.tazi@etu.ma' } })
  expect(screen.queryByTestId('roster-photo-incomplete')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('roster-photo-add'))
  fireEvent.click(screen.getByTestId('roster-photo-row-2-delete'))
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(screen.getByTestId('roster-photo-continue'))
  expect(await screen.findByTestId('roster-map-name')).toBeInTheDocument()
  const sent = JSON.parse(String(calls('POST /app/classes/k/roster-imports/inline')[0]![1]!.body)) as { csv: string; file_name: string }
  expect(sent.file_name).toBe('liste-photo.csv')
  expect(sent.csv).toBe('Code,Nom,Prénom,الاسم الكامل,Email,Groupe\r\nD130000001,EL AMRANI,Salma,سلمى العمراني,,G1\r\n,TAZI,Imane,,imane.tazi@etu.ma,G2\r\n')
})

test('an unreadable photo says so and lets another be taken', async () => {
  backend(() =>
    json(200, { id: 'r1', kind: 'roster', provider: 'gemini', model: 'm', status: 'failed', error_code: 'ai_photo_unreadable', provider_code: null, tokens_in: 0, tokens_out: 0, created_at: '', finished_at: '' }),
  )
  await openPhoto()
  expect(await screen.findByTestId('roster-photo-failure')).toHaveTextContent('Cette photo ne peut pas être lue')
  expect(screen.getByTestId('roster-photo-file')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('roster-photo-back'))
  expect(screen.getByTestId('roster-import-file')).toBeInTheDocument()
})

test('photoCsv quotes cells, drops empty rows and unused columns', () => {
  const r = (o: Partial<(typeof STUDENTS)[number]>) => ({ institutional_id: '', last_name: '', first_name: '', name_ar: '', email: '', group: '', ...o })
  expect(photoCsv([r({ last_name: 'DOE, "Jr"', email: ' a@b.ma ' }), r({}), r({ last_name: 'X\nY' })])).toBe('Nom,Email\r\n"DOE, ""Jr""",a@b.ma\r\nX Y,\r\n')
})
