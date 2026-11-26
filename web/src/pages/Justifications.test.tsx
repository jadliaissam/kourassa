import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// Absence justifications (M1-T21): the student justifies an absence (a file
// uploaded first, and a note); the professor approves with a message.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-01-10T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }

test('the student justifies an absence with a file and a note', async () => {
  const calls: { path: string; body?: unknown }[] = []
  let justified = false
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () =>
        json(200, {
          records: [
            {
              session_id: 's1', opened_at: '2026-01-15T09:00:00Z', group_name: 'TD1', status: 'absent',
              justification: justified ? { id: 'j1', status: 'pending', decision_note: null, created_at: '2026-01-16T09:00:00Z' } : null,
            },
          ],
        }),
      'POST /app/files': (init) => {
        calls.push({ path: 'sign', body: JSON.parse(String(init?.body)) })
        return json(201, { file: { id: 'f1', purpose: 'justification', name: 'certificat.pdf', mime: 'application/pdf', size: 3, url: '/app/files/f1', created_at: '' }, upload: { method: 'PUT', url: 'http://bucket.test/b/f1', headers: {}, expires_at: '' } })
      },
      'PUT /b/f1': () => {
        calls.push({ path: 'upload' })
        return new Response(null, { status: 200 })
      },
      'POST /app/me/classes/k1/justifications': (init) => {
        calls.push({ path: 'justify', body: JSON.parse(String(init?.body)) })
        justified = true
        return json(201, { justification: { id: 'j1', status: 'pending' } })
      },
    },
  })
  const { container } = renderApp('/home/classes/k1?tab=attendance')
  fireEvent.click(await screen.findByTestId('my-absence-s1-justify'))
  // Empty: the submit says what is missing on the explanation and focuses it (M8-T07).
  fireEvent.click(screen.getByTestId('justify-submit'))
  expect(screen.getByTestId('justify-note')).toHaveFocus()
  expect(screen.getByTestId('justify-note-error')).toHaveTextContent('Joignez un fichier ou écrivez une explication.')
  expect(calls).toHaveLength(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  const file = new File(['pdf'], 'certificat.pdf', { type: 'application/pdf' })
  fireEvent.change(screen.getByTestId('justify-file-input'), { target: { files: [file] } })
  fireEvent.change(screen.getByTestId('justify-note'), { target: { value: ' Grippe ' } })
  fireEvent.click(screen.getByTestId('justify-submit'))
  await waitFor(() => expect(calls.map((c) => c.path)).toEqual(['sign', 'upload', 'justify']))
  expect(calls[0]!.body).toEqual({ purpose: 'justification', name: 'certificat.pdf', size: 3 })
  expect(calls[2]!.body).toEqual({ session_id: 's1', note: 'Grippe', file_id: 'f1' })
  expect(await screen.findByTestId('my-absence-s1-justification')).toHaveTextContent('Justificatif en attente')
  expect(screen.queryByTestId('my-absence-s1-justify')).not.toBeInTheDocument()
})

test('a read-only class (archived): the student reads, with no "Justifier"', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: { ...CLASS, read_only: true } }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () =>
        json(200, { records: [{ session_id: 's1', opened_at: '2026-01-15T09:00:00Z', group_name: 'TD1', status: 'absent', justification: null }] }),
    },
  })
  renderApp('/home/classes/k1?tab=attendance')
  expect(await screen.findByTestId('my-absence-s1')).toBeInTheDocument()
  expect(screen.getByTestId('student-class-read-only')).toHaveTextContent('lecture seule')
  expect(screen.queryByTestId('my-absence-s1-justify')).not.toBeInTheDocument()
})

test('the professor approves a justification with a message, from the Attendance tab', async () => {
  const decisions: unknown[] = []
  let status = 'pending'
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () =>
        json(200, {
          class: {
            id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
            join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
            grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
          },
        }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/attendance/past': () => json(200, { sessions: [], next: '' }),
      'GET /app/classes/k/justifications': (_init, url) =>
        json(200, {
          justifications: url.searchParams.get('status') === 'pending' && status !== 'pending' ? [] : [
            {
              id: 'j1', member_id: 'm1', name: 'Amina Benali', session_id: 's1', opened_at: '2026-01-15T09:00:00Z', group_name: 'TD1', record_status: 'absent',
              note: 'Grippe', file_name: 'certificat.pdf', file_url: '/app/files/f1', status, decision_note: null, created_at: '', decided_at: null,
            },
          ],
        }),
      'POST /app/classes/k/justifications/j1/approve': (init) => {
        decisions.push(JSON.parse(String(init?.body)))
        status = 'approved'
        return json(200, { justification: { id: 'j1', status: 'approved' } })
      },
    },
  })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('justification-j1-note')).toHaveTextContent('Grippe')
  expect(screen.getByTestId('justification-j1-file')).toHaveAttribute('href', '/app/files/f1')
  fireEvent.click(screen.getByTestId('justification-j1-approve'))
  fireEvent.change(await screen.findByTestId('justifications-class-decide-note'), { target: { value: 'Bon rétablissement' } })
  fireEvent.click(screen.getByTestId('justifications-class-decide-submit'))
  await waitFor(() => expect(decisions).toEqual([{ note: 'Bon rétablissement' }]))
  // Decided, it leaves the Présence tab (its session's page keeps it).
  await waitFor(() => expect(screen.queryByTestId('justifications-class')).not.toBeInTheDocument())
})
