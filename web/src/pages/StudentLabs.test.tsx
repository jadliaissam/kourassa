import { fireEvent, screen } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { MyLab } from '../auth/student-labs-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// A student's labs (M4-T02a): the class page's "TP" card, a lab's page with
// its instructions, documents and exercises, a closed lab, a lab not shown.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false }
const LAB: MyLab = {
  id: 'l1', title: 'TP Index', body_md: '# Consignes\n\nCréez un index.', state: 'open', opens_at: null, closes_at: '2026-12-08T17:00:00Z',
  files: [{ id: 'f1', name: 'sujet.pdf', mime: 'application/pdf', size: 2_000_000, url: '/app/files/f1' }],
  exercises: [
    { id: 'e1', position: 0, title: 'Créer la table', body_md: 'Écrivez le CREATE TABLE.', file: null },
    { id: 'e2', position: 1, title: 'Créer l’index', body_md: '', file: { id: 'f2', name: 'enonce.pdf', mime: 'application/pdf', size: 4096, url: '/app/files/f2' } },
  ],
  server_time: '2026-12-01T10:00:00Z',
}

function backend(lab: MyLab | null = LAB) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus_md: '' }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () => json(200, { rules: {}, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/labs': () =>
        json(200, { labs: lab ? [{ id: lab.id, title: lab.title, state: lab.state, opens_at: null, closes_at: lab.closes_at, exercises: lab.exercises.length }] : [] }),
      'GET /app/me/classes/k1/labs/l1': () => (lab ? json(200, { lab }) : apiError(404, 'not_found')),
    },
  })
}

test('the class page lists the open lab; its page shows the instructions, documents and exercises', async () => {
  backend()
  const r = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-lab-l1-open')).toHaveTextContent('TP Index')
  expect(screen.getByTestId('student-lab-l1-state')).toHaveTextContent('Ouvert')
  expect(screen.getByTestId('student-lab-l1-meta')).toHaveTextContent('2 exercices')
  fireEvent.click(screen.getByTestId('student-lab-l1-open'))
  expect(await screen.findByTestId('student-lab-header')).toHaveTextContent('TP Index')
  expect(await screen.findByTestId('student-lab-content')).toHaveTextContent('Créez un index.')
  expect(screen.getByTestId('student-lab-file-f1-link')).toHaveAttribute('href', '/app/files/f1')
  expect(screen.getByTestId('student-lab-file-f1-link-size')).toHaveTextContent(/1[,.]9\s?Mo|1[,.]9\s?MB/)
  expect(screen.getByTestId('student-lab-exercise-e1-title')).toHaveTextContent('Exercice 1 · Créer la table')
  expect(await screen.findByTestId('student-lab-exercise-e1-body')).toHaveTextContent('CREATE TABLE')
  expect(screen.getByTestId('student-lab-exercise-e2-file-link')).toHaveAttribute('href', '/app/files/f2')
  expect(screen.queryByTestId('student-lab-closed')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a closed lab is read with a note', async () => {
  backend({ ...LAB, state: 'closed' })
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-closed')).toHaveTextContent('Ce TP est clos')
  expect(screen.getByTestId('student-lab-state')).toHaveTextContent('Clos')
})

test('a lab the student does not see answers missing', async () => {
  backend(null)
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-missing')).toHaveTextContent('Ce TP n’existe pas ou plus.')
})

test('a class without labs shows no TP card', async () => {
  backend(null)
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-sections')).toBeInTheDocument()
  expect(screen.queryByTestId('student-labs')).not.toBeInTheDocument()
})

test('the list failing shows an error in place of the card', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus_md: '' }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => apiError(500, 'internal'),
    },
  })
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-labs-error')).toBeInTheDocument()
})

