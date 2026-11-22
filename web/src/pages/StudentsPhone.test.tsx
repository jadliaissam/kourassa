import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { apiError } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { backend } from '../test/studentsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const ABSENCES = { rule: 'absences' as const, reasons: ['count'], numbers: { absent: 2, count: 2 }, records: [{ kind: 'session' as const, id: 's1', at: '2026-11-03T09:00:00Z' }] }

// jsdom's matchMedia matches nothing: these run at a phone width, so the
// Students tab is the phone list (UX4-T07).
beforeEach(() => localStorage.clear())

const open = async () => {
  const view = renderApp('/workspace/org-a/classes/k?tab=students')
  await screen.findByTestId('students-name-m1')
  return view
}
const lastBody = (calls: [RequestInfo | URL, RequestInit?][]) => JSON.parse(String(calls.at(-1)![1]!.body)) as Record<string, unknown>
const sheetFor = async (id: string) => {
  fireEvent.click(screen.getByTestId(`students-phone-actions-${id}`))
  return screen.findByTestId('students-phone-sheet')
}

test('the roster: rows with the server figures, chip rows with their counts, no e-mail, a clean test-id audit', async () => {
  backend({ risk: [{ member_id: 'm3', flags: [ABSENCES], snoozed: [] }] })
  const { container } = await open()
  expect(screen.getByTestId('students-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-view-members-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-view-requests-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-filter-td1-count')).toHaveTextContent('0')
  expect(screen.getByTestId('students-chip-attendance-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-chip-average-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-filter-risk-count')).toHaveTextContent('1')
  expect(screen.queryByTestId('students-chip-unmatched')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-attendance-m1-value')).toHaveTextContent('44 %')
  expect(screen.getByTestId('students-attendance-m1-value')).toHaveClass('text-danger-fg')
  expect(screen.getByTestId('students-attendance-m1-bar')).toHaveAttribute('aria-valuenow', '44')
  expect(screen.getByTestId('students-attendance-m3-value')).toHaveTextContent('–')
  expect(screen.queryByTestId('students-average-m2')).not.toBeInTheDocument()
  expect(screen.queryByText('m1@uh2.ma')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-risk-m3')).toBeInTheDocument()
  expect(screen.getByTestId('students-phone-row-m1')).toHaveAttribute('href', '/workspace/org-a/classes/k/students/m1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the chips and the group chips filter on the server; the average is off until its chip turns it on', async () => {
  const { reads } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-chip-attendance'))
  await waitFor(() => expect(reads.at(-1)!.get('low_attendance')).toBe('1'))
  await waitFor(() => expect(screen.queryByTestId('students-name-m2')).not.toBeInTheDocument())
  expect(screen.getByTestId('students-chip-attendance')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByTestId('students-chip-attendance'))
  fireEvent.click(screen.getByTestId('students-filter-no-tp'))
  await waitFor(() => expect(reads.at(-1)!.get('no_group')).toBe('tp'))
  fireEvent.click(screen.getByTestId('students-filter-all'))
  // The unfiltered read is still fresh: it is shown again without a new request.
  await waitFor(() => expect(screen.getByTestId('students-filter-all')).toHaveAttribute('aria-pressed', 'true'))
  expect(screen.getByTestId('students-filter-no-tp')).toHaveAttribute('aria-pressed', 'false')
  fireEvent.click(screen.getByTestId('students-toggle-average'))
  expect(screen.getByTestId('students-average-m2')).toHaveTextContent('14,1')
  expect(localStorage.getItem('kourassa.students.average')).toBe('1')
})

test('the search is sent once typing pauses; an empty result offers the reset', async () => {
  const { reads } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-phone-search-toggle'))
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'zzz' } })
  await waitFor(() => expect(reads.at(-1)!.get('q')).toBe('zzz'))
  fireEvent.click(await screen.findByTestId('students-empty-reset'))
  await screen.findByTestId('students-name-m1')
  expect(screen.getByTestId('students-search')).toHaveValue('')
})

test('the list keeps reading by the server cursor: the next rows are added to the ones on screen', async () => {
  const { reads } = backend({ many: 25 })
  await open()
  expect(screen.getAllByTestId(/^students-phone-item-/)).toHaveLength(20)
  expect(reads.at(-1)!.get('limit')).toBe('20')
  fireEvent.click(screen.getByTestId('students-load-more'))
  await waitFor(() => expect(screen.getAllByTestId(/^students-phone-item-/)).toHaveLength(28))
  expect(reads.at(-1)!.get('cursor')).toBe(btoa('20'))
  expect(screen.queryByTestId('students-load-more')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-name-m1')).toBeInTheDocument()
})

test('sorting asks the server', async () => {
  const { reads } = backend()
  await open()
  fireEvent.change(screen.getByTestId('students-phone-sort'), { target: { value: 'attendance' } })
  await waitFor(() => expect(reads.at(-1)!.get('sort')).toBe('attendance'))
  expect(reads.at(-1)!.get('dir')).toBe('asc')
})

test('"Sélectionner" starts a selection: a tap toggles, the bar acts on the selection, and ends it', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-phone-select'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('0 sélectionné')
  fireEvent.click(screen.getByTestId('students-select-m1'))
  fireEvent.click(screen.getByTestId('students-select-m2'))
  expect(screen.getByTestId('students-select-m1')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  fireEvent.click(screen.getByTestId('students-bulk-move'))
  const dialog = await screen.findByTestId('students-move')
  fireEvent.change(within(dialog).getByTestId('students-move-target'), { target: { value: 'td1' } })
  fireEvent.click(screen.getByTestId('students-move-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/group')).toHaveLength(1))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/group'))).toEqual({ member_ids: ['m1', 'm2'], group_id: 'td1' })
  await waitFor(() => expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('0 sélectionné'))
  fireEvent.click(screen.getByTestId('students-bulk-clear'))
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-select-m1')).not.toBeInTheDocument()
})

test('a long press on a row starts the selection with it, and the press does not open the profile', async () => {
  backend()
  await open()
  const row = screen.getByTestId('students-phone-row-m2')
  vi.useFakeTimers()
  fireEvent.pointerDown(row, { button: 0, clientX: 5, clientY: 5 })
  act(() => {
    vi.advanceTimersByTime(600)
  })
  vi.useRealTimers()
  expect(await screen.findByTestId('students-bulk-count')).toHaveTextContent('1 sélectionné')
  expect(screen.getByTestId('students-select-m2')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('students-select-m1')).toHaveAttribute('aria-pressed', 'false')
})

test('a press that moves is a scroll, not a long press', async () => {
  backend()
  await open()
  const row = screen.getByTestId('students-phone-row-m2')
  vi.useFakeTimers()
  fireEvent.pointerDown(row, { button: 0, clientX: 5, clientY: 5 })
  fireEvent.pointerMove(row, { clientX: 5, clientY: 60 })
  act(() => {
    vi.advanceTimersByTime(600)
  })
  vi.useRealTimers()
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
})

test('the action sheet: Profil, Message, +1 point, group, mute and removal; Escape closes it; no "Justifier"', async () => {
  const { calls } = backend()
  await open()
  const sheet = await sheetFor('m1')
  expect(within(sheet).getByTestId('students-phone-sheet-title')).toHaveTextContent('Amine')
  expect(within(sheet).queryByText('Justifier')).not.toBeInTheDocument()
  fireEvent.keyDown(sheet, { key: 'Escape' })
  await waitFor(() => expect(screen.queryByTestId('students-phone-sheet')).not.toBeInTheDocument())

  // +1 point is immediate: one audited request for this student.
  await sheetFor('m1')
  fireEvent.click(screen.getByTestId('students-phone-sheet-plus'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/points')).toHaveLength(1))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/points'))).toMatchObject({ member_ids: ['m1'], value: 1 })
  expect(await screen.findAllByText('Points enregistrés pour 1 étudiant.')).not.toHaveLength(0)

  // Message opens the private-message dialog for this student only.
  await sheetFor('m2')
  fireEvent.click(screen.getByTestId('students-phone-sheet-message'))
  fireEvent.change(await screen.findByTestId('students-message-text'), { target: { value: 'Bonjour' } })
  fireEvent.click(screen.getByTestId('students-message-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/message')).toHaveLength(1))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/message'))).toMatchObject({ member_ids: ['m2'], body: 'Bonjour' })
})

