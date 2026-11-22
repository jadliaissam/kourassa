import { useQuery, useQueryClient } from '@tanstack/react-query'
import { memo, useCallback, useMemo, useState, useSyncExternalStore } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { cn } from '../ui/cn'
import { CELL, gridQuery, patchGridCell, type GridRow, type GridSession, type RosterRow } from '../workspace/attendance-api'
import { CorrectionModal } from './CorrectionModal'

// The students × sessions grid (M1-T18): one row per student, one column per
// opened session (oldest first), the counts under each date. Rows are
// virtualized: only the visible ones (and a few around, and the one holding
// the focus) are in the DOM, and the window moves only when a row boundary
// is crossed, so 300 students × 30 sessions scroll smoothly. A cell opens the
// correction (M1-T17); the cell and the counts update at once. Table
// semantics (role="table"): every editable cell is a button in tab order.

export const ROW_HEIGHT = 36
const OVERSCAN = 8
/** Without a layout (tests), the viewport is taken as this tall. */
const FALLBACK_VIEWPORT = 600
/**
 * Column widths, as CSS variables on the scroller so the header, the rows and
 * the total width read the same values: the sticky name column is narrow on a
 * phone (the names truncate; the full one is the cell's title and the
 * buttons' label) and wide from 768px; a session column is a little narrower
 * on a phone, so that four or more fit beside the names at 360px.
 */
export const GRID_VARS = '[--grid-name:7rem] [--grid-session:3rem] md:[--grid-name:16rem] md:[--grid-session:3.25rem]'
const NAME_COL = 'var(--grid-name)'
const SESSION_COL = 'var(--grid-session)'

const TONE: Record<string, string> = {
  P: 'bg-success-subtle text-success-fg',
  L: 'bg-warning-subtle text-warning-fg',
  A: 'bg-danger-subtle text-danger-fg',
  E: 'bg-brand-subtle text-accent',
  '-': 'text-fg-muted',
  '.': 'text-fg-muted/40',
}

/** The first visible row of a scrolled node; it changes only at a row boundary. */
function useFirstRow(node: HTMLDivElement | null) {
  const subscribe = useCallback(
    (cb: () => void) => {
      node?.addEventListener('scroll', cb, { passive: true })
      window.addEventListener('resize', cb)
      return () => {
        node?.removeEventListener('scroll', cb)
        window.removeEventListener('resize', cb)
      }
    },
    [node],
  )
  const top = useSyncExternalStore(subscribe, () => Math.floor((node?.scrollTop ?? 0) / ROW_HEIGHT))
  const rows = useSyncExternalStore(subscribe, () => Math.ceil((node?.clientHeight || FALLBACK_VIEWPORT) / ROW_HEIGHT))
  return { top, rows }
}

interface Column {
  session: GridSession
  dayMonth: string
  dateTime: string
}

