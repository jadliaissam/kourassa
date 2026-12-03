// Course sharing, the role limits and the copy dialogs (M10-T04c2): what a
// `read`, `copy` or `edit` collaborator is offered on a shared course, and the
// sources the copy dialogs list.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Course, CourseAccess } from '../workspace/courses-api'

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const OWNER = { id: 'p-leila', display_name: 'Leïla Bennani' }

const course = (id: string, title: string, access: CourseAccess = 'owner'): Course => ({
  id,
  title,
  description: '',
  language: 'fr',
  created_at: '',
  updated_at: '',
  access,
  ...(access === 'owner' ? {} : { owner: OWNER }),
  syllabus_md: '# Programme',
})

const SECTION = { id: 's1', parent_id: null, title: 'Intro', items: 1, position: 0, updated_at: '', chapters: [] }
const ITEM = { id: 'i1', section_id: 's1', kind: 'page', title: 'Page 1', url: null, position: 0, updated_at: '', body_md: '# Corps du texte' }
const ROW = { id: 'q1', kind: 'true_false', excerpt: 'Un tas est complet.', points: 1, tags: [], updated_at: '', retired_at: null }
const QUESTION = {
  id: 'q1', kind: 'true_false', prompt_md: 'Un tas est complet.', choices: [], partial_credit: false, value: true, number: null, tolerance: 0,
  accepted: [], distractors: [], pairs: [], items: [], max_words: 0, language: '', guidance: '', retired_at: null, points: 1, tags: [], created_at: '', updated_at: '',
}

/** The course `c1` the caller reaches at `access`, with a section, a page, a question; two other courses, one shared at `copy`, one at `read`. */
function backend(access: CourseAccess) {
  const { calls, fetchMock } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses': (_i, url) =>
        json(200, {
          courses: url.searchParams.get('shared') === '1' ? [course('c3', 'Réseaux', 'copy'), course('c4', 'Systèmes', 'read')] : [course('c1', 'Algo', access), course('c2', 'Bases')],
          next: '',
        }),
      'GET /app/courses/c1': () => json(200, { course: course('c1', 'Algo', access) }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [SECTION] }),
      'GET /app/courses/c1/sections/s1/items': () => json(200, { items: [{ ...ITEM, body_md: undefined }] }),
      'GET /app/courses/c1/sections/s1/releases': () => apiError(403, 'forbidden'),
      'GET /app/courses/c1/items/i1': () => json(200, { item: ITEM }),
      'GET /app/courses/c1/questions': () => json(200, { questions: [ROW], tags: [] }),
      'GET /app/courses/c1/questions/q1': () => json(200, { question: QUESTION }),
      'GET /app/courses/c1/questions/q1/uses': () => apiError(403, 'forbidden'),
      'DELETE /app/courses/c1/questions/q1': () => apiError(409, 'question_in_use'),
      'GET /app/courses/c3/sections': () => json(200, { sections: [{ ...SECTION, id: 'x', title: 'Chapitre partagé' }] }),
      'GET /app/courses/c3/questions': () => json(200, { questions: [{ ...ROW, id: 'sq1', excerpt: 'Question du collègue' }], tags: [] }),
      'POST /app/courses/c1/questions/copy': () =>
        json(200, { questions: [{ source_id: 'sq1', id: 'q9' }], copied: { questions: 1, files: 0 }, skipped: { retired: 0, existing: 0 } }),
    },
  })
  return { calls, fetchMock }
}

const bankTab = async () => fireEvent.click(await screen.findByTestId('course-tabs-tab-questions'))