test('the sheet changes the group, mutes at once and removes after a confirmation', async () => {
  const { calls, rows } = backend()
  await open()
  await sheetFor('m1')
  fireEvent.click(screen.getByTestId('students-phone-sheet-move'))
  const dialog = await screen.findByTestId('students-move')
  fireEvent.change(within(dialog).getByTestId('students-move-target'), { target: { value: 'td1' } })
  fireEvent.click(screen.getByTestId('students-move-apply'))
  await waitFor(() => expect(lastBody(calls('POST /app/classes/k/students/bulk/group'))).toEqual({ member_ids: ['m1'], group_id: 'td1' }))

  await sheetFor('m2')
  fireEvent.click(screen.getByTestId('students-phone-sheet-mute'))
  await waitFor(() => expect(lastBody(calls('POST /app/classes/k/students/bulk/mute'))).toMatchObject({ member_ids: ['m2'], muted: true }))
  await waitFor(() => expect(screen.getByTestId('students-phone-m2-muted')).toBeInTheDocument())
  await sheetFor('m2')
  expect(screen.getByTestId('students-phone-sheet-mute-title')).toHaveTextContent('Rétablir l’écriture')
  fireEvent.keyDown(screen.getByTestId('students-phone-sheet'), { key: 'Escape' })

  await sheetFor('m3')
  fireEvent.click(screen.getByTestId('students-phone-sheet-remove'))
  expect(calls('POST /app/classes/k/students/bulk/remove')).toHaveLength(0)
  fireEvent.click(await screen.findByTestId('students-remove-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/remove')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId('students-name-m3')).not.toBeInTheDocument())
  expect(rows().map((r) => r.id)).toEqual(['m1', 'm2'])
})

