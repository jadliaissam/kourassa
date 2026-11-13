import { fireEvent, screen, waitFor } from '@testing-library/react'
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
    { id: 'e1', position: 0, title: 'Créer la table', body_md: 'Écrivez le CREATE TABLE.', file: null, answer: null },
    { id: 'e2', position: 1, title: 'Créer l’index', body_md: '', file: { id: 'f2', name: 'enonce.pdf', mime: 'application/pdf', size: 4096, url: '/app/files/f2' }, answer: null },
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


test('an answer: text saved, a file added, then a save from an older revision shows the stored answer', async () => {
  let lab: MyLab = LAB
  const sent: unknown[] = []
  let conflict = false
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/labs/l1': () => json(200, { lab }),
      'POST /app/files': (init) => {
        const b = JSON.parse(String(init!.body)) as { purpose: string; name: string; size: number }
        sent.push(b.purpose)
        return json(201, { file: { id: 'a1', purpose: b.purpose, name: b.name, mime: 'image/png', size: b.size, url: '/app/files/a1', created_at: '' },
          upload: { method: 'PUT', url: 'https://bucket.example/kourassa-files/orgs/o/a1', headers: {}, expires_at: '' } })
      },
      'PUT /kourassa-files/orgs/o/*': () => new Response(null, { status: 200 }),
      'PUT /app/me/classes/k1/labs/l1/exercises/e1/submission': (init) => {
        const b = JSON.parse(String(init!.body)) as { rev: number; text_md: string; file_ids: string[] }
        sent.push(b)
        if (conflict && b.rev !== 3) {
          const stored = { id: 's1', rev: 3, text_md: 'Réponse de l’autre appareil', files: [], updated_at: '2026-12-01T10:05:00Z' }
          lab = { ...lab, exercises: lab.exercises.map((e) => (e.id === 'e1' ? { ...e, answer: stored } : e)) }
          return json(409, { error: { code: 'submission_changed', message: '' }, answer: stored })
        }
        const answer = { id: 's1', rev: b.rev + 1, text_md: b.text_md, files: b.file_ids.map((id) => ({ id, name: 'capture.png', mime: 'image/png', size: 2048, url: `/app/files/${id}` })), updated_at: '2026-12-01T10:00:00Z' }
        lab = { ...lab, exercises: lab.exercises.map((e) => (e.id === 'e1' ? { ...e, answer } : e)) }
        return json(200, { answer })
      },
    },
  })
  const r = renderApp('/home/classes/k1/labs/l1')
  fireEvent.change(await screen.findByTestId('student-lab-exercise-e1-answer-text'), { target: { value: 'CREATE TABLE t (id int);' } })
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  await waitFor(() => expect(screen.getByTestId('student-lab-exercise-e1-answer-status')).toHaveTextContent('Enregistrée ✓'))
  expect(sent[0]).toEqual({ rev: 0, text_md: 'CREATE TABLE t (id int);', file_ids: [] })
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // A file: uploaded as a lab answer's file, then saved with the text.
  fireEvent.change(screen.getByTestId('student-lab-exercise-e1-answer-add'), { target: { files: [new File(['png'], 'capture.png', { type: 'image/png' })] } })
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-file-a1-link')).toHaveTextContent('capture.png')
  expect(sent[1]).toBe('lab_submission')
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  await screen.findByTestId('student-lab-exercise-e1-answer-file-a1')
  expect(sent[2]).toEqual({ rev: 1, text_md: 'CREATE TABLE t (id int);', file_ids: ['a1'] })

  // Another device saved meanwhile: the draft stays, the stored answer
  // shows beside it, and the next save replaces it.
  conflict = true
  fireEvent.change(await screen.findByTestId('student-lab-exercise-e1-answer-text'), { target: { value: 'ma version' } })
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-stored-text')).toHaveTextContent('Réponse de l’autre appareil')
  expect(screen.getByTestId('student-lab-exercise-e1-answer-text')).toHaveValue('ma version')
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  await waitFor(() => expect(screen.getByTestId('student-lab-exercise-e1-answer-status')).toHaveTextContent('Enregistrée ✓'))
  expect(sent[4]).toEqual({ rev: 3, text_md: 'ma version', file_ids: ['a1'] })
  expect(screen.queryByTestId('student-lab-exercise-e1-answer-changed')).not.toBeInTheDocument()
})

test('an indented answer as stored is not a change; a save refused as closed says so', async () => {
  const answer = { id: 's1', rev: 1, text_md: '  SELECT 1;', files: [], updated_at: '2026-12-01T10:00:00Z' }
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/labs/l1': () => json(200, { lab: { ...LAB, exercises: LAB.exercises.map((e) => (e.id === 'e1' ? { ...e, answer } : e)) } }),
      'PUT /app/me/classes/k1/labs/l1/exercises/e1/submission': () => apiError(409, 'lab_closed'),
    },
  })
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('student-lab-exercise-e1-answer-text'), { target: { value: '  SELECT 2;' } })
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-error')).toHaveTextContent('Ce TP est clos')
})

test('a closed lab shows the answer read only', async () => {
  const answer = { id: 's1', rev: 2, text_md: 'Ma réponse', files: [{ id: 'a1', name: 'capture.png', mime: 'image/png', size: 2048, url: '/app/files/a1' }], updated_at: '2026-12-01T10:00:00Z' }
  backend({ ...LAB, state: 'closed', exercises: LAB.exercises.map((e) => (e.id === 'e1' ? { ...e, answer } : e)) })
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-text')).toHaveTextContent('Ma réponse')
  expect(screen.getByTestId('student-lab-exercise-e1-answer-file-a1')).toHaveAttribute('href', '/app/files/a1')
  expect(screen.getByTestId('student-lab-exercise-e2-answer-none')).toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-exercise-e1-answer-save')).not.toBeInTheDocument()
})

test('a file over 10 MB is refused before any upload', async () => {
  backend()
  renderApp('/home/classes/k1/labs/l1')
  const big = new File(['x'], 'video.mp4', { type: 'video/mp4' })
  Object.defineProperty(big, 'size', { value: 11 * 1024 * 1024 })
  fireEvent.change(await screen.findByTestId('student-lab-exercise-e1-answer-add'), { target: { files: [big] } })
  expect(await screen.findByTestId('student-lab-exercise-e1-answer-too-large')).toHaveTextContent('10 Mo')
})
