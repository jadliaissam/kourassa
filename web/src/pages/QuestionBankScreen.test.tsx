import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The question bank screen (UX7-T02; QuestionBank, MQuestionBank): the counts
// of UX7-T01s as kind and tag filters, the never-used view, the uses in each
// row, paging, on a desktop (sidebar) and on a phone (chips).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const row = (id: string, kind: string, excerpt: string, tags: string[], quizzes: number) => ({
  id,
  kind,
  excerpt,
  points: 1,
  tags,
  updated_at: '2026-11-10T10:00:00Z',
  retired_at: null,
  uses: { quizzes, last_used_at: quizzes ? '2027-01-10T08:00:00Z' : null },
})
const COUNTS = {
  total: 24,
  active: 24,
  retired: 2,
  kinds: { single: 5, code: 2 },
  untagged: 4,
  never_used: 3,
  tags: [
    { tag: 'Complexité', count: 6 },
    { tag: 'Tris', count: 9 },
  ],
}

function backend() {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c1/questions': (_init, url) => {
        if (url.searchParams.get('cursor')) return json(200, { questions: [row('q9', 'single', 'Page deux', [], 0)], tags: [] })
        if (url.searchParams.get('unused')) return json(200, { questions: [row('q3', 'single', 'Jamais vue', [], 0)], tags: ['Complexité', 'Tris'], counts: COUNTS })
        return json(200, {
          questions: [row('q1', 'code', 'Écrivez `maximum(t)`', ['Tris'], 1), row('q2', 'single', 'Quelle pile ?', [], 3), row('q3', 'single', 'Jamais vue', [], 0)],
          tags: ['Complexité', 'Tris'],
          counts: COUNTS,
          next: 'c2',
        })
      },
    },
  })
}

describe('desktop', () => {
  stubDesktopViewport()

  test('the sidebar counts types and tags; a type, a tag, "sans étiquette" and "jamais utilisées" filter the list and the address', async () => {
    const { calls } = backend()
    const { app, container } = renderApp('/workspace/org-a/courses/c1?tab=questions')
    expect(await screen.findByTestId('bank-q-q1')).toBeInTheDocument()
    expect(screen.getByTestId('bank-kind-all-count')).toHaveTextContent('24')
    expect(screen.getByTestId('bank-kind-single-count')).toHaveTextContent('5')
    expect(screen.getByTestId('bank-kind-code-count')).toHaveTextContent('2')
    // Only the kinds the bank holds.
    expect(screen.queryByTestId('bank-kind-essay')).not.toBeInTheDocument()
    expect(screen.getByTestId('bank-tag-1-count')).toHaveTextContent('9')
    expect(screen.getByTestId('bank-tag-none-count')).toHaveTextContent('4')
    expect(screen.getByTestId('bank-status-active-count')).toHaveTextContent('24')
    expect(screen.getByTestId('bank-status-retired-count')).toHaveTextContent('2')
    expect(screen.getByTestId('bank-status-unused-count')).toHaveTextContent('3')
    // Uses per row: a count of quizzes, never a date.
    expect(screen.getByTestId('bank-q-q1-uses')).toHaveTextContent('1 quiz')
    expect(screen.getByTestId('bank-q-q2-uses')).toHaveTextContent('3 quiz')
    expect(screen.getByTestId('bank-q-q3-uses')).toHaveTextContent('Non utilisée')
    expect(container.textContent).not.toMatch(/2027|janv/)
    // 3 of 24 loaded.
    expect(screen.getByTestId('bank-shown')).toHaveTextContent('3 sur 24')

    fireEvent.click(screen.getByTestId('bank-tag-none'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'questions', untagged: true }))
    expect(calls('GET /app/courses/c1/questions').some(([u]) => String(u).includes('untagged=1'))).toBe(true)
    // A tag leaves "sans étiquette" (they match nothing together).
    fireEvent.click(screen.getByTestId('bank-tag-1'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'questions', tag: 'Tris' }))
    fireEvent.click(screen.getByTestId('bank-kind-code'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'questions', tag: 'Tris', kind: 'code' }))
    // The counts do not move while the list is filtered.
    expect(screen.getByTestId('bank-kind-single-count')).toHaveTextContent('5')

    fireEvent.click(screen.getByTestId('bank-status-unused'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'questions', kind: 'code', unused: true }))
    expect(calls('GET /app/courses/c1/questions').some(([u]) => String(u).includes('unused=1') && String(u).includes('kind=code'))).toBe(true)
    expect(screen.getByTestId('bank-status-unused')).toHaveAttribute('aria-pressed', 'true')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('"Afficher plus" adds the next page (counts only on the first)', async () => {
    backend()
    renderApp('/workspace/org-a/courses/c1?tab=questions')
    fireEvent.click(await screen.findByTestId('bank-load-more'))
    expect(await screen.findByTestId('bank-q-q9')).toBeInTheDocument()
    expect(screen.getByTestId('bank-kind-single-count')).toHaveTextContent('5')
    expect(screen.queryByTestId('bank-load-more')).not.toBeInTheDocument()
  })
})

describe('phone', () => {
  test('chips for status, types and tags; the list rows carry the uses; one button makes a question', async () => {
    backend()
    const { app, container } = renderApp('/workspace/org-a/courses/c1?tab=questions')
    expect(await screen.findByTestId('bank-q-q1')).toBeInTheDocument()
    expect(screen.queryByTestId('bank-types-title')).not.toBeInTheDocument()
    expect(screen.getByTestId('bank-heading')).toHaveTextContent('24 actives')
    expect(within(screen.getByTestId('bank-kinds')).getByTestId('bank-kind-code')).toHaveTextContent('Code 2')
    expect(screen.getByTestId('bank-q-q2-meta')).toHaveTextContent('Choix unique · 1 pt · 3 quiz')
    expect(screen.getByTestId('bank-new')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('bank-kind-code'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'questions', kind: 'code' }))
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })
})