test('a read collaborator sees the outline, the items and the bank without write controls', async () => {
  const { calls } = backend('read')
  const first = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-item-s1-title')).toHaveTextContent('Intro')
  // The outline: no add forms, no copy, no move/rename.
  for (const id of ['outline-add-section', 'outline-add-section-ghost', 'outline-import', 'outline-copy', 'outline-item-s1-add-chapter', 'outline-item-s1-grip', 'outline-item-s1-rename']) {
    expect(screen.queryByTestId(id)).not.toBeInTheDocument()
  }
  expectEveryElementHasTestId(first.container)
  first.unmount()
  // The section's page: the items are read, not edited.
  const second = renderApp('/workspace/org-a/courses/c1/sections/s1')
  const { container } = second
  expect(await screen.findByTestId('item-i1-open')).toHaveTextContent('Page 1')
  for (const id of ['item-i1-grip', 'item-i1-edit', 'item-i1-delete', 'items-s1-add-page', 'items-s1-add-file', 'chapter-title-input', 'outline-item-s1-delete', 'chapter-add', 'chapter-import']) expect(screen.queryByTestId(id)).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  second.unmount()
  renderApp('/workspace/org-a/courses/c1')

  await bankTab()
  expect(await screen.findByTestId('bank-q-q1')).toHaveTextContent('Un tas est complet.')
  for (const id of ['bank-new', 'bank-copy', 'bank-ai', 'bank-q-q1-retire', 'bank-q-q1-delete']) expect(screen.queryByTestId(id)).not.toBeInTheDocument()
  // Nothing owner-only was asked for.
  expect(calls('GET /app/courses/c1/sections/s1/releases')).toHaveLength(0)
})

test('a copy collaborator has the same limits (copying goes into their own courses)', async () => {
  backend('copy')
  renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-item-s1-title')).toBeInTheDocument()
  expect(screen.queryByTestId('outline-add-section')).not.toBeInTheDocument()
  expect(screen.queryByTestId('outline-copy')).not.toBeInTheDocument()
  await bankTab()
  await screen.findByTestId('bank-q-q1')
  expect(screen.queryByTestId('bank-new')).not.toBeInTheDocument()
  expect(screen.queryByTestId('bank-copy')).not.toBeInTheDocument()
})

test('an edit collaborator edits the outline, the items and the bank, but not the owner-only parts', async () => {
  const { calls } = backend('edit')
  const outline = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-add-section')).toBeInTheDocument()
  expect(screen.queryByTestId('outline-copy')).not.toBeInTheDocument()
  outline.unmount()
  const section = renderApp('/workspace/org-a/courses/c1/sections/s1')
  expect(await screen.findByTestId('chapter-title')).toBeInTheDocument()
  expect(screen.queryByTestId('items-s1-add-copy')).not.toBeInTheDocument()
  expect(await screen.findByTestId('items-s1-add-page')).toBeInTheDocument()
  expect(screen.getByTestId('items-s1-add-link')).toBeInTheDocument()
  // Uploads are the owner's.
  expect(screen.queryByTestId('items-s1-add-file')).not.toBeInTheDocument()
  // Deleting a section: the releases (the owner's classes) are not asked for.
  fireEvent.click(screen.getByTestId('outline-item-s1-delete'))
  await screen.findByTestId('outline-delete')
  expect(calls('GET /app/courses/c1/sections/s1/releases')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('outline-delete-cancel'))
  section.unmount()
  renderApp('/workspace/org-a/courses/c1')
  await bankTab()
  expect(await screen.findByTestId('bank-new')).toBeInTheDocument()
  expect(await screen.findByTestId('bank-q-q1-retire')).toBeInTheDocument()
  expect(screen.queryByTestId('bank-copy')).not.toBeInTheDocument()
  expect(screen.queryByTestId('bank-ai')).not.toBeInTheDocument()

  // Deleting a question: the uses (the owner's quizzes) are not asked for; the server's refusal is explained.
  fireEvent.click(screen.getByTestId('bank-q-q1-delete'))
  const submit = await screen.findByTestId('bank-delete-submit')
  expect(submit).toBeEnabled()
  expect(screen.queryByTestId('bank-delete-loading')).not.toBeInTheDocument()
  fireEvent.click(submit)
  expect(await screen.findByTestId('bank-delete-error')).toHaveTextContent('Un quiz utilise cette question')
  expect(calls('GET /app/courses/c1/questions/q1/uses')).toHaveLength(0)
})

