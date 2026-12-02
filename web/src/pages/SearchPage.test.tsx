import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import type { Account } from '../auth/session'
import type { SearchResult } from '../app/search-api'
import { recentsKey } from '../app/search-recents'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { DESKTOP_QUERY } from '../ui/useIsPhone'

// The search page (UX1-T02): the phone's full-screen search, and the same page
// inside the shell from 768px.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const T = 'search-page'
const RESULT: SearchResult = {
  q: 'salma',
  students: [{ id: 'm1', name: 'Salma Bennani', alt_name: 'سلمى بناني', email: 'salma@etu.test', institutional_id: null, class_id: 'k1', class_title: 'L3 Info', class_archived: true }],
  assignments: [],
  quizzes: [],
  labs: [],
  materials: [],
  classes: [{ id: 'k1', title: 'Salma 2026', archived: false, course_title: 'Algo' }],
}

function screenIs(kind: 'desktop' | 'phone') {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: kind === 'desktop' && query === DESKTOP_QUERY, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}
afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

function setup(kind: 'desktop' | 'phone', search: () => Response = () => json(200, RESULT)) {
  screenIs(kind)
  const api = fakeApi({ account: PROF, routes: { 'GET /app/orgs/org-a/search': search } })
  return { ...api, ...renderApp('/workspace/org-a/search') }
}

const field = () => screen.getByTestId(`${T}-input`) as HTMLInputElement
const type = (v: string) => fireEvent.change(field(), { target: { value: v } })

test('phone: a full-screen field that has the focus, a cancel link, no bottom nav or key hint', async () => {
  const { container } = setup('phone')
  const input = await screen.findByTestId(`${T}-input`)
  expect(input).toHaveFocus()
  expect(input).toHaveAttribute('role', 'combobox')
  expect(input).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByTestId(`${T}-cancel`)).toHaveTextContent('Annuler')
  expect(screen.getByTestId(`${T}-title`)).toHaveTextContent('Rechercher')
  expect(screen.queryByTestId(`${T}-input-shortcut`)).not.toBeInTheDocument()
  expect(screen.queryByTestId('prof-shell-tabbar')).not.toBeInTheDocument()
  // Nothing typed: the hint.
  expect(screen.getByTestId(`${T}-hint`)).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('phone: the groups are rows, the keys and the states are the header\'s; opening a hit goes to its page', async () => {
  const { app } = setup('phone')
  await screen.findByTestId(`${T}-input`)
  type('salma')
  expect(await screen.findByTestId(`${T}-group-students`)).toBeInTheDocument()
  expect(screen.getByRole('group', { name: /Étudiants · 1/ })).toBeInTheDocument()
  expect(screen.getByTestId(`${T}-hit-students-m1-row-meta`)).toHaveTextContent('salma@etu.test')
  // A student of an archived class says so.
  expect(screen.getByTestId(`${T}-hit-students-m1-pill`)).toHaveTextContent('Classe archivée')
  expect(screen.getByTestId(`${T}-hit-classes-k1-row-meta`)).toHaveTextContent('Algo')
  expect(field()).toHaveAttribute('aria-activedescendant', screen.getAllByRole('option')[0]!.id)
  fireEvent.keyDown(field(), { key: 'ArrowDown' })
  expect(screen.getByTestId(`${T}-hit-classes-k1`)).toHaveAttribute('aria-selected', 'true')
  await waitFor(() => expect(screen.getByTestId(`${T}-results`)).not.toHaveAttribute('aria-busy'))
  fireEvent.click(screen.getByTestId(`${T}-hit-students-m1`))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a/classes/k1/students/m1'))
  expect(JSON.parse(localStorage.getItem(recentsKey(PROF.id))!)).toEqual(['salma'])
})

test('phone: the recent searches show under the empty field; the clear button empties it and keeps the focus', async () => {
  localStorage.setItem(recentsKey(PROF.id), JSON.stringify(['salma', 'tri']))
  setup('phone')
  await screen.findByTestId(`${T}-input`)
  expect(screen.getByTestId(`${T}-recent`)).toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${T}-recent-0`))
  expect(field()).toHaveValue('salma')
  expect(await screen.findByTestId(`${T}-group-students`)).toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${T}-input-clear`))
  expect(field()).toHaveValue('')
  expect(field()).toHaveFocus()
  expect(screen.getByTestId(`${T}-recent`)).toBeInTheDocument()
})

test('phone: no results and an error with its retry', async () => {
  let mode: 'empty' | 'error' = 'error'
  setup('phone', () => (mode === 'error' ? apiError(500, 'internal') : json(200, { ...RESULT, q: 'zzz', students: [], classes: [] })))
  await screen.findByTestId(`${T}-input`)
  type('zzz')
  expect(await screen.findByTestId(`${T}-error`)).toBeInTheDocument()
  mode = 'empty'
  fireEvent.click(screen.getByTestId(`${T}-retry`))
  expect(await screen.findByTestId(`${T}-empty-title`)).toHaveTextContent('Aucun résultat pour « zzz »')
})

test('phone: Annuler goes back to the page it was opened from', async () => {
  const { app } = setup('phone')
  await app.router.navigate({ to: '/workspace/$orgId', params: { orgId: 'org-a' } })
  await app.router.navigate({ to: '/workspace/$orgId/search', params: { orgId: 'org-a' } })
  fireEvent.click(await screen.findByTestId(`${T}-cancel`))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a'))
})

test('desktop: the same page opens inside the shell, with its header', async () => {
  setup('desktop')
  expect(await screen.findByTestId('prof-shell')).toBeInTheDocument()
  expect(screen.getByTestId(`${T}-header-title`)).toHaveTextContent('Rechercher')
  expect(screen.queryByTestId(`${T}-cancel`)).not.toBeInTheDocument()
  expect(screen.getByTestId('prof-shell-topbar-search-input')).toBeInTheDocument()
  type('salma')
  expect(await screen.findByTestId(`${T}-group-students`)).toBeInTheDocument()
})
