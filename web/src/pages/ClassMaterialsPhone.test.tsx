import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { type NodeSpec, supportsBackend } from '../test/supportsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The Supports tab on a phone (MSupports): jsdom's matchMedia matches nothing,
// which reads as below 768 px. Stacked cards, the release actions in a bottom
// sheet from the row's "…", a sticky bulk bar.
const URL = '/workspace/org-a/classes/k?tab=materials'
const specs = (): NodeSpec[] => [
  { id: 'a', title: 'Intro', mode: 'visible', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }], chapters: [{ id: 'a1', title: 'Histoire', mode: 'hidden', items: [{ id: 'i3', title: 'Cours 1', done: 3 }] }] },
  { id: 'b', title: 'Tris', mode: 'hidden' },
]

test('a phone: cards with pills and completion, no inline controls, a sticky bulk bar', async () => {
  supportsBackend({ specs: specs(), notFinished: [{ id: 'm1', display_name: 'Salma', email: 's@x.test' }] })
  const { container } = renderApp(URL)
  expect(await screen.findByTestId('materials-node-a-status')).toHaveTextContent('Visible')
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-a1-completed-phone')).toHaveTextContent('3 / 30 terminé')
  expect(screen.queryByTestId('materials-node-a-edit')).not.toBeInTheDocument()
  expect(screen.queryByTestId('materials-toggle-all')).not.toBeInTheDocument()
  expect(screen.getByTestId('materials-bulk')).toBeInTheDocument()
  expect(await screen.findByTestId('materials-not-finished-summary')).toHaveTextContent('1 étudiant n’a rien marqué comme terminé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the "…" of a row opens the release sheet: the same controls, its items and bulk actions', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a1-more'))
  const sheet = await screen.findByTestId('materials-sheet')
  expect(sheet).toBeInTheDocument()
  expect(screen.getByTestId('materials-item-i3-done')).toHaveTextContent('3 / 30 terminé')
  fireEvent.change(screen.getByTestId('materials-node-a1-mode'), { target: { value: 'visible' } })
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/a1')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('materials-sheet-status')).toHaveTextContent('Visible'))
  expectNoDuplicateTestIds(document.body)
  // A chapter bulk action asks first.
  fireEvent.click(screen.getByTestId('materials-node-a1-hide-all'))
  expect(screen.getByTestId('materials-bulk-confirm-message')).toHaveTextContent('« Histoire »')
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/materials/release')[0]![1]!.body))).toEqual({ mode: 'hidden', section_id: 'a1' })
})

test('the sticky bar shows everything for the class after a confirmation', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-show-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/materials/release')[0]![1]!.body))).toEqual({ mode: 'visible' })
})
