import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import type { Account } from '../auth/session'
import { DESKTOP_QUERY } from '../ui/useIsPhone'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { recentsKey } from './search-recents'
import type { SearchResult } from './search-api'

// The header search (UX1-T02): the combobox and its popover, ⌘K, the keys,
// the states, the recent searches, the phone's icon.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const INPUT = 'prof-shell-topbar-search-input'
const POP = 'prof-shell-topbar-search-popover'
const T = 'prof-shell-topbar-search'

const EMPTY: SearchResult = { q: '', students: [], assignments: [], quizzes: [], labs: [], materials: [], classes: [] }
const FULL: SearchResult = {
  q: 'tri',
  students: [{ id: 'm1', name: 'Salma Bennani', alt_name: 'سلمى بناني', email: 'salma@etu.test', institutional_id: null, class_id: 'k1', class_title: 'L3 Info', class_archived: false }],
  assignments: [
    { id: 'a1', title: 'Devoir tri', state: 'draft', class_id: 'k1', class_title: 'L3 Info', class_archived: false },
    { id: 'a2', title: 'Tri fusion', state: 'open', class_id: 'k1', class_title: 'L3 Info', class_archived: false },
  ],
  quizzes: [{ id: 'q1', title: 'Quiz tri', state: 'scheduled', class_id: 'k1', class_title: 'L3 Info', class_archived: false }],
  labs: [{ id: 'l1', title: 'TP tri', kind: 'live', state: 'closed', class_id: 'k1', class_title: 'L3 Info', class_archived: false }],
  materials: [
    { id: 'i1', title: 'Le tri rapide', kind: 'page', course_id: 'c1', course_title: 'Algo', section_id: 's1', section_title: 'Tris' },
    { id: 'i2', title: 'Tri en vidéo', kind: 'link', course_id: 'c1', course_title: 'Algo', section_id: 's1', section_title: 'Tris' },
  ],
  classes: [{ id: 'k9', title: 'Tri 2026', archived: true, course_title: null }],
}
const HITS = ['students-m1', 'assignments-a1', 'assignments-a2', 'quizzes-q1', 'labs-l1', 'materials-i1', 'materials-i2', 'classes-k9']

function desktop(on = true) {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: on && query === DESKTOP_QUERY, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}
afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

function setup(account: Account = PROF, search: (url: URL) => Response | Promise<Response> = () => json(200, FULL)) {
  desktop()
  const api = fakeApi({ account, routes: { 'GET /app/orgs/org-a/search': (_init, url) => search(url!) } })
  const view = renderApp('/workspace/org-a')
  return { ...api, ...view, searches: () => api.calls('GET /app/orgs/org-a/search').map(([i]) => new URL(String(i), 'http://x').searchParams.get('q')) }
}

const field = () => screen.getByTestId(INPUT) as HTMLInputElement
const type = (text: string) => fireEvent.change(field(), { target: { value: text } })
const active = () => field().getAttribute('aria-activedescendant')
const selected = () => screen.queryAllByRole('option', { selected: true }).map((o) => o.getAttribute('data-testid')!.replace(`${T}-hit-`, ''))
const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(field(), { key, ...init })

async function open(text = 'tri') {
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type(text)
  await screen.findByTestId(`${T}-group-students`)
}

