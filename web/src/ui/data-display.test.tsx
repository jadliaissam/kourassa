// The data display pieces (UX0-T07): the restyled table (sortable header,
// selection, sticky first column, row menu, toolbar and footer) and the
// hand-rolled charts. The looks are checked by eye on /dev/kit.
import { fireEvent, render, screen, within } from '@testing-library/react'
import { useState } from 'react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { MenuItem } from './Menu'
import { Table, type TableSort } from './Table'
import { sortRows } from './table-sort'
import { BarChart, HBarList, Histogram, RingTimer, hbarTone } from './charts'

interface Row {
  id: string
  name: string
  score: number | null
}
const ROWS: Row[] = [
  { id: 'a', name: 'Amina', score: 15 },
  { id: 'b', name: 'Éric', score: 9 },
  { id: 'c', name: 'Zineb', score: null },
]

describe('sortRows', () => {
  const value = (r: Row, key: string) => (key === 'name' ? r.name : r.score)
  test('numbers by value, both directions, empty values last', () => {
    expect(sortRows(ROWS, { key: 'score', direction: 'asc' }, value).map((r) => r.id)).toEqual(['b', 'a', 'c'])
    expect(sortRows(ROWS, { key: 'score', direction: 'desc' }, value).map((r) => r.id)).toEqual(['a', 'b', 'c'])
  })
  test('strings with the locale collation, accents folded', () => {
    const rows = [{ id: '1', name: 'Zineb', score: 1 }, { id: '2', name: 'Éric', score: 1 }, { id: '3', name: 'Eve', score: 1 }, { id: '4', name: 'Amina', score: 1 }]
    expect(sortRows(rows, { key: 'name', direction: 'asc' }, value, 'fr').map((r) => r.name)).toEqual(['Amina', 'Éric', 'Eve', 'Zineb'])
  })
  test('no sort keeps the order, without touching the input', () => {
    const copy = [...ROWS]
    const out = sortRows(ROWS, undefined, value)
    expect(out).toEqual(ROWS)
    expect(out).not.toBe(ROWS)
    expect(ROWS).toEqual(copy)
  })
})

function Harness({ sticky = false, withBar = true }: { sticky?: boolean; withBar?: boolean }) {
  const [sort, setSort] = useState<TableSort | undefined>(undefined)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [actions, setActions] = useState<string[]>([])
  const rows = sortRows(ROWS, sort, (r, key) => (key === 'name' ? r.name : r.score), 'fr')
  return (
    <>
      <Table<Row>
        testId="t"
        caption="Étudiants"
        rows={rows}
        rowKey={(r) => r.id}
        sort={sort}
        onSortChange={setSort}
        selection={{ selected, onChange: setSelected, rowLabel: (r) => `Sélectionner ${r.name}`, allLabel: 'Tout sélectionner' }}
        rowActions={{
          header: 'Actions',
          label: (r) => `Actions pour ${r.name}`,
          items: (r, close) => (
            <MenuItem testId={`t-menu-${r.id}-open`} close={close} onSelect={() => setActions((a) => [...a, r.id])}>
              Voir
            </MenuItem>
          ),
        }}
        stickyFirstColumn={sticky}
        toolbar={withBar ? <p data-testid="t-bar-text">{selected.size} sélectionnés</p> : undefined}
        footer={<p data-testid="t-foot-text">Pied</p>}
        columns={[
          { key: 'name', header: 'Nom', sortable: true, cell: (r) => r.name },
          { key: 'score', header: 'Note', sortable: true, align: 'end', cell: (r) => r.score ?? '·' },
          { key: 'plain', header: 'Autre', cell: () => 'x' },
        ]}
      />
      <p data-testid="log">{actions.join(',')}</p>
    </>
  )
}

const order = () => screen.getAllByTestId(/^t-row-/).map((r) => r.getAttribute('data-testid')!.replace('t-row-', ''))

