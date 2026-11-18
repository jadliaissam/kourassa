import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { EmptyState } from './EmptyState'
import { Skeleton, SkeletonText } from './Skeleton'
import { Table } from './Table'
import { Tabs } from './Tabs'

test('skeletons are hidden from assistive tech and derive line ids', () => {
  const { container } = render(
    <>
      <Skeleton testId="demo-skeleton" className="h-6 w-40" />
      <SkeletonText testId="demo-text" lines={3} />
    </>,
  )
  expect(screen.getByTestId('demo-skeleton')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('demo-text-line-0')).toBeInTheDocument()
  expect(screen.getByTestId('demo-text-line-2')).toHaveClass('w-2/3')
  expect(screen.queryByTestId('demo-text-line-3')).not.toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('empty state shows its parts, with an optional action', () => {
  const { container, rerender } = render(
    <EmptyState testId="demo-empty" title="No classes" description="Create one." action={<button data-testid="demo-empty-cta">New</button>} />,
  )
  expect(screen.getByTestId('demo-empty-title')).toHaveTextContent('No classes')
  expect(screen.getByTestId('demo-empty-description')).toHaveTextContent('Create one.')
  expect(screen.getByTestId('demo-empty-action')).toContainElement(screen.getByTestId('demo-empty-cta'))
  expect(screen.getByTestId('demo-empty-icon-svg')).toHaveAttribute('aria-hidden', 'true')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(<EmptyState testId="demo-empty" title="No classes" />)
  expect(screen.queryByTestId('demo-empty-description')).not.toBeInTheDocument()
  expect(screen.queryByTestId('demo-empty-action')).not.toBeInTheDocument()
})

interface Row {
  id: string
  name: string
  score: number
}
const ROWS: Row[] = [
  { id: 'm1', name: 'Amina', score: 15 },
  { id: 'm2', name: 'Youssef', score: 12 },
]
const COLUMNS = [
  { key: 'name', header: 'Student', cell: (r: Row) => r.name },
  { key: 'score', header: 'Score', align: 'end' as const, cell: (r: Row) => r.score },
]

test('table puts the row id into row and cell test ids', () => {
  const { container } = render(<Table testId="roster" caption="Roster" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} />)
  expect(screen.getByRole('table', { name: 'Roster' })).toBe(screen.getByTestId('roster'))
  expect(screen.getByTestId('roster-head-score')).toHaveTextContent('Score')
  expect(screen.getByTestId('roster-head-score')).toHaveClass('text-end')
  expect(screen.getByTestId('roster-row-m2')).toBeInTheDocument()
  expect(screen.getByTestId('roster-cell-m1-name')).toHaveTextContent('Amina')
  expect(screen.getByTestId('roster-cell-m2-score')).toHaveTextContent('12')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('table with no rows renders the empty node instead', () => {
  const { container } = render(
    <Table
      testId="roster"
      caption="Roster"
      columns={COLUMNS}
      rows={[]}
      rowKey={(r) => r.id}
      empty={<EmptyState testId="roster-empty-state" title="No students" />}
    />,
  )
  expect(screen.queryByTestId('roster')).not.toBeInTheDocument()
  expect(screen.getByTestId('roster-empty')).toContainElement(screen.getByTestId('roster-empty-state'))
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

function TabsHarness({ activation }: { activation?: 'automatic' | 'manual' }) {
  const [value, setValue] = useState('students')
  return (
    <Tabs
      testId="class-tabs"
      activation={activation}
      label="Class sections"
      value={value}
      onChange={setValue}
      tabs={[
        { id: 'students', label: 'Students', content: <p data-testid="class-tabs-students-text">S</p> },
        { id: 'attendance', label: 'Attendance', content: <p data-testid="class-tabs-attendance-text">A</p> },
        { id: 'grades', label: 'Grades', content: <p data-testid="class-tabs-grades-text">G</p> },
      ]}
    />
  )
}

test('tabs show the selected panel and wire aria attributes', () => {
  const { container } = render(<TabsHarness />)
  expect(screen.getByRole('tablist', { name: 'Class sections' })).toBe(screen.getByTestId('class-tabs'))
  const students = screen.getByTestId('class-tabs-tab-students')
  expect(students).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByTestId('class-tabs-panel-students')).toHaveAttribute('role', 'tabpanel')
  expect(screen.getByRole('tabpanel')).toHaveAccessibleName('Students')

  fireEvent.click(screen.getByTestId('class-tabs-tab-attendance'))
  expect(screen.getByTestId('class-tabs-tab-attendance')).toHaveAttribute('aria-selected', 'true')
  expect(screen.queryByTestId('class-tabs-students-text')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-tabs-attendance-text')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('tabs move with the arrow keys, Home and End, wrapping around', () => {
  render(<TabsHarness />)
  const tab = (id: string) => screen.getByTestId(`class-tabs-tab-${id}`)
  fireEvent.keyDown(tab('students'), { key: 'ArrowRight' })
  expect(tab('attendance')).toHaveAttribute('aria-selected', 'true')
  expect(tab('attendance')).toHaveFocus()
  expect(tab('students')).toHaveAttribute('tabindex', '-1')
  fireEvent.keyDown(tab('attendance'), { key: 'End' })
  expect(tab('grades')).toHaveAttribute('aria-selected', 'true')
  fireEvent.keyDown(tab('grades'), { key: 'ArrowRight' })
  expect(tab('students')).toHaveAttribute('aria-selected', 'true')
  fireEvent.keyDown(tab('students'), { key: 'ArrowLeft' })
  expect(tab('grades')).toHaveAttribute('aria-selected', 'true')
  fireEvent.keyDown(tab('grades'), { key: 'Home' })
  expect(tab('students')).toHaveAttribute('aria-selected', 'true')
})

// ui-components/tabs (M8-T07): tabs whose change navigates select on Enter or Space only.
test('manual activation: the arrows move the focus, a click (Enter, Space) selects', () => {
  render(<TabsHarness activation="manual" />)
  const tab = (id: string) => screen.getByTestId(`class-tabs-tab-${id}`)
  fireEvent.keyDown(tab('students'), { key: 'ArrowRight' })
  expect(tab('attendance')).toHaveFocus()
  expect(tab('students')).toHaveAttribute('aria-selected', 'true')
  fireEvent.keyDown(tab('attendance'), { key: 'End' })
  expect(tab('grades')).toHaveFocus()
  expect(screen.getByTestId('class-tabs-students-text')).toBeInTheDocument()
  fireEvent.click(tab('grades'))
  expect(tab('grades')).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByTestId('class-tabs-grades-text')).toBeInTheDocument()
})

test('aria-controls points only at a mounted panel', () => {
  render(<TabsHarness />)
  const tab = (id: string) => screen.getByTestId(`class-tabs-tab-${id}`)
  expect(tab('students')).toHaveAttribute('aria-controls', screen.getByTestId('class-tabs-panel-students').id)
  expect(tab('attendance')).not.toHaveAttribute('aria-controls')
})

test('arrow keys are mirrored in a right-to-left page', () => {
  render(
    <div dir="rtl" data-testid="rtl-root">
      <TabsHarness />
    </div>,
  )
  const tab = (id: string) => screen.getByTestId(`class-tabs-tab-${id}`)
  // jsdom resolves `direction` from the dir attribute.
  fireEvent.keyDown(tab('students'), { key: 'ArrowLeft' })
  expect(tab('attendance')).toHaveAttribute('aria-selected', 'true')
  fireEvent.keyDown(tab('attendance'), { key: 'ArrowRight' })
  expect(tab('students')).toHaveAttribute('aria-selected', 'true')
})