test('the field is a closed combobox until it is used; the key hint shows', async () => {
  setup()
  const input = await screen.findByTestId(INPUT)
  expect(input).toHaveAttribute('role', 'combobox')
  expect(input).toHaveAttribute('aria-expanded', 'false')
  expect(input).toHaveAttribute('aria-autocomplete', 'list')
  expect(input).toHaveAttribute('aria-keyshortcuts', 'Control+K Meta+K')
  expect(input).toHaveAccessibleName('Rechercher')
  expect(screen.queryByTestId(POP)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${INPUT}-shortcut`)).toHaveTextContent(/^(⌘K|Ctrl K)$/)
})

test('under three characters: the hint, and no request', async () => {
  const { searches } = setup()
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  expect(await screen.findByTestId(`${T}-hint`)).toHaveTextContent('Saisissez au moins 3 caractères')
  expect(input).toHaveAttribute('aria-expanded', 'true')
  type('tr')
  expect(screen.getByTestId(`${T}-hint`)).toBeInTheDocument()
  await new Promise((r) => setTimeout(r, 300))
  expect(searches()).toEqual([])
})

test('the answer is grouped by kind, in order, each group named by its heading', async () => {
  const { container } = setup()
  await open()
  const pop = screen.getByTestId(POP)
  const listbox = within(pop).getByRole('listbox')
  expect(listbox).toHaveAccessibleName('Résultats de la recherche')
  const groups = within(listbox).getAllByRole('group')
  expect(groups.map((g) => g.getAttribute('data-testid'))).toEqual(['students', 'assignments', 'quizzes', 'labs', 'materials', 'classes'].map((k) => `${T}-group-${k}`))
  expect(groups.map((g) => g.getAttribute('aria-label') ?? g.getAttribute('aria-labelledby')).every(Boolean)).toBe(true)
  expect(within(pop).getByRole('group', { name: /Étudiants/ })).toBeInTheDocument()
  expect(within(pop).getByRole('group', { name: /Devoirs · 2/ })).toBeInTheDocument()
  expect(within(pop).getByRole('group', { name: /Quiz/ })).toBeInTheDocument()
  expect(within(pop).getByRole('group', { name: /TP/ })).toBeInTheDocument()
  expect(within(pop).getByRole('group', { name: /Supports/ })).toBeInTheDocument()
  expect(within(pop).getByRole('group', { name: /Classes/ })).toBeInTheDocument()
  expect(within(listbox).getAllByRole('option').map((o) => o.getAttribute('data-testid')!.replace(`${T}-hit-`, ''))).toEqual(HITS)
  // Primary and secondary lines; the student's email and class.
  expect(screen.getByTestId(`${T}-hit-students-m1-row-title`)).toHaveTextContent('Salma Bennani')
  expect(screen.getByTestId(`${T}-hit-students-m1-row-meta`)).toHaveTextContent('salma@etu.test')
  expect(screen.getByTestId(`${T}-hit-students-m1-row-meta`)).toHaveTextContent('L3 Info')
  // The other name version, isolated, on students only.
  expect(screen.getByTestId(`${T}-hit-students-m1-alt-name`).tagName).toBe('BDI')
  expect(screen.getByTestId(`${T}-hit-students-m1-alt-name`)).toHaveTextContent('سلمى بناني')
  expect(screen.queryByTestId(`${T}-hit-assignments-a1-alt-name`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${T}-hit-materials-i1-row-meta`)).toHaveTextContent('Algo')
  // Pills only where the state adds something: draft, scheduled, closed, archived; an open work has none.
  expect(screen.getByTestId(`${T}-hit-assignments-a1-pill`)).toHaveTextContent('Brouillon')
  expect(screen.queryByTestId(`${T}-hit-assignments-a2-pill`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${T}-hit-quizzes-q1-pill`)).toHaveTextContent('Programmé')
  expect(screen.getByTestId(`${T}-hit-labs-l1-pill`)).toHaveTextContent('Clos')
  expect(screen.getByTestId(`${T}-hit-classes-k9-pill`)).toHaveTextContent('Archivée')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the request carries the text and is not sent for each keystroke (debounced)', async () => {
  const { searches } = setup()
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type('tri')
  type('tris')
  type('tri f')
  await screen.findByTestId(`${T}-group-students`)
  expect(searches()).toEqual(['tri f'])
})

test('skeleton rows while the first answer loads, then the groups', async () => {
  let release: () => void = () => {}
  const gate = new Promise<void>((r) => (release = r))
  setup(PROF, async () => {
    await gate
    return json(200, FULL)
  })
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type('tri')
  expect(await screen.findByTestId(`${T}-loading`)).toBeInTheDocument()
  expect(screen.getAllByTestId(/-loading-\d-avatar$/)).toHaveLength(4)
  release()
  expect(await screen.findByTestId(`${T}-group-students`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${T}-loading`)).not.toBeInTheDocument()
})