export function AttendanceGrid({ classId, groupId, readOnly }: { classId: string; groupId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const grid = useQuery(gridQuery(classId, groupId))
  // A callback ref (state): the scroller appears after the loading state.
  const [scroller, setScroller] = useState<HTMLDivElement | null>(null)
  const [editing, setEditing] = useState<{ session: GridSession; row: RosterRow } | null>(null)
  const [focusedRow, setFocusedRow] = useState<number | null>(null)
  const students = useMemo(() => grid.data?.students ?? [], [grid.data])
  const sessions = useMemo(() => grid.data?.sessions ?? [], [grid.data])
  // Labels once per column, not per cell and render.
  const columns = useMemo<Column[]>(
    () => sessions.map((s) => ({ session: s, dayMonth: fmt.dayMonth(s.opened_at), dateTime: fmt.dateTime(s.opened_at) })),
    [sessions, fmt],
  )
  const { top, rows: visible } = useFirstRow(scroller)
  const first = Math.max(0, top - OVERSCAN)
  const last = Math.min(students.length, top + visible + OVERSCAN)
  const counts = useMemo(
    () =>
      sessions.map((_, j) => {
        let came = 0
        let expected = 0
        for (const r of students) {
          const c = r.cells[j]
          if (c === 'P' || c === 'L') came++
          if (c !== '.') expected++
        }
        return { came, expected }
      }),
    [sessions, students],
  )
  const onEdit = useCallback((session: GridSession, r: GridRow, c: string) => {
    setEditing({ session, row: { member_id: r.member_id, name: r.name, status: CELL[c] ?? null, checked_in_at: null, source: null } })
  }, [])

  if (grid.isPending) return <SkeletonText testId="attendance-grid-loading" lines={6} />
  if (grid.isError) return <FormError testId="attendance-grid-error" message={t(errorMessageKey(grid.error))} />
  if (sessions.length === 0 || students.length === 0) {
    return <EmptyState testId="attendance-grid-empty" icon="calendar" title={t('grid.empty')} description={t('grid.emptyHint')} />
  }

  // Every row and the header are as wide as the whole table, so the sticky
  // name column and header stay put when scrolled sideways (both directions).
  const width = `calc(${NAME_COL} + ${sessions.length} * ${SESSION_COL})`
  const template = `${NAME_COL} repeat(${sessions.length}, ${SESSION_COL})`
  // The rows in the window, and the focused one even outside it (its focus
  // must not fall to the page when it scrolls away).
  const indexes: number[] = []
  for (let i = first; i < last; i++) indexes.push(i)
  if (focusedRow !== null && focusedRow < students.length && (focusedRow < first || focusedRow >= last)) indexes.push(focusedRow)

  return (
    <div data-testid="attendance-grid" className="flex flex-col gap-2">
      {(grid.data.truncated.sessions || grid.data.truncated.students) && (
        <p data-testid="attendance-grid-truncated" role="status" className="text-xs text-fg-muted">
          {t('grid.truncated')}
        </p>
      )}
      <div
        ref={setScroller}
        data-testid="attendance-grid-scroller"
        role="table"
        aria-label={t('grid.label')}
        aria-rowcount={students.length + 1}
        aria-colcount={sessions.length + 1}
        className={cn('relative max-h-[70dvh] overflow-auto rounded-xl border border-border', GRID_VARS)}
      >
        <div
          data-testid="attendance-grid-head"
          role="row"
          aria-rowindex={1}
          className="sticky top-0 z-20 grid border-b border-border bg-surface"
          style={{ gridTemplateColumns: template, width }}
        >
          <div data-testid="attendance-grid-corner" role="columnheader" className="sticky start-0 z-10 bg-surface px-2 py-2 text-xs font-semibold text-fg-muted md:px-3">
            {t('grid.student')}
          </div>
          {columns.map((col, j) => (
            <div
              key={col.session.id}
              data-testid={`attendance-grid-col-${col.session.id}`}
              role="columnheader"
              title={col.dateTime}
              className="flex flex-col items-center px-1 py-1 text-center text-[0.7rem] leading-tight"
            >
              <span data-testid={`attendance-grid-col-${col.session.id}-date`} className="font-medium tabular-nums">
                {col.dayMonth}
              </span>
              <span data-testid={`attendance-grid-col-${col.session.id}-group`} className="w-full truncate text-fg-muted">
                {col.session.group_name || '∗'}
              </span>
              <span data-testid={`attendance-grid-col-${col.session.id}-count`} className="tabular-nums text-fg-muted" dir="ltr">
                {counts[j]!.came}/{counts[j]!.expected}
              </span>
            </div>
          ))}
        </div>
        <div data-testid="attendance-grid-body" role="rowgroup" className="relative" style={{ height: students.length * ROW_HEIGHT, width }}>
          {indexes.map((i) => (
            <Row
              key={students[i]!.member_id}
              index={i}
              row={students[i]!}
              columns={columns}
              template={template}
              readOnly={readOnly}
              onEdit={onEdit}
              onFocusRow={setFocusedRow}
            />
          ))}
        </div>
      </div>
      <p data-testid="attendance-grid-legend" className="text-xs text-fg-muted">
        {t('grid.legend')}
      </p>
      <CorrectionModal
        classId={classId}
        sessionId={editing?.session.id ?? ''}
        row={editing?.row ?? null}
        onClose={() => setEditing(null)}
        onSaved={(status) => editing && patchGridCell(qc, classId, editing.session.id, editing.row.member_id, status)}
      />
    </div>
  )
}

/** One student's row; re-rendered only when its cells (or the columns) change. */
const Row = memo(function Row({
  index,
  row: r,
  columns,
  template,
  readOnly,
  onEdit,
  onFocusRow,
}: {
  index: number
  row: GridRow
  columns: Column[]
  template: string
  readOnly: boolean
  onEdit: (s: GridSession, r: GridRow, c: string) => void
  onFocusRow: (i: number | null) => void
}) {
  const { t } = useI18n()
  return (
    <div
      data-testid={`attendance-grid-row-${r.member_id}`}
      role="row"
      aria-rowindex={index + 2}
      onFocus={() => onFocusRow(index)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) onFocusRow(null)
      }}
      className="absolute inset-x-0 grid border-b border-border"
      style={{ top: index * ROW_HEIGHT, height: ROW_HEIGHT, gridTemplateColumns: template }}
    >
      <div data-testid={`attendance-grid-row-${r.member_id}-name`} role="rowheader" title={r.name} className="sticky start-0 z-10 truncate bg-surface px-2 py-2 text-sm max-md:text-xs md:px-3">
        {r.name}
      </div>
      {columns.map((col, j) => {
        const c = r.cells[j] ?? '.'
        const editable = !readOnly && c !== '.'
        const status = c === '.' ? t('grid.notConcerned') : CELL[c] ? t(`checkIn.status.${CELL[c]}`) : t('live.notYet')
        return (
          <div key={col.session.id} role="cell" data-testid={`attendance-grid-cell-${r.member_id}-${col.session.id}-wrap`} className="flex items-center justify-center p-0.5">
            <button
              type="button"
              data-testid={`attendance-grid-cell-${r.member_id}-${col.session.id}`}
              data-cell={c}
              disabled={!editable}
              aria-label={t('grid.cell', { name: r.name, date: col.dateTime, status })}
              onClick={() => onEdit(col.session, r, c)}
              className={cn(
                'size-8 rounded-md text-xs font-semibold transition-colors duration-150 motion-reduce:transition-none',
                TONE[c],
                editable && 'hover:ring-2 hover:ring-ring focus-visible:outline-2 focus-visible:outline-ring',
              )}
            >
              {c === '.' ? '' : c === '-' ? '·' : t(`grid.letter.${c as 'P' | 'L' | 'A' | 'E'}`)}
            </button>
          </div>
        )
      })}
    </div>
  )
})