describe('Table', () => {
  test('a sortable header is a button: asc first, then it toggles, aria-sort follows', () => {
    const { container } = render(<Harness />)
    expect(screen.getByTestId('t-head-name')).toHaveAttribute('aria-sort', 'none')
    expect(screen.getByTestId('t-head-plain')).not.toHaveAttribute('aria-sort')
    expect(screen.queryByTestId('t-head-plain-sort')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Note/ }))
    expect(screen.getByTestId('t-head-score')).toHaveAttribute('aria-sort', 'ascending')
    expect(screen.getByTestId('t-head-name')).toHaveAttribute('aria-sort', 'none')
    expect(order()).toEqual(['b', 'a', 'c'])

    fireEvent.click(screen.getByTestId('t-head-score-sort'))
    expect(screen.getByTestId('t-head-score')).toHaveAttribute('aria-sort', 'descending')
    expect(order()).toEqual(['a', 'b', 'c'])
    expect(screen.getByTestId('t-head-score-arrow')).toHaveTextContent('↓')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('a header without onSortChange is plain text', () => {
    render(<Table testId="p" caption="c" rows={ROWS} rowKey={(r) => r.id} columns={[{ key: 'name', header: 'Nom', sortable: true, cell: (r) => r.name }]} />)
    expect(screen.queryByTestId('p-head-name-sort')).not.toBeInTheDocument()
    expect(screen.getByTestId('p-head-name')).not.toHaveAttribute('aria-sort')
  })

  test('the checkboxes select rows, the header box selects all visible rows and shows a mixed state', () => {
    render(<Harness />)
    const all = screen.getByRole('checkbox', { name: 'Tout sélectionner' }) as HTMLInputElement
    fireEvent.click(screen.getByRole('checkbox', { name: 'Sélectionner Amina' }))
    expect(screen.getByTestId('t-bar-text')).toHaveTextContent('1 sélectionnés')
    expect(all.indeterminate).toBe(true)
    expect(all.checked).toBe(false)
    expect(screen.getByTestId('t-row-a')).toHaveClass('bg-row-selected')
    expect(screen.getByTestId('t-row-b')).not.toHaveClass('bg-row-selected')

    fireEvent.click(all)
    expect(screen.getByTestId('t-bar-text')).toHaveTextContent('3 sélectionnés')
    expect(all.checked).toBe(true)
    expect(all.indeterminate).toBe(false)

    fireEvent.click(all)
    expect(screen.getByTestId('t-bar-text')).toHaveTextContent('0 sélectionnés')
    expect(all.checked).toBe(false)
  })

  test('a selection from another page stays when the header box toggles the visible rows', () => {
    const onChange = vi.fn()
    render(
      <Table<Row>
        testId="s"
        caption="c"
        rows={ROWS}
        rowKey={(r) => r.id}
        selection={{ selected: new Set(['elsewhere']), onChange, rowLabel: (r) => r.name, allLabel: 'Tout' }}
        columns={[{ key: 'name', header: 'Nom', cell: (r) => r.name }]}
      />,
    )
    fireEvent.click(screen.getByRole('checkbox', { name: 'Tout' }))
    expect([...onChange.mock.calls[0]![0]].sort()).toEqual(['a', 'b', 'c', 'elsewhere'])
  })

  test('the row menu names its trigger by row, opens a menu and runs the item', () => {
    render(<Harness />)
    const trigger = screen.getByRole('button', { name: 'Actions pour Éric' })
    expect(trigger).toBe(screen.getByTestId('t-actions-b'))
    expect(screen.getByTestId('t-head-actions-label')).toHaveTextContent('Actions')
    fireEvent.click(trigger)
    const popover = screen.getByTestId('t-actions-b-popover')
    expect(popover.className).toContain('fixed')
    fireEvent.click(within(popover).getByTestId('t-menu-b-open'))
    expect(screen.getByTestId('log')).toHaveTextContent('b')
    expect(screen.queryByTestId('t-actions-b-popover')).not.toBeInTheDocument()
  })

  test('a fixed row menu closes when the page scrolls', () => {
    render(<Harness />)
    fireEvent.click(screen.getByTestId('t-actions-a'))
    expect(screen.getByTestId('t-actions-a-popover')).toBeInTheDocument()
    fireEvent.scroll(window)
    expect(screen.queryByTestId('t-actions-a-popover')).not.toBeInTheDocument()
  })

  test('the sticky first column sits after the checkbox column; the toolbar and footer are inside the card', () => {
    render(<Harness sticky />)
    expect(screen.getByTestId('t-head-name')).toHaveClass('sticky', 'start-11')
    expect(screen.getByTestId('t-cell-a-name')).toHaveClass('sticky', 'start-11')
    expect(screen.getByTestId('t-select-cell-a')).toHaveClass('sticky', 'start-0')
    expect(screen.getByTestId('t-head-score')).not.toHaveClass('sticky')
    const card = screen.getByTestId('t-card')
    expect(card).toContainElement(screen.getByTestId('t-bar-text'))
    expect(card).toContainElement(screen.getByTestId('t-foot-text'))
  })

  test('the first column sticks at 0 without a checkbox column', () => {
    render(<Table testId="q" caption="c" rows={ROWS} rowKey={(r) => r.id} stickyFirstColumn columns={[{ key: 'name', header: 'Nom', cell: (r) => r.name }]} />)
    expect(screen.getByTestId('q-cell-a-name')).toHaveClass('sticky', 'start-0')
  })

  test('density sets the row height', () => {
    const { rerender } = render(<Table testId="d" caption="c" rows={ROWS} rowKey={(r) => r.id} columns={[{ key: 'name', header: 'N', cell: (r) => r.name }]} density="lg" />)
    expect(screen.getByTestId('d-cell-a-name')).toHaveClass('h-16')
    rerender(<Table testId="d" caption="c" rows={ROWS} rowKey={(r) => r.id} columns={[{ key: 'name', header: 'N', cell: (r) => r.name }]} density="sm" />)
    expect(screen.getByTestId('d-cell-a-name')).toHaveClass('h-11')
  })
})

