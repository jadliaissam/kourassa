import type { ReactNode } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'
import { Menu } from './Menu'
import type { TableSort } from './table-sort'

export type { SortDirection, TableSort } from './table-sort'

export interface TableColumn<T> {
  /** Used in test ids (`${testId}-cell-${rowKey}-${key}`); kebab-case. */
  key: string
  header: string
  cell: (row: T) => ReactNode
  /** Column text alignment in logical terms. */
  align?: 'start' | 'end'
  /** The header becomes a sort button (with `sort` and `onSortChange` on the table). */
  sortable?: boolean
  /** A fixed column width (a Tailwind width class: `w-33`). */
  widthClassName?: string
}

export interface TableSelection<T> {
  /** Row keys currently selected (all pages: the header box reflects the visible rows). */
  selected: ReadonlySet<string>
  onChange: (selected: Set<string>) => void
  /** Accessible name of a row's box ("Sélectionner Achraf Naciri"). */
  rowLabel: (row: T) => string
  /** Accessible name of the header box ("Tout sélectionner"). */
  allLabel: string
}

export interface TableRowActions<T> {
  /** Accessible name of the row's trigger ("Actions pour Achraf Naciri"). */
  label: (row: T) => string
  /** The menu's items (MenuItem with the `close` it is given); null for a row without actions. */
  items: (row: T, close: () => void) => ReactNode
  /** Visually hidden header of the column ("Actions"). */
  header: string
}

/** Row heights: `sm` 44px (Gradebook), `md` 54px (Assignment, QuizResults; default), `lg` 64px (Students). */
export type TableDensity = 'sm' | 'md' | 'lg'

interface TableProps<T> {
  /**
   * data-testid of the <table>. Parts: `-card`, `-scroll`, `-caption`, `-head`, `-head-row`,
   * `-head-${key}` (`-head-${key}-sort`, `-head-${key}-arrow` when sortable), `-head-select`,
   * `-head-actions`, `-body`, `-row-${rowKey}`, `-cell-${rowKey}-${key}`, `-select-${rowKey}`,
   * `-actions-${rowKey}`, `-toolbar`, `-footer`, `-empty`.
   */
  testId: string
  columns: TableColumn<T>[]
  rows: T[]
  rowKey: (row: T) => string
  /** Visually hidden table title for assistive tech. */
  caption: string
  /** Rendered instead of the table when there are no rows (usually an EmptyState). */
  empty?: ReactNode
  /** The current sort (the caller orders the rows: `sortRows` helps). */
  sort?: TableSort
  /** Called with the next sort when a sortable header is pressed (asc first, then it toggles). */
  onSortChange?: (sort: TableSort) => void
  /** A leading column of checkboxes (Students, StudentsImport, QuestionBank). */
  selection?: TableSelection<T>
  /** A trailing "more" button per row that opens a menu (Students, Session). */
  rowActions?: TableRowActions<T>
  /** The first column (after the checkboxes) stays in place while the table scrolls sideways (Gradebook). */
  stickyFirstColumn?: boolean
  density?: TableDensity
  /** Inside the card, above the table (the SelectionBar). */
  toolbar?: ReactNode
  /** Inside the card, under the table (Pagination, ShowAllFooter). */
  footer?: ReactNode
  /** Classes of the scrolled table (a `min-w-*` that makes it scroll sideways before it squeezes). */
  tableClassName?: string
}

const HEIGHT: Record<TableDensity, string> = { sm: 'h-11', md: 'h-13.5', lg: 'h-16' }
const ARIA_SORT = { asc: 'ascending', desc: 'descending' } as const

// Cells are 5px a side (the artboards' 10px column gap) and 16px at the row's ends.
const CELL = 'px-1.25 first:ps-4 last:pe-4'
// A sticky cell paints its row's background over what scrolls under it.
const STICKY = 'sticky z-1 bg-inherit'

