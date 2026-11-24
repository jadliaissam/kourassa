import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { QuizSummary } from '../workspace/quizzes-api'

// Quiz import between classes (M3-T12): the Quizzes tab's dialog.

// The import button is for the desktop layout.
stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (id: string, title: string, course: string, archived: string | null = null) => ({
  id, title, course_id: course, semester_id: 's1', course_title: course === 'c1' ? 'Algo' : 'Systèmes', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const quiz = (id: string, title: string, state: QuizSummary['state'], questions: number): QuizSummary => ({
  id, title, state, category_id: null, opens_at: null, closes_at: null, time_limit_minutes: null, max_attempts: 1, questions, max_points: questions, updated_at: '',
})
const SOURCE = [quiz('a', 'Quiz A', 'closed', 3), quiz('b', 'Quiz B', 'draft', 1)]

function backend(answer: () => Response | Promise<Response>, me: Account = PROF) {
  let mine: QuizSummary[] = []
  const api = fakeApi({
    account: me,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls('k', 'L3 Info', 'c2') }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      // The classes list pages: the dialog reads them all.
      'GET /app/classes': (_init, url) =>
        url.searchParams.get('cursor')
          ? json(200, { classes: [cls('old', 'L2 2024', 'c1', '2025-07-01T00:00:00Z')], next: '' })
          : json(200, { classes: [cls('k', 'L3 Info', 'c2'), cls('src', 'L3 Algo', 'c1')], next: 'p2' }),
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: mine }),
      'GET /app/classes/src/quizzes': () => json(200, { quizzes: SOURCE }),
      'GET /app/classes/old/quizzes': () => json(200, { quizzes: [] }),
      'POST /app/classes/k/quizzes/import': async () => {
        const r = await answer()
        if (r.ok) mine = [quiz('n1', 'Quiz B', 'draft', 1), quiz('n2', 'Quiz A', 'draft', 2)]
        return r
      },
    },
  })
  return api
}

const ok = () => json(201, { quizzes: [], copied: { quizzes: 2, questions_copied: 3, questions_reused: 0, items_left_out: 1, pools: 0, pools_short: 0 } })

test('quizzes of another class are imported: every class offered, the quizzes ticked, the list read again', async () => {
  const { calls } = backend(ok)
  const { container } = renderApp('/workspace/org-a/classes/k?tab=quizzes')
  expect(await screen.findByTestId('quizzes-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quizzes-import-open'))
  const select = await screen.findByTestId('quizzes-import-source')
  // Every page read; the current class is not offered; an archived one is.
  expect(calls('GET /app/classes').length).toBeGreaterThanOrEqual(2)
  expect(screen.queryByTestId('quizzes-import-source-option-k')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-import-source-option-old')).toHaveTextContent('L2 2024 · Algo · S1')
  expect(screen.getByTestId('quizzes-import-submit')).toBeDisabled()
  fireEvent.change(select, { target: { value: 'src' } })
  expect(await screen.findByTestId('quizzes-import-q-a-hint')).toHaveTextContent('Fermé · 3 questions')
  fireEvent.click(screen.getByTestId('quizzes-import-q-a'))
  fireEvent.click(screen.getByTestId('quizzes-import-q-b'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('quizzes-import-submit'))
  expect(await screen.findByText('2 quiz importés en brouillon. 1 question retirée n’a pas été reprise.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/quizzes/import')[0]![1]!.body))).toEqual({ source_class_id: 'src', quiz_ids: ['a', 'b'] })
  expect(await screen.findByTestId('quizzes-q-n2')).toHaveTextContent('Quiz A')
  await waitFor(() => expect(screen.queryByTestId('quizzes-import-source')).not.toBeInTheDocument())
})