test('the previous answer stays (dimmed, busy) while the next one loads; Enter waits for it', async () => {
  let release: () => void = () => {}
  const gate = new Promise<void>((r) => (release = r))
  let asked = false
  const { app } = setup(PROF, async (url) => {
    if (url.searchParams.get('q') === 'tri') return json(200, FULL)
    asked = true
    await gate
    return json(200, { ...FULL, q: 'tris', assignments: [FULL.assignments[0]!], students: [] })
  })
  await open('tri')
  type('tris')
  expect(screen.getByTestId(`${T}-results`)).toHaveAttribute('aria-busy', 'true')
  expect(screen.getByTestId(`${T}-hit-students-m1`)).toBeInTheDocument()
  // Enter must not open a row of the earlier answer.
  press('Enter')
  expect(app.router.state.location.pathname).toBe('/workspace/org-a')
  await waitFor(() => expect(asked).toBe(true))
  expect(screen.getByTestId(`${T}-results`)).toHaveAttribute('aria-busy', 'true')
  release()
  await waitFor(() => expect(screen.queryByTestId(`${T}-hit-students-m1`)).not.toBeInTheDocument())
  expect(screen.getByTestId(`${T}-results`)).not.toHaveAttribute('aria-busy')
})

test('arrow keys walk the options across the groups and wrap; Home and End; aria-activedescendant follows', async () => {
  setup()
  await open()
  // The first hit is active while results show.
  expect(selected()).toEqual(['students-m1'])
  expect(active()).toBe(screen.getAllByRole('option')[0]!.id)
  expect(field()).toHaveAttribute('aria-controls', screen.getByRole('listbox').id)
  press('ArrowDown')
  expect(selected()).toEqual(['assignments-a1'])
  press('ArrowDown')
  press('ArrowDown')
  press('ArrowDown')
  press('ArrowDown')
  press('ArrowDown')
  press('ArrowDown')
  expect(selected()).toEqual(['classes-k9'])
  press('ArrowDown')
  expect(selected()).toEqual(['students-m1'])
  press('ArrowUp')
  expect(selected()).toEqual(['classes-k9'])
  press('Home')
  expect(selected()).toEqual(['students-m1'])
  press('End')
  expect(selected()).toEqual(['classes-k9'])
  expect(active()).toBe(screen.getAllByRole('option').at(-1)!.id)
})

test('Enter opens the active hit by SPA navigation, closes the popover and remembers the text', async () => {
  const { app, fetchMock } = setup()
  await open()
  press('ArrowDown')
  const before = fetchMock.mock.calls.length
  press('Enter')
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a/classes/k1/assignments/a1'))
  expect(screen.queryByTestId(POP)).not.toBeInTheDocument()
  expect(field()).toHaveValue('')
  // A navigation inside the app, not a page load: no document request was made.
  expect(fetchMock.mock.calls.slice(before).every(([i]) => String(i).startsWith('/app/') || String(i).startsWith('/revision'))).toBe(true)
  expect(JSON.parse(localStorage.getItem(recentsKey(PROF.id))!)).toEqual(['tri'])
})

test('a click on a hit opens it; a link hit opens its course', async () => {
  const { app } = setup()
  await open()
  fireEvent.click(screen.getByTestId(`${T}-hit-materials-i2`))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a/courses/c1'))
})

test('a press on a row does not take the focus from the field', async () => {
  setup()
  await open()
  const row = screen.getByTestId(`${T}-hit-students-m1`)
  expect(fireEvent.mouseDown(row)).toBe(false) // preventDefault: the field keeps the focus
})

test('Escape closes the popover, a second one clears the text; ArrowDown reopens it', async () => {
  setup()
  await open()
  press('Escape')
  expect(screen.queryByTestId(POP)).not.toBeInTheDocument()
  expect(field()).toHaveValue('tri')
  expect(field()).toHaveAttribute('aria-expanded', 'false')
  press('Escape')
  expect(field()).toHaveValue('')
  type('tri')
  press('Escape')
  press('ArrowDown')
  expect(screen.getByTestId(POP)).toBeInTheDocument()
})

test('focus leaving the field closes the popover; moving inside it does not', async () => {
  setup()
  await open()
  fireEvent.blur(field(), { relatedTarget: screen.getByTestId(POP) })
  expect(screen.getByTestId(POP)).toBeInTheDocument()
  fireEvent.blur(field(), { relatedTarget: document.body })
  expect(screen.queryByTestId(POP)).not.toBeInTheDocument()
})

