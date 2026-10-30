import type { ReactNode } from 'react'
import { cn } from './cn'

export interface TableColumn<T> {
  /** Used in test ids (`${testId}-cell-${rowKey}-${key}`); kebab-case. */
  key: string
  header: string
  cell: (row: T) => ReactNode
  /** Column text alignment in logical terms. */
  align?: 'start' | 'end'
}

interface TableProps<T> {
  /**
   * data-testid of the <table>. Parts: `-scroll`, `-head`, `-head-${key}`,
   * `-body`, `-row-${rowKey}`, `-cell-${rowKey}-${key}`, `-empty`.
   */
  testId: string
  columns: TableColumn<T>[]
  rows: T[]
  rowKey: (row: T) => string
  /** Visually hidden table title for assistive tech. */
  caption: string
  /** Rendered instead of the table when there are no rows (usually an EmptyState). */
  empty?: ReactNode
}

export function Table<T>({ testId, columns, rows, rowKey, caption, empty }: TableProps<T>) {
  if (rows.length === 0 && empty) {
    return (
      <div data-testid={`${testId}-empty`} className="rounded-lg border border-border bg-surface">
        {empty}
      </div>
    )
  }
  return (
    <div data-testid={`${testId}-scroll`} className="overflow-x-auto rounded-xl border border-border bg-surface shadow-sm">
      <table data-testid={testId} className="w-full border-collapse text-sm">
        <caption data-testid={`${testId}-caption`} className="sr-only">
          {caption}
        </caption>
        <thead data-testid={`${testId}-head`} className="bg-surface-muted text-fg-muted">
          <tr data-testid={`${testId}-head-row`}>
            {columns.map((c) => (
              <th
                key={c.key}
                data-testid={`${testId}-head-${c.key}`}
                scope="col"
                className={cn('px-4 py-2.5 font-medium', c.align === 'end' ? 'text-end' : 'text-start')}
              >
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody data-testid={`${testId}-body`}>
          {rows.map((row) => {
            const id = rowKey(row)
            return (
              <tr key={id} data-testid={`${testId}-row-${id}`} className="border-t border-border transition-colors duration-100 hover:bg-surface-muted motion-reduce:transition-none">
                {columns.map((c) => (
                  <td
                    key={c.key}
                    data-testid={`${testId}-cell-${id}-${c.key}`}
                    className={cn('px-4 py-3', c.align === 'end' ? 'text-end' : 'text-start')}
                  >
                    {c.cell(row)}
                  </td>
                ))}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
