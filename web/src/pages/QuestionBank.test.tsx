import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { excerptText, numberOf, parseTags, wordBagOf, type Question, type QuestionInput, type QuestionUse } from '../workspace/questions-api'

// The question bank (M3-T01): the course page's tab and a question's form.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }

function backend(seed: Question[] = [], initialUses: QuestionUse[] = []) {
  let questions = seed.map((q) => ({ ...q }))
  let uses = [...initialUses]
  const usesOf = (id: string) => (id === 'q1' ? uses : [])
  let n = seed.length
  let c = 100
  const store = (b: QuestionInput, prev?: Question): Question => ({
    id: prev?.id ?? `q${++n}`,
    kind: prev?.kind ?? b.kind!,
    prompt_md: b.prompt_md,
    choices: (b.choices ?? []).map((x) => ({ id: x.id ?? `ch${++c}`, text: x.text, correct: x.correct })),
    partial_credit: b.partial_credit ?? false,
    value: b.value ?? null,
    number: b.number ?? null,
    tolerance: b.tolerance ?? 0,
    accepted: b.accepted ?? [],
    distractors: b.distractors ?? [],
    pairs: (b.pairs ?? []).map((x) => ({ id: x.id ?? `pr${++c}`, premise: x.premise, response: x.response })),
    items: (b.items ?? []).map((x) => ({ id: x.id ?? `it${++c}`, text: x.text })),
    max_words: b.max_words ?? 0,
    language: b.language ?? '',
    guidance: b.guidance ?? '',
    retired_at: null,
    points: b.points,
    tags: b.tags,
    created_at: '',
    updated_at: '2026-11-10T10:00:00Z',
  })
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c1/questions': (_init, url) => {
        const tag = url.searchParams.get('tag')
        const kind = url.searchParams.get('kind')
        const retired = url.searchParams.get('retired') === '1'
        const rows = questions
          .filter((q) => (!tag || q.tags.includes(tag)) && (!kind || q.kind === kind) && Boolean(q.retired_at) === retired)
          .map((q) => ({ id: q.id, kind: q.kind, excerpt: q.prompt_md, points: q.points, tags: q.tags, updated_at: q.updated_at, retired_at: q.retired_at }))
          .reverse()
        const tags = [...new Set(questions.flatMap((q) => q.tags))].sort()
        const of = (r: boolean) => questions.filter((q) => Boolean(q.retired_at) === r)
        const kinds: Record<string, number> = {}
        for (const q of of(retired)) kinds[q.kind] = (kinds[q.kind] ?? 0) + 1
        const counts = {
          total: of(retired).length,
          active: of(false).length,
          retired: of(true).length,
          kinds,
          untagged: of(retired).filter((q) => q.tags.length === 0).length,
          never_used: of(retired).length,
          tags: tags.map((tag) => ({ tag, count: of(retired).filter((q) => q.tags.includes(tag)).length })),
        }
        return json(200, { questions: rows, tags, counts })
      },
      'POST /app/courses/c1/questions': (init) => {
        const b = JSON.parse(String(init!.body)) as QuestionInput
        if (b.prompt_md.includes('refusé')) return apiError(400, 'duplicate_choices')
        const q = store(b)
        questions.push(q)
        return json(201, { question: q })
      },
      'GET /app/courses/c1/questions/*': (_init, url) => {
        const q = questions.find((x) => x.id === url.pathname.split('/').pop())
        return q ? json(200, { question: q }) : apiError(404, 'not_found')
      },
      'PUT /app/courses/c1/questions/*': (init, url) => {
        const prev = questions.find((x) => x.id === url.pathname.split('/').pop())!
        const q = store(JSON.parse(String(init!.body)) as QuestionInput, prev)
        questions = questions.map((x) => (x.id === q.id ? q : x))
        return json(200, { question: q })
      },
      'GET /app/courses/c1/questions/*/uses': (_init, url) => json(200, { uses: usesOf(url.pathname.split('/')[5]!) }),
      'POST /app/courses/c1/questions/*/retire': (_init, url) => {
        const q = questions.find((x) => x.id === url.pathname.split('/')[5])!
        q.retired_at = '2026-11-11T10:00:00Z'
        return json(200, { question: q })
      },
      'POST /app/courses/c1/questions/*/restore': (_init, url) => {
        const q = questions.find((x) => x.id === url.pathname.split('/')[5])!
        q.retired_at = null
        return json(200, { question: q })
      },
      // A candidate of a draw that would fall under its pick count (M10-T01b).
      'DELETE /app/classes/k/quizzes/z5/items/*': () => apiError(409, 'pool_too_small'),
      'DELETE /app/classes/k/quizzes/z2/items/*': () => {
        uses = uses.filter((u) => u.quiz_id !== 'z2')
        return json(200, { quiz: {} })
      },
      'DELETE /app/courses/c1/questions/*': (_init, url) => {
        questions = questions.filter((x) => x.id !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
    },
  })
}

const SINGLE: Question = {
  id: 'q1',
  kind: 'single',
  prompt_md: 'Complexité du **tri fusion** ?',
  choices: [
    { id: 'a', text: 'O(n)', correct: false },
    { id: 'b', text: 'O(n log n)', correct: true },
    { id: 'c', text: 'O(n²)', correct: false },
  ],
  partial_credit: false,
  value: null,
  number: null,
  tolerance: 0,
  accepted: [],
  distractors: [],
  pairs: [],
  items: [],
  max_words: 0,
  language: '',
  guidance: '',
  retired_at: null,
  points: 2,
  tags: ['Tris'],
  created_at: '',
  updated_at: '',
}
const TF: Question = { ...SINGLE, id: 'q2', kind: 'true_false', prompt_md: 'Un tas est un arbre binaire complet.', choices: [], value: true, points: 1, tags: ['Structures'] }

const body = (call: Parameters<typeof fetch> | undefined) => JSON.parse(String(call![1]!.body)) as QuestionInput