describe('BarChart', () => {
  const data = [
    { key: 's1', label: 'S1', value: 92, srText: 'S1 — 92 %' },
    { key: 's2', label: 'S2', value: 46, display: '46 %' },
    { key: 's3', label: 'S3', value: 0, current: true },
  ]
  test('scales bars to the largest value, marks the current one, and gives a text alternative', () => {
    const { container } = render(<BarChart testId="bc" label="Présence" data={data} height={150} />)
    // The plot is 150 − 30 = 120 px: the largest bar fills it, the half bar is half.
    expect(screen.getByTestId('bc-bar-s1')).toHaveStyle({ blockSize: '120px' })
    expect(screen.getByTestId('bc-bar-s2')).toHaveStyle({ blockSize: '60px' })
    expect(screen.getByTestId('bc-bar-s3')).toHaveClass('bg-accent')
    expect(screen.getByTestId('bc-bar-s1')).toHaveClass('bg-accent-soft-strong')
    expect(screen.getByTestId('bc-value-s2')).toHaveTextContent('46 %')
    expect(screen.getByTestId('bc-plot')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('bc-data-label')).toHaveTextContent('Présence')
    expect(screen.getByTestId('bc-data-s1')).toHaveTextContent('S1 — 92 %')
    expect(screen.getByTestId('bc-data-s2')).toHaveTextContent('S2 — 46 %')
    expect(screen.getByTestId('bc-data-s3')).toHaveTextContent('S3 — 0')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
  test('an explicit max and min bound the bars, and an empty data set renders', () => {
    const { rerender } = render(<BarChart testId="bc" label="x" data={[{ key: 'a', label: 'A', value: 50 }]} max={100} />)
    expect(screen.getByTestId('bc-bar-a')).toHaveStyle({ blockSize: '60px' })
    rerender(<BarChart testId="bc" label="x" data={[{ key: 'a', label: 'A', value: 500 }]} max={100} />)
    expect(screen.getByTestId('bc-bar-a')).toHaveStyle({ blockSize: '120px' })
    rerender(<BarChart testId="bc" label="x" data={[]} />)
    expect(screen.getByTestId('bc-plot')).toBeEmptyDOMElement()
  })
})

describe('Histogram', () => {
  const bins = [
    { key: 'b0', label: '0', count: 0, low: true },
    { key: 'b8', label: '8', count: 3, low: true, srText: 'De 8 à 10 : 3 étudiants' },
    { key: 'b10', label: '10', count: 6 },
  ]
  test('a sliver for an empty bin, no count shown for 0, low bins in the low colour, a note and a text alternative', () => {
    const { container } = render(<Histogram testId="h" label="Notes" bins={bins} note="en rouge : sous 10" />)
    expect(screen.getByTestId('h-bar-b0')).toHaveStyle({ blockSize: '2px' })
    expect(screen.getByTestId('h-count-b0')).toBeEmptyDOMElement()
    expect(screen.getByTestId('h-count-b8')).toHaveTextContent('3')
    expect(screen.getByTestId('h-bar-b10')).toHaveStyle({ blockSize: '120px' })
    expect(screen.getByTestId('h-bar-b8')).toHaveStyle({ blockSize: '60px' })
    expect(screen.getByTestId('h-bar-b8')).toHaveClass('bg-chart-low')
    expect(screen.getByTestId('h-bar-b10')).toHaveClass('bg-accent')
    expect(screen.getByTestId('h-note')).toHaveTextContent('en rouge : sous 10')
    expect(screen.getByTestId('h-data-b8')).toHaveTextContent('De 8 à 10 : 3 étudiants')
    expect(screen.getByTestId('h-data-b10')).toHaveTextContent('10 — 6')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
  test('all bins empty does not divide by zero', () => {
    render(<Histogram testId="h" label="Notes" bins={[{ key: 'a', label: '0', count: 0 }]} />)
    expect(screen.getByTestId('h-bar-a')).toHaveStyle({ blockSize: '2px' })
    expect(screen.queryByTestId('h-note')).not.toBeInTheDocument()
  })
})

describe('HBarList', () => {
  test('hbarTone follows the thresholds', () => {
    expect(hbarTone(39)).toBe('danger')
    expect(hbarTone(40)).toBe('warning')
    expect(hbarTone(59)).toBe('warning')
    expect(hbarTone(60)).toBe('success')
    expect(hbarTone(70, { danger: 80, warning: 90 })).toBe('danger')
  })
  test('one labelled progressbar per row, the figure written, a tone override', () => {
    const { container } = render(
      <HBarList
        testId="hb"
        label="Réussite par question"
        items={[
          { key: 'q1', index: '1.', label: 'Archives WAL', value: 31, display: '31 %' },
          { key: 'q2', index: '2.', label: 'Index B-tree', value: 64, display: '64 %' },
          { key: 'q3', label: 'Forcée', value: 90, display: '90 %', tone: 'danger' },
        ]}
      />,
    )
    expect(screen.getByRole('list', { name: 'Réussite par question' })).toBe(screen.getByTestId('hb'))
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
    expect(screen.getByTestId('hb-row-q1-index')).toHaveTextContent('1.')
    expect(screen.queryByTestId('hb-row-q3-index')).not.toBeInTheDocument()
    expect(screen.getByTestId('hb-row-q1-value')).toHaveClass('text-danger-fg')
    expect(screen.getByTestId('hb-row-q2-value')).not.toHaveClass('text-danger-fg')
    expect(screen.getByTestId('hb-row-q3-value')).toHaveClass('text-danger-fg')
    expect(screen.getByRole('progressbar', { name: 'Archives WAL' })).toHaveAttribute('aria-valuenow', '31')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
})

describe('RingTimer', () => {
  test('one image with the label, the seconds rounded up, the arc for the share left', () => {
    const { container } = render(<RingTimer testId="r" remaining={14.2} total={20} label="Nouveau QR dans 15 secondes" />)
    expect(screen.getByRole('img', { name: 'Nouveau QR dans 15 secondes' })).toBe(screen.getByTestId('r'))
    expect(screen.getByTestId('r-text')).toHaveTextContent('15s')
    const c = 2 * Math.PI * 18
    expect(Number(screen.getByTestId('r-arc').getAttribute('stroke-dashoffset'))).toBeCloseTo(c * (1 - 14.2 / 20), 3)
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
  test('clamps below zero and above the total, and survives a zero total', () => {
    const { rerender } = render(<RingTimer testId="r" remaining={-3} total={20} label="x" />)
    const c = 2 * Math.PI * 18
    expect(Number(screen.getByTestId('r-arc').getAttribute('stroke-dashoffset'))).toBeCloseTo(c, 3)
    expect(screen.getByTestId('r-text')).toHaveTextContent('0s')
    rerender(<RingTimer testId="r" remaining={30} total={20} label="x" />)
    expect(Number(screen.getByTestId('r-arc').getAttribute('stroke-dashoffset'))).toBeCloseTo(0, 3)
    rerender(<RingTimer testId="r" remaining={5} total={0} label="x" text="—" />)
    expect(screen.getByTestId('r-text')).toHaveTextContent('—')
    expect(Number(screen.getByTestId('r-arc').getAttribute('stroke-dashoffset'))).toBeCloseTo(c, 3)
  })
})