test('an import with draws says how many were copied and how many are short (M10-T01b)', async () => {
  backend(() => json(201, { quizzes: [], copied: { quizzes: 1, questions_copied: 0, questions_reused: 4, items_left_out: 0, pools: 2, pools_short: 1 } }))
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-import-open'))
  fireEvent.change(await screen.findByTestId('quizzes-import-source'), { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('quizzes-import-q-a'))
  fireEvent.click(screen.getByTestId('quizzes-import-submit'))
  expect(await screen.findByText('1 quiz importé en brouillon. 2 tirages copiés. 1 tirage a moins de questions qu’il n’en tire : corrigez-le avant de publier.')).toBeInTheDocument()
})

test('the import cannot be closed while it runs, and a refusal is shown in the dialog', async () => {
  let answer: (r: Response) => void = () => {}
  const { calls } = backend(() => new Promise<Response>((resolve) => (answer = resolve)))
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-import-open'))
  fireEvent.change(await screen.findByTestId('quizzes-import-source'), { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('quizzes-import-q-a'))
  fireEvent.click(screen.getByTestId('quizzes-import-submit'))
  await waitFor(() => expect(screen.getByTestId('quizzes-import-cancel')).toBeDisabled())
  expect(screen.getByTestId('quizzes-import-close')).toBeDisabled()
  const reads = calls('GET /app/classes/src/quizzes').length
  answer(apiError(409, 'too_many'))
  expect(await screen.findByTestId('quizzes-import-error')).toHaveTextContent('rien n’a été importé')
  // Both lists are read again.
  await waitFor(() => expect(calls('GET /app/classes/src/quizzes').length).toBeGreaterThan(reads))
  expect(screen.getByTestId('quizzes-import-cancel')).toBeEnabled()
  expectNoDuplicateTestIds(document.body)
})

test('no import during an impersonation', async () => {
  backend(ok, { ...PROF, impersonator_id: 'admin-1' })
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  expect(await screen.findByTestId('quizzes-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-import-open')).not.toBeInTheDocument()
})

test('the bank says where a copied question came from', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c2': () => json(200, { course: { id: 'c2', title: 'Systèmes', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' } }),
      'GET /app/courses/c2/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c2/questions': () =>
        json(200, {
          questions: [
            { id: 'x1', kind: 'single', excerpt: 'Copiée', points: 1, tags: [], updated_at: '', retired_at: null, copied_from: { course_id: 'c1', course_title: 'Algo' } },
            { id: 'x2', kind: 'single', excerpt: 'Originale', points: 1, tags: [], updated_at: '', retired_at: null, copied_from: null },
          ],
          tags: [],
        }),
    },
  })
  const { container } = renderApp('/workspace/org-a/courses/c2?tab=questions')
  expect(await screen.findByTestId('bank-q-x1-copied-from')).toHaveTextContent('Copiée de « Algo »')
  expect(screen.queryByTestId('bank-q-x2-copied-from')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('a later page of the classes that fails shows the error and is not asked again', async () => {
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls('k', 'L3 Info', 'c2') }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes': (_init, url) => (url.searchParams.get('cursor') ? apiError(500, 'internal') : json(200, { classes: [cls('src', 'L3 Algo', 'c1')], next: 'p2' })),
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: [] }),
    },
  })
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-import-open'))
  expect(await screen.findByTestId('quizzes-import-classes-error')).toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-import-classes-loading')).not.toBeInTheDocument()
  const asked = calls('GET /app/classes').length
  await new Promise((r) => setTimeout(r, 50))
  expect(calls('GET /app/classes').length).toBe(asked)
})

test('a ticked quiz that went is no longer sent; another class clears the ticks; over 50 is held back', async () => {
  let source = [...SOURCE, ...Array.from({ length: 50 }, (_, i) => quiz(`m${i}`, `Q${i}`, 'draft', 1))]
  let refuse = true
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls('k', 'L3 Info', 'c2') }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes': () => json(200, { classes: [cls('src', 'L3 Algo', 'c1'), cls('old', 'L2 2024', 'c1')], next: '' }),
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/classes/src/quizzes': () => json(200, { quizzes: source }),
      'GET /app/classes/old/quizzes': () => json(200, { quizzes: [] }),
      'POST /app/classes/k/quizzes/import': () => {
        if (!refuse) return ok()
        // Quiz b was deleted in another tab.
        refuse = false
        source = [SOURCE[0]!]
        return apiError(400, 'invalid_items')
      },
    },
  })
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-import-open'))
  const select = await screen.findByTestId('quizzes-import-source')
  fireEvent.change(select, { target: { value: 'src' } })
  fireEvent.click(await screen.findByTestId('quizzes-import-q-a'))
  // Another class and back: nothing ticked.
  fireEvent.change(select, { target: { value: 'old' } })
  expect(await screen.findByTestId('quizzes-import-empty')).toBeInTheDocument()
  fireEvent.change(select, { target: { value: 'src' } })
  expect(await screen.findByTestId('quizzes-import-q-a')).not.toBeChecked()
  expect(screen.getByTestId('quizzes-import-submit')).toBeDisabled()
  // 51 ticked: held back.
  for (let i = 0; i < 50; i++) fireEvent.click(screen.getByTestId(`quizzes-import-q-m${i}`))
  fireEvent.click(screen.getByTestId('quizzes-import-q-a'))
  expect(screen.getByTestId('quizzes-import-too-many')).toHaveTextContent('51 quiz choisis')
  expect(screen.getByTestId('quizzes-import-submit')).toBeDisabled()
  for (let i = 0; i < 50; i++) fireEvent.click(screen.getByTestId(`quizzes-import-q-m${i}`))
  fireEvent.click(screen.getByTestId('quizzes-import-q-b'))
  fireEvent.click(screen.getByTestId('quizzes-import-submit'))
  expect(await screen.findByTestId('quizzes-import-error')).toHaveTextContent('choisissez à nouveau')
  // The list is read again without b: only a is sent.
  await waitFor(() => expect(screen.queryByTestId('quizzes-import-q-b')).not.toBeInTheDocument())
  expect(screen.getByTestId('quizzes-import-q-a')).toBeChecked()
  fireEvent.click(screen.getByTestId('quizzes-import-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/quizzes/import').length).toBe(2))
  expect(JSON.parse(String(calls('POST /app/classes/k/quizzes/import')[1]![1]!.body))).toEqual({ source_class_id: 'src', quiz_ids: ['a'] })
})