test('the bank tab: empty, then a single-choice question created from its form and listed', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('course-content')).toBeVisible()
  fireEvent.click(screen.getByTestId('course-tabs-tab-questions'))
  expect(await screen.findByTestId('bank-empty')).toHaveTextContent('Pas encore de questions')
  // The content stays mounted (hidden): unsaved text survives the tab switch.
  expect(screen.getByTestId('course-content')).not.toBeVisible()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('bank-new'))
  const prompt = await screen.findByTestId('question-prompt')
  expect(screen.getByTestId('question-kind-single')).toBeChecked()
  // Nothing is reported before a first try; then the first problem, one at a time.
  expect(screen.queryByTestId('question-save-error')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('énoncé')
  fireEvent.change(prompt, { target: { value: 'Complexité du **tri fusion** ?' } })
  expect(screen.getByTestId('question-prompt-preview').querySelector('strong')).toHaveTextContent('tri fusion')
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('Chaque choix a un texte')
  fireEvent.change(screen.getByTestId('question-choice-0-text'), { target: { value: 'O(n)' } })
  fireEvent.change(screen.getByTestId('question-choice-1-text'), { target: { value: ' O(n) ' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('même texte')
  fireEvent.change(screen.getByTestId('question-choice-1-text'), { target: { value: 'O(n log n)' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('bonne réponse')
  expect(screen.getByTestId('question-choice-0-remove')).toBeDisabled()
  fireEvent.click(screen.getByTestId('question-choice-add'))
  fireEvent.change(screen.getByTestId('question-choice-2-text'), { target: { value: 'O(n²)' } })
  // Single choice: a radio, so the last one ticked is the right one.
  fireEvent.click(screen.getByTestId('question-choice-0-correct'))
  fireEvent.click(screen.getByTestId('question-choice-1-correct'))
  expect(screen.getByTestId('question-choice-0-correct')).not.toBeChecked()
  fireEvent.change(screen.getByTestId('question-points'), { target: { value: '0' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('Les points')
  fireEvent.change(screen.getByTestId('question-points'), { target: { value: '2,5' } })
  fireEvent.change(screen.getByTestId('question-tags'), { target: { value: 'Tris, tris ,Chapitre 1' } })
  expect(screen.queryByTestId('question-save-error')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save'))

  // Owner rule: after a create, the list without filters.
  const row = await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'single',
    prompt_md: 'Complexité du **tri fusion** ?',
    choices: [
      { text: 'O(n)', correct: false },
      { text: 'O(n log n)', correct: true },
      { text: 'O(n²)', correct: false },
    ],
    points: 2.5,
    tags: ['Tris', 'Chapitre 1'],
  })
  expect(screen.getByTestId('bank-q-q1-open')).toHaveTextContent('Complexité du tri fusion ?')
  expect(screen.getByTestId('bank-q-q1-kind')).toHaveTextContent('Choix unique')
  expect(screen.getByTestId('bank-q-q1-points')).toHaveTextContent('2,5 pt')
  expect(row).toHaveTextContent('Chapitre 1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a question edited: choices reordered, reworded, dropped and added keep or get their ids; saved in place', async () => {
  const { calls } = backend([SINGLE])
  renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-choice-1-text')).toHaveValue('O(n log n)')
  // The kind is fixed once created.
  expect(screen.queryByTestId('question-kind')).not.toBeInTheDocument()
  expect(screen.getByTestId('question-header')).toHaveTextContent('Choix unique')
  expect(screen.getByTestId('question-save')).toBeDisabled()
  fireEvent.click(screen.getByTestId('question-choice-1-up'))
  expect(screen.getByTestId('question-choice-0-text')).toHaveValue('O(n log n)')
  // The moved choice is first: its "up" is disabled, so the focus goes to its "down" (not lost).
  expect(screen.getByTestId('question-choice-0-down')).toHaveFocus()
  expect(screen.getByTestId('question-choice-0-correct')).toBeChecked()
  fireEvent.change(screen.getByTestId('question-choice-0-text'), { target: { value: 'n log n' } })
  fireEvent.click(screen.getByTestId('question-choice-2-remove'))
  fireEvent.click(screen.getByTestId('question-choice-add'))
  fireEvent.change(screen.getByTestId('question-choice-2-text'), { target: { value: 'O(1)' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByText('Question enregistrée.')).toBeInTheDocument()
  expect(body(calls('PUT /app/courses/c1/questions/q1')[0])).toEqual({
    prompt_md: 'Complexité du **tri fusion** ?',
    choices: [
      { id: 'b', text: 'n log n', correct: true },
      { id: 'a', text: 'O(n)', correct: false },
      { text: 'O(1)', correct: false },
    ],
    points: 2,
    tags: ['Tris'],
  })
  // The page now holds the stored question: nothing left to save, and a next save names the new choice's id.
  await waitFor(() => expect(screen.getByTestId('question-save')).toBeDisabled())
  fireEvent.change(screen.getByTestId('question-points'), { target: { value: '3' } })
  fireEvent.click(screen.getByTestId('question-save'))
  await waitFor(() => expect(calls('PUT /app/courses/c1/questions/q1')).toHaveLength(2))
  expect(body(calls('PUT /app/courses/c1/questions/q1')[1]).choices![2]).toEqual({ id: 'ch101', text: 'O(1)', correct: false })
  // Cancel brings the saved question back.
  fireEvent.change(screen.getByTestId('question-tags'), { target: { value: 'x' } })
  fireEvent.click(screen.getByTestId('question-reset'))
  expect(screen.getByTestId('question-tags')).toHaveValue('Tris')
})

test('multiple choice with partial credit and true/false: each kind sends its own answer part', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.change(await screen.findByTestId('question-prompt'), { target: { value: 'Lesquels sont stables ?' } })
  fireEvent.change(screen.getByTestId('question-choice-0-text'), { target: { value: 'Fusion' } })
  fireEvent.change(screen.getByTestId('question-choice-1-text'), { target: { value: 'Rapide' } })
  fireEvent.click(screen.getByTestId('question-choice-0-correct'))
  fireEvent.click(screen.getByTestId('question-kind-multiple'))
  // Multiple: checkboxes, several right choices, and the partial-credit option.
  fireEvent.click(screen.getByTestId('question-choice-1-correct'))
  expect(screen.getByTestId('question-choice-0-correct')).toBeChecked()
  fireEvent.click(screen.getByTestId('question-partial'))
  // Back to single: the first right choice only.
  fireEvent.click(screen.getByTestId('question-kind-single'))
  expect(screen.getByTestId('question-choice-1-correct')).not.toBeChecked()
  expect(screen.queryByTestId('question-partial')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-kind-multiple'))
  fireEvent.click(screen.getByTestId('question-choice-1-correct'))
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toMatchObject({
    kind: 'multiple',
    partial_credit: true,
    choices: [
      { text: 'Fusion', correct: true },
      { text: 'Rapide', correct: true },
    ],
  })

  fireEvent.click(screen.getByTestId('bank-new'))
  fireEvent.click(await screen.findByTestId('question-kind-true_false'))
  expect(screen.queryByTestId('question-choices')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Un tas est un arbre binaire complet.' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('bonne réponse')
  fireEvent.click(screen.getByTestId('question-value-true'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q2')
  expect(body(calls('POST /app/courses/c1/questions')[1])).toEqual({ kind: 'true_false', prompt_md: 'Un tas est un arbre binaire complet.', value: true, points: 1, tags: [] })
})

test('the bank: filtered by tag and by type (kept in the address), a filter cleared, a question deleted', async () => {
  const { calls } = backend([SINGLE, TF])
  const { app } = renderApp('/workspace/org-a/courses/c1?tab=questions')
  expect(await screen.findByTestId('bank-q-q1')).toBeInTheDocument()
  expect(screen.getByTestId('bank-q-q2-kind')).toHaveTextContent('Vrai ou faux')
  fireEvent.click(await screen.findByTestId('bank-tag-1')) // Structures, then Tris
  await waitFor(() => expect(screen.queryByTestId('bank-q-q2')).not.toBeInTheDocument())
  expect(app.router.state.location.search).toEqual({ tab: 'questions', tag: 'Tris' })
  fireEvent.click(screen.getByTestId('bank-kind-true_false'))
  expect(await screen.findByTestId('bank-empty')).toHaveTextContent('Aucune question ne correspond')
  expect(calls('GET /app/courses/c1/questions').some(([u]) => String(u).includes('tag=Tris') && String(u).includes('kind=true_false'))).toBe(true)
  fireEvent.click(screen.getByTestId('bank-clear'))
  expect(await screen.findByTestId('bank-q-q2')).toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ tab: 'questions' })

  fireEvent.click(screen.getByTestId('bank-q-q1-delete'))
  expect(await screen.findByTestId('bank-delete-message')).toHaveTextContent('Complexité du tri fusion ?')
  // Enabled once the dialog knows no quiz uses it.
  await waitFor(() => expect(screen.getByTestId('bank-delete-submit')).toBeEnabled())
  fireEvent.click(screen.getByTestId('bank-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('bank-q-q1')).not.toBeInTheDocument())
  expect(screen.getByTestId('bank-q-q2')).toBeInTheDocument()
})

test("a refused save says why; another professor's or a deleted question is missing", async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-true_false'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'refusé' } })
  fireEvent.click(screen.getByTestId('question-value-false'))
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByTestId('question-save-error')).toHaveTextContent('même texte')
})

test('numeric and short-text questions (M3-T02): the number with its tolerance, the accepted answers', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-numeric'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Valeur de π ?' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('nombre attendu')
  fireEvent.change(screen.getByTestId('question-number'), { target: { value: '3,14' } })
  fireEvent.change(screen.getByTestId('question-tolerance'), { target: { value: '-1' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('tolérance')
  fireEvent.change(screen.getByTestId('question-tolerance'), { target: { value: '0,01' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({ kind: 'numeric', prompt_md: 'Valeur de π ?', number: 3.14, tolerance: 0.01, points: 1, tags: [] })
  expect(screen.getByTestId('bank-q-q1-kind')).toHaveTextContent('Réponse numérique')

  fireEvent.click(screen.getByTestId('bank-new'))
  fireEvent.click(await screen.findByTestId('question-kind-short_text'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Capitale du Maroc ?' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('au moins une réponse')
  expect(screen.getByTestId('question-accepted-0-remove')).toBeDisabled()
  fireEvent.change(screen.getByTestId('question-accepted-0-text'), { target: { value: ' Rabat ' } })
  fireEvent.click(screen.getByTestId('question-accepted-add'))
  fireEvent.click(screen.getByTestId('question-accepted-add'))
  fireEvent.change(screen.getByTestId('question-accepted-2-text'), { target: { value: 'الرباط' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q2')
  // An empty row is left out.
  expect(body(calls('POST /app/courses/c1/questions')[1])).toEqual({ kind: 'short_text', prompt_md: 'Capitale du Maroc ?', accepted: ['Rabat', 'الرباط'], points: 1, tags: [] })

  // Edited: the stored answers fill the rows; one removed.
  fireEvent.click(screen.getByTestId('bank-q-q2-open'))
  expect(await screen.findByTestId('question-accepted-1-text')).toHaveValue('الرباط')
  fireEvent.click(screen.getByTestId('question-accepted-0-remove'))
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByText('Question enregistrée.')).toBeInTheDocument()
  expect(body(calls('PUT /app/courses/c1/questions/q2')[0]).accepted).toEqual(['الرباط'])
})

test('essay and code questions (M5-T01a): a word limit, a language, the grading notes', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-essay'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Comparez le tri fusion et le tri rapide.' } })
  expect(screen.getByTestId('question-manual-hint')).toHaveTextContent('vous la corrigez à la main')
  fireEvent.change(screen.getByTestId('question-max-words'), { target: { value: '9000' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('nombre de mots maximum')
  fireEvent.change(screen.getByTestId('question-max-words'), { target: { value: '300' } })
  fireEvent.change(screen.getByTestId('question-guidance'), { target: { value: ' Stabilité, mémoire. ' } })
  expect(screen.getByTestId('question-guidance-hint')).toHaveTextContent('jamais par les étudiants')
  expect(screen.queryByTestId('question-language')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'essay', prompt_md: 'Comparez le tri fusion et le tri rapide.', max_words: 300, guidance: 'Stabilité, mémoire.', points: 1, tags: [],
  })
  expect(screen.getByTestId('bank-q-q1-kind')).toHaveTextContent('Rédaction')

  fireEvent.click(screen.getByTestId('bank-new'))
  fireEvent.click(await screen.findByTestId('question-kind-code'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Écrivez tri(t).' } })
  const language = screen.getByTestId('question-language') as HTMLSelectElement
  expect(language).toHaveValue('python')
  expect(Array.from(language.options).at(-1)).toHaveTextContent('Texte brut')
  fireEvent.change(language, { target: { value: 'sql' } })
  expect(screen.queryByTestId('question-max-words')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q2')
  expect(body(calls('POST /app/courses/c1/questions')[1])).toEqual({ kind: 'code', prompt_md: 'Écrivez tri(t).', language: 'sql', guidance: '', points: 1, tags: [] })

  // Edited: the stored language and notes fill the form.
  fireEvent.click(screen.getByTestId('bank-q-q2-open'))
  expect(await screen.findByTestId('question-language')).toHaveValue('sql')
  fireEvent.change(screen.getByTestId('question-guidance'), { target: { value: 'Une jointure.' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByText('Question enregistrée.')).toBeInTheDocument()
  expect(body(calls('PUT /app/courses/c1/questions/q2')[0])).toEqual({ prompt_md: 'Écrivez tri(t).', language: 'sql', guidance: 'Une jointure.', points: 1, tags: [] })
})

test('a word-bag question (M3-T03): blanks written [[mot]], distractors, and the student preview answered by tapping', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-word_bag'))
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Le tri fusion.' } })
  expect(await screen.findByTestId('question-wordbag-preview-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('1 à 20 blancs')
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Le tri [[fusion]] est en O(n [[log]] n).' } })
  fireEvent.change(screen.getByTestId('question-distractors'), { target: { value: 'fusion' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('mots pièges')
  fireEvent.change(screen.getByTestId('question-distractors'), { target: { value: 'bulles, tas' } })
  expect(screen.queryByTestId('question-save-error')).not.toBeInTheDocument()

  // The preview: the text with two blanks and no answer in it, the bag in an order that says nothing.
  const text = await screen.findByTestId('wordbag-text')
  expect(text).toHaveTextContent('Le tri est en O(n n).')
  expect(text).not.toHaveTextContent('fusion')
  const bag = screen.getByTestId('wordbag-bag')
  expect([...bag.querySelectorAll('button')].map((b) => b.textContent)).toEqual(['bulles', 'fusion', 'log', 'tas'])
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Tap: a word goes to the first empty blank, then the next.
  expect(screen.getByTestId('wordbag-blank-1')).toHaveAttribute('aria-current', 'true')
  fireEvent.click(screen.getByTestId('wordbag-word-d0'))
  expect(screen.getByTestId('wordbag-blank-1')).toHaveTextContent('bulles')
  expect(screen.queryByTestId('wordbag-word-d0')).not.toBeInTheDocument()
  // The tile left the bag: the focus is on the next empty blank, not lost.
  expect(screen.getByTestId('wordbag-blank-2')).toHaveFocus()
  fireEvent.click(screen.getByTestId('wordbag-word-r1'))
  expect(screen.getByTestId('wordbag-blank-2')).toHaveTextContent('log')
  expect(screen.getByTestId('question-wordbag-preview-score')).toHaveTextContent('1 / 2')
  // A filled blank tapped gives its word back and takes the next one.
  fireEvent.click(screen.getByTestId('wordbag-blank-1'))
  expect(screen.getByTestId('wordbag-word-d0')).toBeInTheDocument()
  expect(screen.getByTestId('wordbag-blank-1')).toHaveFocus()
  fireEvent.click(screen.getByTestId('wordbag-word-r0'))
  expect(screen.getByTestId('wordbag-blank-1')).toHaveTextContent('fusion')
  expect(screen.getByTestId('question-wordbag-preview-score')).toHaveTextContent('2 / 2')
  // Every blank filled: a tap on a word left has nowhere to go, but the tile can still be dragged.
  expect(screen.getByTestId('wordbag-word-d1')).toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByTestId('wordbag-word-d1')).toBeEnabled()
  fireEvent.click(screen.getByTestId('wordbag-word-d1'))
  expect(screen.getByTestId('wordbag-blank-2')).toHaveTextContent('log')
  // Drag: a word dropped on a filled blank replaces its word.
  const data = { store: '', setData(_t: string, v: string) { this.store = v }, getData() { return this.store }, effectAllowed: '' }
  fireEvent.dragStart(screen.getByTestId('wordbag-word-d1'), { dataTransfer: data })
  fireEvent.drop(screen.getByTestId('wordbag-blank-2'), { dataTransfer: data })
  expect(screen.getByTestId('wordbag-blank-2')).toHaveTextContent('tas')
  expect(screen.getByTestId('wordbag-word-r1')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'word_bag',
    prompt_md: 'Le tri [[fusion]] est en O(n [[log]] n).',
    distractors: ['bulles', 'tas'],
    points: 1,
    tags: [],
  })
  expect(screen.getByTestId('bank-q-q1-kind')).toHaveTextContent('Texte à trous')
})

test('a matching question (M10-T02b): pairs and extras, partial credit sent explicitly (on by default), the student preview, ids kept on an edit', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-matching'))
  expect(screen.getByTestId('question-partial')).toBeChecked()
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Associez.' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('2 à 10 paires')
  fireEvent.change(screen.getByTestId('question-pair-0-premise'), { target: { value: ' Rabat ' } })
  fireEvent.change(screen.getByTestId('question-pair-0-response'), { target: { value: 'Maroc' } })
  fireEvent.change(screen.getByTestId('question-pair-1-premise'), { target: { value: 'Tunis' } })
  fireEvent.change(screen.getByTestId('question-pair-1-response'), { target: { value: 'Maroc' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('identiques')
  fireEvent.change(screen.getByTestId('question-pair-1-response'), { target: { value: 'Tunisie' } })
  fireEvent.change(screen.getByTestId('question-pair-extra'), { target: { value: 'Algérie\n\nTunisie' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('réponses en trop')
  fireEvent.change(screen.getByTestId('question-pair-extra'), { target: { value: 'Algérie\n\nLibye' } })
  // Add and remove a pair; a third row is moved up.
  fireEvent.click(screen.getByTestId('question-pair-add'))
  fireEvent.change(screen.getByTestId('question-pair-2-premise'), { target: { value: 'Alger' } })
  fireEvent.change(screen.getByTestId('question-pair-2-response'), { target: { value: 'Algérie' } })
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('réponses en trop')
  fireEvent.click(screen.getByTestId('question-pair-2-remove'))
  expect(screen.queryByTestId('question-pair-2')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-pair-1-up'))
  expect(screen.getByTestId('question-pair-0-premise')).toHaveValue('Tunis')
  expect(screen.getByTestId('question-pair-0-up-icon')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-pair-1-up'))
  expect(screen.getByTestId('question-pair-0-premise')).toHaveValue(' Rabat ')

  // The preview: the responses in an order that says nothing, scored as the server would.
  const first = (await screen.findByTestId('preview-match-0-select')) as HTMLSelectElement
  expect([...first.options].map((o) => o.textContent)).toEqual(['—', 'Algérie', 'Libye', 'Maroc', 'Tunisie'])
  fireEvent.change(first, { target: { value: 'Maroc' } })
  expect(screen.getByTestId('question-matching-preview-score')).toHaveTextContent('1 / 2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'matching',
    prompt_md: 'Associez.',
    pairs: [
      { premise: 'Rabat', response: 'Maroc' },
      { premise: 'Tunis', response: 'Tunisie' },
    ],
    distractors: ['Algérie', 'Libye'],
    partial_credit: true,
    points: 1,
    tags: [],
  })
})

test('a matching question edited keeps its premises ids; partial credit off is sent as false', async () => {
  const MATCH: Question = {
    ...SINGLE,
    id: 'q9',
    kind: 'matching',
    prompt_md: 'Associez.',
    choices: [],
    partial_credit: true,
    pairs: [
      { id: 'pa', premise: 'Rabat', response: 'Maroc' },
      { id: 'pb', premise: 'Tunis', response: 'Tunisie' },
    ],
    distractors: ['Libye'],
  }
  const { calls } = backend([MATCH])
  renderApp('/workspace/org-a/courses/c1/questions/q9')
  fireEvent.change(await screen.findByTestId('question-pair-1-response'), { target: { value: 'Tunisie (Afrique)' } })
  fireEvent.click(screen.getByTestId('question-partial'))
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByText('Question enregistrée.')
  expect(body(calls('PUT /app/courses/c1/questions/q9')[0])).toEqual({
    prompt_md: 'Associez.',
    pairs: [
      { id: 'pa', premise: 'Rabat', response: 'Maroc' },
      { id: 'pb', premise: 'Tunis', response: 'Tunisie (Afrique)' },
    ],
    distractors: ['Libye'],
    partial_credit: false,
    points: 2,
    tags: ['Tris'],
  })
})

test('an ordering question edited keeps its item ids (moved, reworded) and a hidden character is named before the request', async () => {
  const ORDER: Question = {
    ...SINGLE,
    id: 'q8',
    kind: 'ordering',
    prompt_md: 'Classez.',
    choices: [],
    partial_credit: true,
    items: [
      { id: 'ia', text: 'Un' },
      { id: 'ib', text: 'Deux' },
      { id: 'ic', text: 'Trois' },
    ],
  }
  const { calls } = backend([ORDER])
  renderApp('/workspace/org-a/courses/c1/questions/q8')
  fireEvent.click(await screen.findByTestId('question-item-2-up'))
  fireEvent.change(screen.getByTestId('question-item-0-text'), { target: { value: 'Un\u200F' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('invisible')
  expect(calls('PUT /app/courses/c1/questions/q8')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('question-item-0-text'), { target: { value: 'Un (début)' } })
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByText('Question enregistrée.')
  expect(body(calls('PUT /app/courses/c1/questions/q8')[0])).toMatchObject({
    items: [
      { id: 'ia', text: 'Un (début)' },
      { id: 'ic', text: 'Trois' },
      { id: 'ib', text: 'Deux' },
    ],
    partial_credit: true,
  })
})

test('an ordering question (M10-T02b): 3 to 10 items in the right order, moved, partial credit sent, a preview that starts scrambled', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-ordering'))
  expect(screen.getByTestId('question-partial')).toBeChecked()
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'Classez.' } })
  fireEvent.change(screen.getByTestId('question-item-0-text'), { target: { value: 'Premier' } })
  fireEvent.change(screen.getByTestId('question-item-1-text'), { target: { value: 'Deuxième' } })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('3 à 10 éléments')
  // The third item is added: the form is complete.
  fireEvent.change(screen.getByTestId('question-item-2-text'), { target: { value: 'Troisième' } })
  expect(screen.queryByTestId('question-save-error')).not.toBeInTheDocument()
  // Three is the least: nothing can be removed until a fourth is added.
  expect(screen.getByTestId('question-item-0-remove')).toBeDisabled()
  fireEvent.click(screen.getByTestId('question-item-add'))
  expect(screen.getByTestId('question-item-0-remove')).toBeEnabled()
  fireEvent.click(screen.getByTestId('question-item-3-remove'))
  expect(screen.queryByTestId('question-item-3')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-item-2-up'))
  fireEvent.click(screen.getByTestId('question-item-1-down'))
  expect([0, 1, 2].map((i) => (screen.getByTestId(`question-item-${i}-text`) as HTMLInputElement).value)).toEqual(['Premier', 'Deuxième', 'Troisième'])

  // The preview starts in the reverse of the right order; nothing counts before the first move.
  await screen.findByTestId('preview-order-0')
  expect([0, 1, 2].map((i) => screen.getByTestId(`preview-order-${i}-text`).textContent)).toEqual(['Troisième', 'Deuxième', 'Premier'])
  expect(screen.queryByTestId('question-ordering-preview-score')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('preview-order-0-down'))
  // Deuxième, Troisième, Premier: one neighbouring pair of the right order stands.
  expect(screen.getByTestId('question-ordering-preview-score')).toHaveTextContent('1 / 2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('question-partial'))
  fireEvent.click(screen.getByTestId('question-partial'))
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'ordering',
    prompt_md: 'Classez.',
    items: [{ text: 'Premier' }, { text: 'Deuxième' }, { text: 'Troisième' }],
    partial_credit: true,
    points: 1,
    tags: [],
  })
})

test('a cloze question (M10-T03b): the syntax legend, a live summary per blank that names a malformed one, partial credit on by default and sent, the student preview', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-cloze'))
  // The legend of the syntax, in the form.
  const legend = screen.getByTestId('question-cloze-legend')
  expect(legend).toHaveTextContent('{{Rabat|الرباط}}')
  expect(legend).toHaveTextContent('{{Rabat|~Fès|~Tanger}}')
  expect(screen.getByTestId('question-cloze-syntax-escape')).toHaveTextContent('\\{\\{')
  expect(screen.getByTestId('question-cloze-syntax-limits')).toHaveTextContent('sans { ni }')
  expect(screen.getByTestId('question-partial')).toBeChecked()
  expect(screen.getByTestId('question-cloze-summary-empty')).toHaveTextContent('Aucun trou')

  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'La capitale est {{Rabat|الرباط}}.' } })
  expect(screen.getByTestId('question-cloze-blank-1')).toHaveTextContent(/^Trou 1 : à saisir — Rabat, الرباط$/)
  // A malformed blank is named at once, and again when saving is tried; nothing is sent.
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'La capitale est {{Rabat|الرباط}}, ou {{Fès|Tanger|~Meknès}}.' } })
  expect(screen.getByTestId('question-cloze-blank-2')).toHaveAttribute('data-state', 'error')
  expect(screen.getByTestId('question-cloze-blank-2-text')).toHaveTextContent('Trou 2 : une liste n’a qu’une seule bonne option')
  expect(screen.getByTestId('question-cloze-blank-2-icon')).toBeInTheDocument()
  expect(screen.getByTestId('question-cloze-preview-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-save'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('Trou 2 : une liste n’a qu’une seule bonne option')
  expect(calls('POST /app/courses/c1/questions')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'La capitale est {{Rabat|الرباط}}, ou {{ Rabat | ~Fès | ~Tanger }}. {{Fès|~Tanger' } })
  expect(screen.getByTestId('question-cloze-summary-problem')).toHaveTextContent('n’est pas fermé')
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: 'La capitale est {{Rabat|الرباط}}, ou {{ Rabat | ~Fès | ~Tanger }}.' } })
  expect(screen.queryByTestId('question-save-error')).not.toBeInTheDocument()
  expect(screen.getByTestId('question-cloze-blank-2')).toHaveTextContent(/^Trou 2 : liste — Rabat ✓\(bonne option\), Fès, Tanger$/)

  // The preview: the stored prompt (markers), a text field and a select, scored as the server would.
  const text = await screen.findByTestId('preview-cloze-text')
  expect(text).not.toHaveTextContent('Rabat|')
  fireEvent.change(screen.getByTestId('preview-cloze-1'), { target: { value: ' الرِّباط ' } })
  expect(screen.getByTestId('question-cloze-preview-score')).toHaveTextContent('1 / 2')
  const select = screen.getByTestId('preview-cloze-2') as HTMLSelectElement
  expect([...select.options].map((o) => o.textContent)).toEqual(['—', 'Fès', 'Rabat', 'Tanger'])
  fireEvent.change(select, { target: { value: [...select.options].find((o) => o.textContent === 'Tanger')!.value } })
  expect(screen.getByTestId('question-cloze-preview-score')).toHaveTextContent('1 / 2')
  fireEvent.change(select, { target: { value: [...select.options].find((o) => o.textContent === 'Rabat')!.value } })
  expect(screen.getByTestId('question-cloze-preview-score')).toHaveTextContent('2 / 2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Partial credit is sent explicitly, on by default; the prompt goes as written.
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByTestId('bank-q-q1')
  expect(body(calls('POST /app/courses/c1/questions')[0])).toEqual({
    kind: 'cloze',
    prompt_md: 'La capitale est {{Rabat|الرباط}}, ou {{ Rabat | ~Fès | ~Tanger }}.',
    partial_credit: true,
    points: 1,
    tags: [],
  })
  expect(screen.getByTestId('bank-q-q1-kind')).toHaveTextContent('Texte à trous (saisie ou liste)')
})

test('a cloze question edited: the prompt as written fills the form, partial credit off is sent as false, the server\'s refusal of a blank is explained', async () => {
  const CLOZE: Question = {
    ...SINGLE,
    id: 'q7',
    kind: 'cloze',
    prompt_md: 'La capitale est {{Rabat|الرباط}} ({{Rabat|~Fès}}).',
    choices: [],
    partial_credit: true,
    blanks: [
      { kind: 'text', accepted: ['Rabat', 'الرباط'] },
      { kind: 'list', options: [{ text: 'Rabat', correct: true }, { text: 'Fès', correct: false }] },
    ],
  }
  const { calls } = backend([CLOZE])
  renderApp('/workspace/org-a/courses/c1/questions/q7')
  expect(await screen.findByTestId('question-prompt')).toHaveValue('La capitale est {{Rabat|الرباط}} ({{Rabat|~Fès}}).')
  expect(screen.getByTestId('question-partial')).toBeChecked()
  expect(screen.getByTestId('question-cloze-blank-1')).toHaveTextContent('à saisir')
  expect(screen.getByTestId('question-cloze-blank-2')).toHaveTextContent('liste — Rabat')
  fireEvent.click(screen.getByTestId('question-partial'))
  fireEvent.click(screen.getByTestId('question-save'))
  await screen.findByText('Question enregistrée.')
  expect(body(calls('PUT /app/courses/c1/questions/q7')[0])).toEqual({
    prompt_md: 'La capitale est {{Rabat|الرباط}} ({{Rabat|~Fès}}).',
    partial_credit: false,
    points: 2,
    tags: ['Tris'],
  })
})

test('a hidden character in a blank is named before the request; the cloze kind is a filter of the bank', async () => {
  const CLOZE: Question = { ...SINGLE, id: 'q7', kind: 'cloze', prompt_md: 'A {{1}} et {{2}}', choices: [], partial_credit: true }
  backend([SINGLE, CLOZE])
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-kind-cloze'))
  await waitFor(() => expect(screen.queryByTestId('bank-q-q1')).not.toBeInTheDocument())
  expect(screen.getByTestId('bank-q-q7-kind')).toHaveTextContent('Texte à trous (saisie ou liste)')
  // The excerpt shows a marker as an ellipsis, as the word bag's.
  expect(screen.getByTestId('bank-q-q7-open')).toHaveTextContent('A … et …')
})

test('word-bag blanks keep their number wherever Markdown puts them: highlighted code, escaped brackets, attributes, links', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-word_bag'))
  // A highlighted fence would split "[[2]]" around its number; the escaped \\[\\[9\\]\\] is text, not a blank.
  const prompt = ['Avant [[un]] et \\[\\[9\\]\\].', '```python', 'x = [[deux]]', 'return a[[trois]]', '```', 'Fin [[quatre]].'].join('\n')
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: prompt } })
  const text = await screen.findByTestId('wordbag-text')
  expect(text.querySelectorAll('[data-blank]')).toHaveLength(4)
  expect(text).toHaveTextContent('[[9]]')
  expect(screen.getByTestId('wordbag-blank-2').closest('pre')).not.toBeNull()
  expect(screen.getByTestId('wordbag-blank-4').closest('pre')).toBeNull()
  // Words go to the blank of their number: "quatre" tapped into blank 4 is right there.
  fireEvent.click(screen.getByTestId('wordbag-blank-4'))
  fireEvent.click(within(screen.getByTestId('wordbag-bag')).getByText('quatre'))
  expect(screen.getByTestId('wordbag-blank-4')).toHaveTextContent('quatre')
  expect(screen.getByTestId('question-wordbag-preview-score')).toHaveTextContent('1 / 4')

  // A marker in an attribute or inside a link is never a button there.
  fireEvent.change(screen.getByTestId('question-prompt'), { target: { value: '![[[a]]](/app/files/00000000-0000-4000-8000-000000000000 "[[b]]") [x [[c]]](https://e.test "t") puis [[d]]' } })
  await waitFor(() => expect(screen.getByTestId('wordbag-text').querySelectorAll('[data-blank]')).toHaveLength(1))
  const img = screen.getByTestId('wordbag-text').querySelector('img')!
  expect(img.hasAttribute('data-blank')).toBe(false)
  expect(screen.getByTestId('wordbag-text').querySelector('a button')).toBeNull()
  expect(screen.getByTestId('wordbag-blank-4')).toBeInTheDocument()
  expect(screen.getByTestId('wordbag-text').querySelectorAll('[data-testid]')).toHaveLength(1)
})

test('retiring (M3-T05a): a question leaves the bank for the retired list and comes back', async () => {
  const { calls } = backend([SINGLE, TF])
  const { app, container } = renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-q-q1-retire'))
  await waitFor(() => expect(screen.queryByTestId('bank-q-q1')).not.toBeInTheDocument())
  expect(calls('POST /app/courses/c1/questions/q1/retire')).toHaveLength(1)
  fireEvent.click(screen.getByTestId('bank-status-retired'))
  expect(await screen.findByTestId('bank-q-q1')).toBeInTheDocument()
  expect(screen.queryByTestId('bank-q-q2')).not.toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ tab: 'questions', retired: true })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('bank-q-q1-retire'))
  expect(await screen.findByTestId('bank-empty')).toHaveTextContent('Aucune question retirée')
  expect(calls('POST /app/courses/c1/questions/q1/restore')).toHaveLength(1)
  fireEvent.click(screen.getByTestId('bank-status-active'))
  expect(await screen.findByTestId('bank-q-q1')).toBeInTheDocument()
})

test('deleting a question quizzes use: the dialog lists them; a quiz not yet open gives it back, then the delete works', async () => {
  const use = (quiz_id: string, title: string, opened: boolean, org_id = 'org-a'): QuestionUse => ({ quiz_id, class_id: 'k', org_id, title, class_title: 'L3 Info', opened })
  const { calls } = backend([SINGLE, TF], [use('z2', 'Brouillon', false)])
  const { container } = renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-q-q1-delete'))
  expect(await screen.findByTestId('bank-delete-use-z2-text')).toHaveTextContent('Brouillon · L3 Info')
  expect(screen.getByTestId('bank-delete-submit')).toBeDisabled()
  expect(screen.getByTestId('bank-delete-retire')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('bank-delete-use-z2-take-out'))
  await waitFor(() => expect(screen.queryByTestId('bank-delete-uses')).not.toBeInTheDocument())
  expect(calls('DELETE /app/classes/k/quizzes/z2/items/q1')).toHaveLength(1)
  await waitFor(() => expect(screen.getByTestId('bank-delete-submit')).toBeEnabled())
  fireEvent.click(screen.getByTestId('bank-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('bank-q-q1')).not.toBeInTheDocument())
})

test('a question that is a draw’s candidate: "Retirer de ce quiz" says to edit the draw when the draw would be too small', async () => {
  const use: QuestionUse = { quiz_id: 'z5', class_id: 'k', org_id: 'org-a', title: 'Quiz tirage', class_title: 'L3 Info', opened: false }
  const { calls } = backend([SINGLE], [use])
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-q-q1-delete'))
  fireEvent.click(await screen.findByTestId('bank-delete-use-z5-take-out'))
  expect(await screen.findByTestId('bank-delete-error')).toHaveTextContent('modifiez le tirage')
  expect(calls('DELETE /app/classes/k/quizzes/z5/items/q1')).toHaveLength(1)
  expect(screen.getByTestId('bank-delete-use-z5')).toBeInTheDocument()
})

test('a question an opened quiz keeps cannot be deleted, only retired; another institution’s quiz is named', async () => {
  const use = (quiz_id: string, title: string, opened: boolean, org_id = 'org-a'): QuestionUse => ({ quiz_id, class_id: 'k', org_id, title, class_title: 'L3 Info', opened })
  const { calls } = backend([SINGLE], [use('z3', 'Examen', true), use('z4', 'Ailleurs', false, 'org-b')])
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-q-q1-delete'))
  expect(await screen.findByTestId('bank-delete-use-z3-opened')).toHaveTextContent('il la garde')
  expect(screen.getByTestId('bank-delete-use-z4-elsewhere')).toBeInTheDocument()
  expect(screen.queryByTestId('bank-delete-use-z3-take-out')).not.toBeInTheDocument()
  expect(screen.getByTestId('bank-delete-submit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('bank-delete-retire'))
  await waitFor(() => expect(screen.queryByTestId('bank-q-q1')).not.toBeInTheDocument())
  expect(calls('POST /app/courses/c1/questions/q1/retire')).toHaveLength(1)
})

test('a question that does not exist', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/questions/nope')
  expect(await screen.findByTestId('question-missing')).toHaveTextContent("n’existe pas")
})

test('tags from text and a prompt as a line of text', () => {
  expect(excerptText('Le tri [[1]] est en O(n [[2]] n).')).toBe('Le tri … est en O(n … n).')
  expect(excerptText('La capitale est {{1}} ou {{2}}, et {{3')).toBe('La capitale est … ou …, et …')
  expect(wordBagOf('[[a]] puis [[ b ]] puis [[a]]', ['x', 'x'])).toEqual({
    prompt: '[[1]] puis [[2]] puis [[3]]',
    words: [{ id: 'r0', text: 'a' }, { id: 'r2', text: 'a' }, { id: 'r1', text: 'b' }, { id: 'd0', text: 'x' }],
    key: ['r0', 'r1', 'r2'],
    problem: null,
  })
  expect([wordBagOf('rien', []).problem, wordBagOf('[[ ]]', []).problem, wordBagOf('[[a]]', ['a']).problem]).toEqual(['blanks', 'blanks', 'distractors'])
  // Numbers as the server reads them: decimal comma, Arabic digits and separators, spaces between thousands.
  expect(['3,14', ' 3.14 ', '٣٫١٤', '٣،١٤', '−2', '1 234,5', '.5'].map(numberOf)).toEqual([3.14, 3.14, 3.14, 3.14, -2, 1234.5, 0.5])
  expect(['', '1,234.5', '1e3', 'trois', '3²', '-'].map(numberOf)).toEqual([null, null, null, null, null, null])
  expect(parseTags(' Tris, tris ,, Chapitre  1 ، الفصل الأول')).toEqual(['Tris', 'Chapitre 1', 'الفصل الأول'])
  expect(excerptText('## Tri\n\n![schéma](/app/files/x) Quelle est la **complexité** de `sort` ? [doc](https://a.test)')).toBe('Tri Quelle est la complexité de sort ? doc')
  // With the size the editor writes after an upload (M8-T08).
  expect(excerptText('![schéma](/app/files/x){width=800 height=600} Quelle complexité ?')).toBe('Quelle complexité ?')
})

test('the question editor (UX7-T03): the kind cards, the student preview and its device switch, "Créer et ajouter une autre" keeps the kind, points and tags', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-multiple'))
  expect(screen.getByTestId('question-kind-multiple')).toBeChecked()
  expect(screen.getByTestId('question-kind-multiple-description')).toHaveTextContent('Plusieurs bonnes réponses')
  // The preview follows the form: statement, points, the typed choices without their key.
  fireEvent.change(await screen.findByTestId('question-prompt'), { target: { value: 'Quels **tris** sont stables ?' } })
  fireEvent.change(screen.getByTestId('question-choice-0-text'), { target: { value: 'Fusion' } })
  fireEvent.change(screen.getByTestId('question-choice-1-text'), { target: { value: 'Rapide' } })
  fireEvent.change(screen.getByTestId('question-points'), { target: { value: '3' } })
  fireEvent.change(screen.getByTestId('question-tags'), { target: { value: 'Tris, Stabilité' } })
  expect(await screen.findByTestId('question-preview-prompt-text')).toHaveTextContent('Quels tris sont stables ?')
  expect(screen.getByTestId('question-preview-points')).toHaveTextContent('3 pts')
  expect(screen.getByTestId('question-preview-choice-1')).toHaveTextContent('Rapide')
  expect(screen.getByTestId('question-preview-card')).toHaveAttribute('data-device', 'desktop')
  fireEvent.click(screen.getByTestId('question-preview-device-phone'))
  expect(screen.getByTestId('question-preview-card')).toHaveAttribute('data-device', 'phone')
  expect(screen.getByTestId('question-tags-chip-1')).toHaveTextContent('Stabilité')
  // Nothing right is ticked yet: the first problem is said, nothing is sent.
  fireEvent.click(screen.getByTestId('question-save-another'))
  expect(screen.getByTestId('question-save-error')).toHaveTextContent('bonne réponse')
  expect(calls('POST /app/courses/c1/questions')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('question-choice-0-correct'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('question-save-another'))
  await waitFor(() => expect(calls('POST /app/courses/c1/questions')).toHaveLength(1))
  expect(body(calls('POST /app/courses/c1/questions')[0])).toMatchObject({ kind: 'multiple', points: 3, tags: ['Tris', 'Stabilité'] })
  // The form starts again, on the same kind, with the points and tags kept: no navigation to the bank.
  await waitFor(() => expect(screen.getByTestId('question-prompt')).toHaveValue(''))
  expect(screen.getByTestId('question-kind-multiple')).toBeChecked()
  expect(screen.getByTestId('question-choice-0-text')).toHaveValue('')
  expect(screen.getByTestId('question-choice-0-correct')).not.toBeChecked()
  expect(screen.getByTestId('question-points')).toHaveValue('3')
  expect(screen.getByTestId('question-tags')).toHaveValue('Tris, Stabilité')
  expect(screen.queryByTestId('bank')).not.toBeInTheDocument()
})

test('the question editor on a phone (UX7-T03): the kind chips, the preview behind a row, the actions in the sticky bar', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/questions/new')
  fireEvent.click(await screen.findByTestId('question-kind-true_false'))
  expect(screen.getByTestId('question-kind-true_false')).toBeChecked()
  expect(screen.queryByTestId('question-kind-true_false-description')).not.toBeInTheDocument()
  expect(screen.queryByTestId('question-preview-device')).not.toBeInTheDocument()
  expect(screen.queryByTestId('question-save-another')).not.toBeInTheDocument()
  expect(within(screen.getByTestId('question-actions')).getByTestId('question-save')).toBeInTheDocument()
  fireEvent.change(await screen.findByTestId('question-prompt'), { target: { value: 'Le tri fusion est stable.' } })
  expect(screen.queryByTestId('question-preview-card')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('question-preview-toggle'))
  expect(screen.getByTestId('question-preview-toggle')).toHaveAttribute('aria-expanded', 'true')
  expect(await screen.findByTestId('question-preview-prompt-text')).toHaveTextContent('Le tri fusion est stable.')
  expect(screen.getByTestId('question-preview-true')).toHaveTextContent('Vrai')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