test('a page item: read-only text for a reader, the editor without image upload for an editor', async () => {
  backend('read')
  const { unmount } = renderApp('/workspace/org-a/courses/c1/items/i1')
  expect(await screen.findByTestId('item-rendered')).toHaveTextContent('Corps du texte')
  expect(screen.queryByTestId('item-form')).not.toBeInTheDocument()
  unmount()

  backend('edit')
  renderApp('/workspace/org-a/courses/c1/items/i1')
  expect(await screen.findByTestId('item-body')).toHaveClass('resize-none')
  expect(screen.getByTestId('item-body-preview-pane')).toHaveAttribute('tabindex', '0')
  expect(screen.queryByTestId('item-body-toggle')).not.toBeInTheDocument()
  // Once the course's access is known (until then the caller is taken for the owner).
  await waitFor(() => expect(screen.queryByTestId('item-body-image')).not.toBeInTheDocument())
})

test('a question: fields disabled and no save for a reader; the rubric stays the owner’s', async () => {
  backend('read')
  const { unmount } = renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-form')).toBeInTheDocument()
  expect(screen.getByTestId('question-fields')).toBeDisabled()
  expect(screen.queryByTestId('question-save')).not.toBeInTheDocument()
  unmount()

  backend('edit')
  renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-save')).toBeInTheDocument()
  expect(screen.getByTestId('question-fields')).toBeEnabled()
})

test('copy sections: the courses shared at copy or edit are offered, with their owner; a read share is not', async () => {
  backend('owner')
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('outline-copy'))
  await screen.findByTestId('copy-sections-source')
  expect(await screen.findByTestId('copy-sections-source-option-c2')).toHaveTextContent('Bases')
  expect(screen.getByTestId('copy-sections-source-option-c3')).toHaveTextContent('Réseaux — Leïla Bennani')
  expect(screen.queryByTestId('copy-sections-source-option-c4')).not.toBeInTheDocument()
  expect(screen.queryByTestId('copy-sections-source-option-c1')).not.toBeInTheDocument()
})

test('copy questions: pick a shared source, tick a question, copy; the refusals are explained', async () => {
  const { calls } = backend('owner')
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-copy'))
  fireEvent.change(await screen.findByTestId('copy-questions-source'), { target: { value: 'c3' } })
  expect(await screen.findByTestId('copy-questions-question-sq1-row')).toHaveTextContent('Question du collègue')
  expect(screen.getByTestId('copy-questions-submit')).toBeDisabled()
  expectEveryElementHasTestId(screen.getByTestId('copy-questions'))
  fireEvent.click(screen.getByTestId('copy-questions-question-sq1'))
  fireEvent.click(screen.getByTestId('copy-questions-submit'))
  expect(await screen.findByText('1 question copiée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/courses/c1/questions/copy')[0]![1]!.body))).toEqual({ source_id: 'c3', question_ids: ['sq1'] })
  await waitFor(() => expect(screen.queryByTestId('copy-questions-source')).not.toBeInTheDocument())
})

test('copy questions refused: the source no longer shared, or the role too low', async () => {
  for (const [status, code, text] of [
    [404, 'not_found', "n'existe plus ou n'est plus partagé"],
    [403, 'forbidden', "il faut l'accès « Copie » ou « Modification »"],
  ] as const) {
    fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/courses': (_i, url) => json(200, { courses: url.searchParams.get('shared') === '1' ? [course('c3', 'Réseaux', 'copy')] : [course('c1', 'Algo')], next: '' }),
        'GET /app/courses/c1': () => json(200, { course: course('c1', 'Algo') }),
        'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
        'GET /app/courses/c1/questions': () => json(200, { questions: [], tags: [] }),
        'GET /app/courses/c3/questions': () => json(200, { questions: [{ ...ROW, id: 'sq1', excerpt: 'Q' }], tags: [] }),
        'POST /app/courses/c1/questions/copy': () => apiError(status, code),
      },
    })
    const { unmount } = renderApp('/workspace/org-a/courses/c1?tab=questions')
    fireEvent.click(await screen.findByTestId('bank-copy'))
    fireEvent.change(await screen.findByTestId('copy-questions-source'), { target: { value: 'c3' } })
    fireEvent.click(await screen.findByTestId('copy-questions-question-sq1'))
    fireEvent.click(screen.getByTestId('copy-questions-submit'))
    expect(await screen.findByTestId('copy-questions-error')).toHaveTextContent(text)
    unmount()
  }
})
