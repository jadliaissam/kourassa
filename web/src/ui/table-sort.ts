export type SortDirection = 'asc' | 'desc'

export interface TableSort {
  key: string
  direction: SortDirection
}

/**
 * Orders rows for a table's sort: numbers by value, strings with the
 * locale's collation (accents and case folded, digits numeric). Rows whose
 * value is null or undefined go last in both directions.
 */
export function sortRows<T>(rows: readonly T[], sort: TableSort | undefined, value: (row: T, key: string) => string | number | null | undefined, locale?: string): T[] {
  if (!sort) return [...rows]
  const collator = new Intl.Collator(locale, { sensitivity: 'base', numeric: true })
  const sign = sort.direction === 'asc' ? 1 : -1
  return [...rows].sort((a, b) => {
    const x = value(a, sort.key)
    const y = value(b, sort.key)
    if (x == null || y == null) return x == null ? (y == null ? 0 : 1) : -1
    const d = typeof x === 'number' && typeof y === 'number' ? x - y : collator.compare(String(x), String(y))
    return d * sign
  })
}
