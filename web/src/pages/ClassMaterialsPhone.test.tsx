import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { type NodeSpec, supportsBackend } from '../test/supportsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The Supports tab on a phone (MSupports): jsdom's matchMedia matches nothing,
// which reads as below 768 px. The same rows with the one-click switch, the
// schedule form in a bottom sheet, a sticky bulk bar.
const URL = '/workspace/org-a/classes/k?tab=materials'
const specs = (): NodeSpec[] => [
  { id: 'a', title: 'Intro', mode: 'visible', items: [{ id: 'i1', title: 'Bienvenue', done: 12 }], chapters: [{ id: 'a1', title: 'Histoire', mode: 'hidden', items: [{ id: 'i3', title: 'Cours 1', done: 3 }] }] },
  { id: 'b', title: 'Tris', mode: 'hidden' },
]

test('a phone: rows with pills, completion and the switch, a sticky bulk bar, no popover', async () => {
  supportsBackend({ specs: specs(), notFinished: [{ id: 'm1', display_name: 'Salma', email: 's@x.test' }] })
  const { container } = renderApp(URL)
  expect(await screen.findByTestId('materials-node-a-status')).toHaveTextContent('Visible')
  expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Masqué')
  expect(screen.getByTestId('materials-node-a1-completed')).toHaveTextContent('3 / 30 terminé')
  expect(screen.getByTestId('materials-item-i3-done')).toHaveTextContent('3 / 30 terminé')
  expect(screen.getByTestId('materials-node-a1-vis-hidden')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('materials-toggle-all')).toBeInTheDocument()
  expect(screen.getByTestId('materials-bulk')).toBeInTheDocument()
  expect(await screen.findByTestId('materials-not-finished-summary')).toHaveTextContent('1 étudiant n’a rien marqué comme terminé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the clock of a row opens the schedule form in a sheet; a date is saved from it', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-a1-vis-scheduled'))
  const sheet = await screen.findByTestId('materials-node-a1-sched')
  expect(sheet.tagName).toBe('DIALOG')
  expect(screen.getByTestId('materials-node-a1-sched-hint')).toHaveTextContent('« Histoire »')
  fireEvent.change(screen.getByTestId('materials-node-a1-sched-date'), { target: { value: '2030-11-20' } })
  fireEvent.change(screen.getByTestId('materials-node-a1-sched-time'), { target: { value: '08:00' } })
  fireEvent.click(screen.getByTestId('materials-node-a1-sched-confirm'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/a1')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/materials/a1')[0]![1]!.body))).toEqual({ mode: 'scheduled', opens_at: '2030-11-20T08:00' })
  await waitFor(() => expect(screen.getByTestId('materials-node-a1-status')).toHaveTextContent('Ouvre le 20 nov. 2030, 08:00'))
  expectNoDuplicateTestIds(document.body)
})

test('the switch on a phone is one click, with the toast', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-node-b-vis-visible'))
  await waitFor(() => expect(calls('PUT /app/classes/k/materials/b')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('materials-node-b-status')).toHaveTextContent('Visible'))
})

test('the sticky bar shows everything for the class after a confirmation', async () => {
  const { calls } = supportsBackend({ specs: specs() })
  renderApp(URL)
  fireEvent.click(await screen.findByTestId('materials-show-all'))
  fireEvent.click(screen.getByTestId('materials-bulk-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/materials/release')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/materials/release')[0]![1]!.body))).toEqual({ mode: 'visible' })
})
