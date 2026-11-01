import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useRef, useState, useSyncExternalStore } from 'react'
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
// virtualized: only the visible ones (and a few around) are in the DOM, so
// 300 students × 30 sessions scroll smoothly. A cell opens the correction
// (M1-T17); the cell and the counts update at once.

export const ROW_HEIGHT = 36
const OVERSCAN = 8
/** Without a layout (tests), the viewport is taken as this tall. */
const FALLBACK_VIEWPORT = 600

const TONE: Record<string, string> = {
  P: 'bg-success-subtle text-success-fg',
  L: 'bg-warning-subtle text-warning-fg',
  A: 'bg-danger-subtle text-danger-fg',
  E: 'bg-brand-subtle text-accent',
  '-': 'text-fg-muted',
  '.': 'text-fg-muted/40',
}

/** The visible window of rows of a scrolled element. */
function useRowWindow(el: React.RefObject<HTMLDivElement | null>, count: number) {
  const subscribe = (cb: () => void) => {
    const node = el.current
    node?.addEventListener('scroll', cb, { passive: true })
    window.addEventListener('resize', cb)
    return () => {
      node?.removeEventListener('scroll', cb)
      window.removeEventListener('resize', cb)
    }
  }
  const scrollTop = useSyncExternalStore(subscribe, () => el.current?.scrollTop ?? 0)
  const height = useSyncExternalStore(subscribe, () => el.current?.clientHeight || FALLBACK_VIEWPORT)
  const first = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN)
  const last = Math.min(count, Math.ceil((scrollTop + height) / ROW_HEIGHT) + OVERSCAN)
  return { first, last }
}

export function AttendanceGrid({ classId, groupId, readOnly }: { classId: string; groupId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const grid = useQuery(gridQuery(classId, groupId))
  const scroller = useRef<HTMLDivElement>(null)
  const [editing, setEditing] = useState<{ session: GridSession; row: RosterRow } | null>(null)
  const students = useMemo(() => grid.data?.students ?? [], [grid.data])
  const sessions = useMemo(() => grid.data?.sessions ?? [], [grid.data])
  const { first, last } = useRowWindow(scroller, students.length)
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

  if (grid.isPending) return <SkeletonText testId="attendance-grid-loading" lines={6} />
  if (grid.isError) return <FormError testId="attendance-grid-error" message={t(errorMessageKey(grid.error))} />
  if (sessions.length === 0 || students.length === 0) {
    return <EmptyState testId="attendance-grid-empty" icon="calendar" title={t('grid.empty')} description={t('grid.emptyHint')} />
  }

  const cellLabel = (r: GridRow, s: GridSession, c: string) =>
    t('grid.cell', {
      name: r.name,
      date: fmt.dateTime(s.opened_at),
      status: c === '.' ? t('grid.notConcerned') : CELL[c] ? t(`checkIn.status.${CELL[c]}`) : t('live.notYet'),
    })
  const template = `minmax(12rem, 16rem) repeat(${sessions.length}, 3.25rem)`

  return (
    <div data-testid="attendance-grid" className="flex flex-col gap-2">
      {(grid.data.truncated.sessions || grid.data.truncated.students) && (
        <p data-testid="attendance-grid-truncated" role="status" className="text-xs text-fg-muted">
          {t('grid.truncated')}
        </p>
      )}
      <div
        ref={scroller}
        data-testid="attendance-grid-scroller"
        role="grid"
        aria-label={t('grid.label')}
        aria-rowcount={students.length + 1}
        aria-colcount={sessions.length + 1}
        className="relative max-h-[70dvh] overflow-auto rounded-xl border border-border"
      >
        <div data-testid="attendance-grid-head" role="row" aria-rowindex={1} className="sticky top-0 z-20 grid border-b border-border bg-surface" style={{ gridTemplateColumns: template }}>
          <div data-testid="attendance-grid-corner" role="columnheader" className="sticky start-0 z-10 bg-surface px-3 py-2 text-xs font-semibold text-fg-muted">
            {t('grid.student')}
          </div>
          {sessions.map((s, j) => (
            <div key={s.id} data-testid={`attendance-grid-col-${s.id}`} role="columnheader" className="flex flex-col items-center px-1 py-1 text-center text-[0.7rem] leading-tight">
              <span data-testid={`attendance-grid-col-${s.id}-date`} className="font-medium">
                {fmt.date(s.opened_at, 'short').slice(0, 5)}
              </span>
              <span data-testid={`attendance-grid-col-${s.id}-group`} className="truncate text-fg-muted" title={s.group_name || t('attendance.wholeClass')}>
                {s.group_name || '∗'}
              </span>
              <span data-testid={`attendance-grid-col-${s.id}-count`} className="tabular-nums text-fg-muted" dir="ltr">
                {counts[j]!.came}/{counts[j]!.expected}
              </span>
            </div>
          ))}
        </div>
        <div data-testid="attendance-grid-body" className="relative" style={{ height: students.length * ROW_HEIGHT }}>
          {students.slice(first, last).map((r, k) => {
            const i = first + k
            return (
              <div
                key={r.member_id}
                data-testid={`attendance-grid-row-${r.member_id}`}
                role="row"
                aria-rowindex={i + 2}
                className="absolute inset-x-0 grid border-b border-border"
                style={{ top: i * ROW_HEIGHT, height: ROW_HEIGHT, gridTemplateColumns: template }}
              >
                <div data-testid={`attendance-grid-row-${r.member_id}-name`} role="rowheader" className="sticky start-0 z-10 truncate bg-surface px-3 py-2 text-sm">
                  {r.name}
                </div>
                {sessions.map((s, j) => {
                  const c = r.cells[j] ?? '.'
                  const editable = !readOnly && c !== '.'
                  return (
                    <div key={s.id} role="gridcell" data-testid={`attendance-grid-cell-${r.member_id}-${s.id}-wrap`} className="flex items-center justify-center p-0.5">
                      <button
                        type="button"
                        data-testid={`attendance-grid-cell-${r.member_id}-${s.id}`}
                        data-cell={c}
                        disabled={!editable}
                        aria-label={cellLabel(r, s, c)}
                        onClick={() =>
                          setEditing({ session: s, row: { member_id: r.member_id, name: r.name, status: CELL[c] ?? null, checked_in_at: null, source: null } })
                        }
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
          })}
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