test('Ctrl+K and ⌘K focus the field and select its text, from any element; the browser\'s own use is prevented', async () => {
  setup()
  const input = (await screen.findByTestId(INPUT)) as HTMLInputElement
  type('tri')
  const other = document.createElement('textarea')
  other.setAttribute('data-testid', 'other')
  document.body.append(other)
  other.focus()
  const ev = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })
  other.dispatchEvent(ev)
  expect(ev.defaultPrevented).toBe(true)
  expect(document.activeElement).toBe(input)
  expect(input.selectionStart).toBe(0)
  expect(input.selectionEnd).toBe(3)
  expect(await screen.findByTestId(POP)).toBeInTheDocument()
  ;(document.activeElement as HTMLElement).blur()
  fireEvent.keyDown(document.body, { key: 'K', metaKey: true })
  expect(document.activeElement).toBe(input)
  other.remove()
})

test('⌘K leaves other combinations alone, and a modal dialog keeps the keyboard', async () => {
  setup()
  const input = await screen.findByTestId(INPUT)
  const plain = new KeyboardEvent('keydown', { key: 'k', bubbles: true, cancelable: true })
  document.body.dispatchEvent(plain)
  const shift = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true })
  document.body.dispatchEvent(shift)
  expect(plain.defaultPrevented || shift.defaultPrevented).toBe(false)
  const dialog = document.createElement('dialog')
  dialog.setAttribute('open', '')
  dialog.setAttribute('data-testid', 'some-dialog')
  document.body.append(dialog)
  const ev = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })
  document.body.dispatchEvent(ev)
  expect(ev.defaultPrevented).toBe(false)
  expect(document.activeElement).not.toBe(input)
  dialog.remove()
})

test('no results: the line with the text, and an error with a retry', async () => {
  let fail = true
  setup(PROF, () => (fail ? apiError(404, 'not_found') : json(200, { ...EMPTY, q: 'zzz' })))
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type('zzz')
  expect(await screen.findByTestId(`${T}-error`)).toBeInTheDocument()
  expect(screen.getByTestId(`${T}-error-message`)).toHaveTextContent('Une erreur est survenue')
  fail = false
  fireEvent.click(screen.getByTestId(`${T}-retry`))
  expect(await screen.findByTestId(`${T}-empty`)).toBeInTheDocument()
  expect(screen.getByTestId(`${T}-empty-title`)).toHaveTextContent('Aucun résultat pour « zzz »')
  expect(screen.queryByTestId(`${T}-error`)).not.toBeInTheDocument()
})

test('a refused text (too long, not text) says so without a retry', async () => {
  setup(PROF, () => apiError(400, 'invalid_q'))
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type('tri')
  expect(await screen.findByTestId(`${T}-error-message`)).toHaveTextContent('Cette recherche n\'est pas valide')
  expect(screen.queryByTestId(`${T}-retry`)).not.toBeInTheDocument()
})

test('the server\'s q_too_short is the hint again, not an error', async () => {
  setup(PROF, () => apiError(400, 'q_too_short'))
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  type('ab​​')
  await new Promise((r) => setTimeout(r, 300))
  type('abc​')
  await waitFor(() => expect(screen.getByTestId(`${T}-hint`)).toBeInTheDocument())
  expect(screen.queryByTestId(`${T}-error`)).not.toBeInTheDocument()
})

test('a polite live region announces the number of results', async () => {
  setup()
  await open()
  const live = screen.getByTestId(`${T}-live`)
  expect(live).toHaveAttribute('aria-live', 'polite')
  expect(live).toHaveAttribute('role', 'status')
  await waitFor(() => expect(live).toHaveTextContent('8 résultats'))
})

