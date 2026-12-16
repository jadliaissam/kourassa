import type { BookCategory, BookColumn, BookStudent, BookSummary, Gradebook, Readiness } from '../workspace/gradebook-api'

// A fake server's gradebook (UX11-T01s): what the real one adds to the lines
// and columns it is given (the columns' missing, pending and readiness, the
// summary), computed from them by the spec's rules, so a test lists only what
// it is about.

// final_at left out: a column counted in the gradebook (the columns before GF-T01 all are).
export type BookColumnInput = Omit<BookColumn, 'excluded' | 'missing' | 'pending' | 'readiness' | 'final_at'> & Partial<Pick<BookColumn, 'excluded' | 'missing' | 'pending' | 'readiness' | 'final_at'>>

export const FINAL_AT = '2026-11-01T08:00:00Z'
export type BookInput = Omit<Gradebook, 'columns' | 'summary'> & { columns: BookColumnInput[]; excluded?: string[] }

function readinessOf(c: { to_grade?: number; graded: number; missing: number; pending: number }): Readiness {
  if ((c.to_grade ?? 0) > 0) return 'to_grade'
  if (c.graded === 0 && c.missing === 0) return 'empty'
  if (c.graded === 0) return 'check'
  return c.pending > 0 ? 'pending' : 'ready'
}

export function summaryOf(columns: BookColumn[], students: BookStudent[], categories: BookCategory[]): BookSummary {
  const finals = students.map((s) => s.final).filter((f): f is number => f !== null)
  const drafts = columns.filter((c) => c.published_at === null)
  return {
    students: students.length,
    class_average: finals.length ? finals.reduce((a, b) => a + b, 0) / finals.length : null,
    with_final: finals.length,
    validated: students.filter((s) => s.passed === true).length,
    with_to_grade: students.filter((s) => s.cells.some((c) => c.to_grade)).length,
    with_missing: students.filter((s) => s.cells.some((c) => c.status === 'missing')).length,
    to_grade: columns.reduce((n, c) => n + (c.to_grade ?? 0), 0),
    drafts: drafts.length,
    ready: drafts.filter((c) => c.readiness === 'ready').length,
    provisional: columns.filter((c) => c.final_at === null).length,
    provisional_ready: columns.filter((c) => c.final_at === null && c.readiness === 'ready').length,
    counted_categories: categories.filter((_, i) => students.some((s) => (s.averages[i] ?? null) !== null)).map((c) => c.id),
  }
}

/** The gradebook the server would answer for these columns and lines. */
export function completeBook({ excluded: out = [], ...b }: BookInput): Gradebook {
  const columns = b.columns.map((c, j): BookColumn => {
    const missing = c.missing ?? b.students.filter((s) => s.cells[j]?.status === 'missing').length
    const pending = c.pending ?? b.students.filter((s) => s.cells[j]?.status === 'pending').length
    return { ...c, final_at: c.final_at === undefined ? FINAL_AT : c.final_at, excluded: c.excluded ?? out.includes(c.id), missing, pending, readiness: c.readiness ?? readinessOf({ to_grade: c.to_grade, graded: c.graded, missing, pending }) }
  })
  return { ...b, columns, summary: summaryOf(columns, b.students, b.categories) }
}