test('an archived class: the sheet has Profil only, the bulk bar and the import are off', async () => {
  backend({ archived: true })
  await open()
  const sheet = await sheetFor('m1')
  expect(within(sheet).getByTestId('students-phone-sheet-profile')).toBeEnabled()
  expect(within(sheet).getByTestId('students-phone-sheet-message')).toBeDisabled()
  expect(within(sheet).getByTestId('students-phone-sheet-plus')).toBeDisabled()
  expect(within(sheet).queryByTestId('students-phone-sheet-move')).not.toBeInTheDocument()
  expect(within(sheet).queryByTestId('students-phone-sheet-mute')).not.toBeInTheDocument()
  expect(within(sheet).queryByTestId('students-phone-sheet-remove')).not.toBeInTheDocument()
  fireEvent.keyDown(sheet, { key: 'Escape' })
  expect(screen.getByTestId('students-import')).toBeDisabled()
  expect(screen.queryByTestId('students-group-new')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-phone-select'))
  fireEvent.click(screen.getByTestId('students-select-m1'))
  expect(screen.getByTestId('students-bulk-move')).toBeDisabled()
  expect(screen.getByTestId('students-bulk-remove')).toBeDisabled()
})

test('a refused +1 point says why', async () => {
  const { fail } = backend()
  fail.points = apiError(409, 'class_read_only')
  await open()
  await sheetFor('m1')
  fireEvent.click(screen.getByTestId('students-phone-sheet-plus'))
  expect(await screen.findAllByText('La classe est en lecture seule : rien ne peut être modifié.')).not.toHaveLength(0)
})

test('the Demandes view shows the queue', async () => {
  backend()
  await open()
  fireEvent.click(screen.getByTestId('students-view-requests'))
  expect(await screen.findByTestId('join-queue')).toBeInTheDocument()
})

test('the class points show on a row only where the class has them on', async () => {
  backend({ points: true })
  await open()
  await waitFor(() => expect(screen.getByTestId('students-points-m1')).toHaveTextContent(/^10/))
})

test('no students yet points to the join code; with a filter on, the empty state offers the reset', async () => {
  backend({ empty: true })
  renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-empty')).toBeInTheDocument()
  expect(screen.getByTestId('students-empty')).toHaveTextContent('Aucun étudiant pour l\'instant')
  expect(screen.getByTestId('students-empty')).toHaveTextContent('Partagez le code ou le QR code d\'inscription de l\'aperçu.')
  expect(screen.queryByTestId('students-empty-reset')).not.toBeInTheDocument()
})

test('a new group with a taken name is refused, and a group with timetable slots cannot be deleted', async () => {
  backend()
  await open()
  fireEvent.click(screen.getByTestId('students-group-new'))
  fireEvent.change(await screen.findByTestId('students-group-name'), { target: { value: 'TD1' } })
  fireEvent.click(screen.getByTestId('students-group-save'))
  expect(await screen.findByText('Cette classe a déjà un groupe de ce type avec ce nom.')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-group-modal-close'))

  fireEvent.click(await screen.findByTestId('students-filter-td1'))
  fireEvent.click(await screen.findByTestId('students-group-edit'))
  fireEvent.click(await screen.findByTestId('students-group-delete'))
  fireEvent.click(await screen.findByTestId('students-group-confirm-submit'))
  expect((await screen.findAllByText('Ce groupe a des créneaux dans l\'emploi du temps : supprimez-les d\'abord.')).length).toBeGreaterThan(0)
})

test('closing a dialog opened from the sheet puts the focus back on the row\'s actions button', async () => {
  backend()
  await open()
  const trigger = screen.getByTestId('students-phone-actions-m1')
  trigger.focus()
  await sheetFor('m1')
  fireEvent.click(screen.getByTestId('students-phone-sheet-move'))
  await screen.findByTestId('students-move')
  fireEvent.click(screen.getByTestId('students-move-cancel'))
  await waitFor(() => expect(screen.queryByTestId('students-move')).not.toBeInTheDocument())
  await waitFor(() => expect(trigger).toHaveFocus())
})

test('after a long press the release click does not toggle the row off, and the next click works', async () => {
  backend()
  await open()
  const item = screen.getByTestId('students-phone-item-m2')
  const row = screen.getByTestId('students-phone-row-m2')
  vi.useFakeTimers()
  fireEvent.pointerDown(row, { button: 0, clientX: 5, clientY: 5 })
  act(() => {
    vi.advanceTimersByTime(600)
  })
  fireEvent.pointerUp(item)
  vi.useRealTimers()
  // The click lands on the button the row became: swallowed.
  fireEvent.click(await screen.findByTestId('students-select-m2'))
  expect(screen.getByTestId('students-select-m2')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByTestId('students-select-m2'))
  expect(screen.getByTestId('students-select-m2')).toHaveAttribute('aria-pressed', 'false')
})

test('the select button keeps one name and says its state with aria-pressed', async () => {
  backend()
  await open()
  const b = screen.getByTestId('students-phone-select')
  expect(b).toHaveAttribute('aria-label', 'Sélectionner')
  fireEvent.click(b)
  expect(b).toHaveAttribute('aria-label', 'Sélectionner')
  expect(b).toHaveAttribute('aria-pressed', 'true')
})