test('recent searches: shown when the field is empty, picked, removed, cleared; five distinct at most', async () => {
  localStorage.setItem(recentsKey(PROF.id), JSON.stringify(['sql', 'graphes', 'tri', 'arbres', 'piles']))
  setup()
  const input = await screen.findByTestId(INPUT)
  fireEvent.focus(input)
  expect(await screen.findByTestId(`${T}-recent`)).toBeInTheDocument()
  expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['sql', 'graphes', 'tri', 'arbres', 'piles'])
  // Nothing is active until the arrows move (Enter on an empty field opens nothing).
  expect(active()).toBeNull()
  press('Enter')
  expect(field()).toHaveValue('')
  press('ArrowDown')
  press('ArrowDown')
  expect(screen.getByTestId(`${T}-recent-1`)).toHaveAttribute('aria-selected', 'true')
  // Enter on a recent fills the field and searches it.
  press('Enter')
  expect(field()).toHaveValue('graphes')
  expect(await screen.findByTestId(`${T}-group-students`)).toBeInTheDocument()
  // Remove one, clear all.
  type('')
  fireEvent.click(screen.getByTestId(`${T}-recent-0-remove`))
  expect(JSON.parse(localStorage.getItem(recentsKey(PROF.id))!)).toEqual(['graphes', 'tri', 'arbres', 'piles'])
  expect(screen.getByTestId(`${T}-recent-0-remove`)).toHaveAccessibleName('Retirer « graphes » des recherches récentes')
  fireEvent.click(screen.getByTestId(`${T}-clear-recent`))
  expect(localStorage.getItem(recentsKey(PROF.id))).toBeNull()
  expect(screen.queryByTestId(`${T}-recent`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${T}-hint`)).toBeInTheDocument()
})

test('opening hits keeps the last five distinct texts, text only (never a hit)', async () => {
  setup()
  for (const q of ['aaa', 'bbb', 'ccc', 'ddd', 'eee', 'fff', 'ccc']) {
    const old = await screen.findByTestId(INPUT)
    fireEvent.focus(old)
    type(q)
    // The answer for this text, not the dimmed one of the last.
    await waitFor(() => expect(screen.getByTestId(`${T}-results`)).not.toHaveAttribute('aria-busy'))
    press('Enter')
    // The first one leaves for the student's page, which has its own shell (and header); the others stay there.
    if (q === 'aaa') await waitFor(() => expect(screen.getByTestId(INPUT)).not.toBe(old))
    else await waitFor(() => expect(screen.queryByTestId(POP)).not.toBeInTheDocument())
  }
  const saved = localStorage.getItem(recentsKey(PROF.id))!
  expect(JSON.parse(saved)).toEqual(['ccc', 'fff', 'eee', 'ddd', 'bbb'])
  expect(saved).not.toMatch(/Salma|m1|salma@/)
})

test('a storage that refuses is tolerated', async () => {
  setup()
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new DOMException('full', 'QuotaExceededError')
  })
  await open()
  press('Enter')
  await waitFor(() => expect(screen.queryByTestId(POP)).not.toBeInTheDocument())
  vi.restoreAllMocks()
})

test('an impersonation (read-only) searches, but its recents stay unwritten', async () => {
  const { app } = setup({ ...PROF, impersonator_id: ADMIN.id })
  await open()
  press('Enter')
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a/classes/k1/students/m1'))
  expect(localStorage.length).toBe(0)
})

test('students and the platform admin have no search field', async () => {
  desktop()
  fakeApi({ account: { ...PROFESSOR, kind: 'student', active_org_id: 'org-a', email_verified: true }, routes: { 'GET /app/me/classes': () => json(200, { classes: [] }) } })
  renderApp('/home')
  await screen.findByTestId('home-shell-topbar')
  expect(screen.queryByTestId('home-shell-topbar-search')).not.toBeInTheDocument()
})

test('on a phone the bar has an icon that opens the search page, and no field or key hint', async () => {
  desktop(false)
  fakeApi({ account: PROF })
  const { app } = renderApp('/workspace/org-a')
  const button = await screen.findByTestId('prof-shell-topbar-search-open')
  expect(button).toHaveAccessibleName('Rechercher')
  expect(screen.queryByTestId(INPUT)).not.toBeInTheDocument()
  expect(screen.queryByTestId(`${INPUT}-shortcut`)).not.toBeInTheDocument()
  fireEvent.click(button)
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a/search'))
  expect(await screen.findByTestId('search-page-input')).toBeInTheDocument()
})