/**
 * The data table (DataTable in the design spec; UX0-T07 restyle): a white
 * r18 bordered card; the header row 36px, 12px 600 muted on surface-subtle;
 * 13px cells, rows separated by the divider, hovered rows surface-subtle,
 * selected ones row-selected. Optional: sortable headers (a button in the
 * header, aria-sort on the column), a checkbox column, a sticky first column,
 * a row action menu, a toolbar above (SelectionBar) and a footer below
 * (Pagination). The table scrolls sideways inside the card on narrow screens.
 */
export function Table<T>({
  testId,
  columns,
  rows,
  rowKey,
  caption,
  empty,
  sort,
  onSortChange,
  selection,
  rowActions,
  stickyFirstColumn = false,
  density = 'md',
  toolbar,
  footer,
  tableClassName,
}: TableProps<T>) {
  if (rows.length === 0 && empty) {
    return (
      <div data-testid={`${testId}-empty`} className="rounded-3xl border border-border bg-surface">
        {empty}
      </div>
    )
  }
  const keys = rows.map(rowKey)
  const selectedHere = selection ? keys.filter((k) => selection.selected.has(k)).length : 0
  const allSelected = selectedHere > 0 && selectedHere === keys.length
  const toggleAll = () => {
    if (!selection) return
    const next = new Set(selection.selected)
    for (const k of keys) {
      if (allSelected) next.delete(k)
      else next.add(k)
    }
    selection.onChange(next)
  }
  const toggle = (k: string) => {
    if (!selection) return
    const next = new Set(selection.selected)
    if (next.has(k)) next.delete(k)
    else next.add(k)
    selection.onChange(next)
  }
  // The sticky first column sits after the 44px checkbox column when there is one.
  const firstSticky = stickyFirstColumn ? cn(STICKY, selection ? 'start-11' : 'start-0') : undefined
  const selectSticky = stickyFirstColumn ? cn(STICKY, 'start-0') : undefined

  return (
    <div data-testid={`${testId}-card`} className="overflow-hidden rounded-3xl border border-border bg-surface">
      {toolbar && (
        <div data-testid={`${testId}-toolbar`} className="contents">
          {toolbar}
        </div>
      )}
      <div data-testid={`${testId}-scroll`} className="overflow-x-auto">
        <table data-testid={testId} className={cn('w-full border-collapse text-body-sm text-fg', tableClassName)}>
          <caption data-testid={`${testId}-caption`} className="sr-only">
            {caption}
          </caption>
          <thead data-testid={`${testId}-head`} className="text-caption font-semibold text-fg-muted">
            <tr data-testid={`${testId}-head-row`} className={cn('bg-surface-subtle', toolbar ? 'border-t border-divider' : undefined)}>
              {selection && (
                <th data-testid={`${testId}-head-select`} scope="col" className={cn('h-9 w-11 ps-2', selectSticky)}>
                  <label data-testid={`${testId}-head-select-box`} className={BOX_TARGET}>
                    <input
                      data-testid={`${testId}-select-all`}
                      type="checkbox"
                      aria-label={selection.allLabel}
                      checked={allSelected}
                      ref={(el) => {
                        if (el) el.indeterminate = selectedHere > 0 && !allSelected
                      }}
                      onChange={toggleAll}
                      className={BOX}
                    />
                  </label>
                </th>
              )}
              {columns.map((c, i) => {
                const sorted = sort?.key === c.key ? sort.direction : undefined
                const sortable = c.sortable && onSortChange
                return (
                  <th
                    key={c.key}
                    data-testid={`${testId}-head-${c.key}`}
                    scope="col"
                    aria-sort={sortable ? (sorted ? ARIA_SORT[sorted] : 'none') : undefined}
                    className={cn('h-9 whitespace-nowrap', CELL, selection && i === 0 && 'ps-1.25', c.align === 'end' ? 'text-end' : 'text-start', c.widthClassName, i === 0 && firstSticky)}
                  >
                    {sortable ? (
                      <button
                        type="button"
                        data-testid={`${testId}-head-${c.key}-sort`}
                        onClick={() => onSortChange({ key: c.key, direction: sorted === 'asc' ? 'desc' : 'asc' })}
                        className={cn(
                          'inline-flex items-center gap-1 rounded-2xs font-semibold transition-colors duration-150 hover:text-fg focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none pointer-coarse:min-h-11',
                          sorted && 'text-fg-secondary',
                          c.align === 'end' && 'flex-row-reverse',
                        )}
                      >
                        {c.header}
                        <span data-testid={`${testId}-head-${c.key}-arrow`} aria-hidden="true" className={cn('inline-block w-2.5 text-center', !sorted && 'opacity-0')}>
                          {sorted === 'desc' ? '↓' : '↑'}
                        </span>
                      </button>
                    ) : (
                      c.header
                    )}
                  </th>
                )
              })}
              {rowActions && (
                <th data-testid={`${testId}-head-actions`} scope="col" className={cn('h-9 w-12', CELL)}>
                  <span data-testid={`${testId}-head-actions-label`} className="sr-only">
                    {rowActions.header}
                  </span>
                </th>
              )}
            </tr>
          </thead>
          <tbody data-testid={`${testId}-body`}>
            {rows.map((row, r) => {
              const id = keys[r]!
              const checked = selection?.selected.has(id) ?? false
              return (
                <tr
                  key={id}
                  data-testid={`${testId}-row-${id}`}
                  className={cn(
                    'border-t border-divider transition-colors duration-100 motion-reduce:transition-none',
                    checked ? 'bg-row-selected' : 'bg-surface hover:bg-surface-subtle',
                  )}
                >
                  {selection && (
                    <td data-testid={`${testId}-select-cell-${id}`} className={cn('w-11 ps-2', HEIGHT[density], selectSticky)}>
                      <label data-testid={`${testId}-select-box-${id}`} className={BOX_TARGET}>
                        <input
                          data-testid={`${testId}-select-${id}`}
                          type="checkbox"
                          aria-label={selection.rowLabel(row)}
                          checked={checked}
                          onChange={() => toggle(id)}
                          className={BOX}
                        />
                      </label>
                    </td>
                  )}
                  {columns.map((c, i) => (
                    <td
                      key={c.key}
                      data-testid={`${testId}-cell-${id}-${c.key}`}
                      className={cn(HEIGHT[density], CELL, selection && i === 0 && 'ps-1.25', c.align === 'end' ? 'text-end' : 'text-start', c.widthClassName, i === 0 && firstSticky)}
                    >
                      {c.cell(row)}
                    </td>
                  ))}
                  {rowActions && (
                    <td data-testid={`${testId}-actions-cell-${id}`} className={cn('w-12 text-end', HEIGHT[density], CELL)}>
                      <RowMenu testId={`${testId}-actions-${id}`} label={rowActions.label(row)}>
                        {(close) => rowActions.items(row, close)}
                      </RowMenu>
                    </td>
                  )}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {footer && (
        <div data-testid={`${testId}-footer`} className="contents">
          {footer}
        </div>
      )}
    </div>
  )
}

// The native 18px box in the accent (as Checkbox draws it).
const BOX = 'size-4.5 cursor-pointer accent-brand disabled:cursor-not-allowed disabled:opacity-50'
// The box's label fills the cell: a 44px target on touch screens.
const BOX_TARGET = 'flex cursor-pointer items-center justify-center pointer-coarse:min-h-11 pointer-coarse:min-w-11'

/** The row's "more" trigger: a 36px r9 ghost button with the 18px dots (the artboards' row actions). */
function RowMenu({ testId, label, children }: { testId: string; label: string; children: (close: () => void) => ReactNode }) {
  return (
    <span data-testid={`${testId}-wrap`} className="inline-flex justify-end">
      <Menu
        testId={testId}
        label={label}
        fixed
        trigger={<Icon testId={`${testId}-icon`} name="more" size={18} />}
        triggerClassName="size-9 rounded-control-sm text-fg-muted hover:bg-surface-muted hover:text-fg pointer-coarse:size-11"
      >
        {children}
      </Menu>
    </span>
  )
}
