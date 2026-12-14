import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { TOUCH_TARGET } from '../ui/button-styles'
import { useToast } from '../ui/toast-context'
import { attendanceKeys, correctRecord, currentSessionsQuery, type RecordStatus } from '../workspace/attendance-api'
import { memberDetailsKey, type MemberDetails } from '../workspace/member-details-api'
import { awardPoints } from '../workspace/students-api'

// The quick toolbar of the student page: present / absent for the session in
// progress (or the latest one) and ±1 participation point, each in one tap,
// with no reason to type. The record change carries a fixed reason (the
// server requires one on a correction); the points go without a note.

type Target = { sessionId: string; at: string | null; group: string; live: boolean; status: RecordStatus | null }

/** The session the toggle acts on: an open session the student is expected in, else the latest session with a record. */
function quickTarget(d: MemberDetails, sessions: { id: string; status: string; group_id: string | null; group_name: string; opened_at: string | null }[] | undefined): Target | null {
  const groups = new Set(d.member.groups.map((g) => g.id))
  const open = sessions?.find((s) => s.status === 'open' && (s.group_id === null || groups.has(s.group_id)))
  if (open) {
    const rec = d.attendance.records.find((r) => r.session_id === open.id)
    return { sessionId: open.id, at: open.opened_at, group: open.group_name, live: true, status: rec?.status ?? null }
  }
  const last = d.attendance.records.find((r) => r.session_status === 'open' || r.session_status === 'closed')
  return last ? { sessionId: last.session_id, at: last.opened_at, group: last.group_name, live: last.session_status === 'open', status: last.status } : null
}

export function StudentQuickBar({ classId, d, writable, onPoints }: { classId: string; d: MemberDetails; writable: boolean; onPoints: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const m = d.member
  const sessions = useQuery({ ...currentSessionsQuery(classId), retry: false })
  const target = quickTarget(d, sessions.data)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: memberDetailsKey(classId, m.member_id) })
    void qc.invalidateQueries({ queryKey: attendanceKeys.current(classId) })
  }
  const mark = useMutation({
    mutationFn: (status: RecordStatus) => correctRecord(qc, classId, target?.sessionId ?? '', m.member_id, status, t('profile.quick.reason')),
    onSuccess: (_r, status) => {
      toast.push({ kind: 'success', message: t('correction.saved', { name: m.name, status: t(`checkIn.status.${status}`) }) })
      refresh()
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, { class_read_only: 'students.error.readOnly' })) }),
  })
  const point = useMutation({
    mutationFn: (value: 1 | -1) => awardPoints(qc, classId, [m.member_id], value, '', crypto.randomUUID()),
    onSuccess: (_n, value) => {
      toast.push({ kind: 'success', message: t(value === 1 ? 'profile.kpi.pointAdded' : 'profile.kpi.pointRemoved', { name: m.name }) })
      refresh()
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, { class_read_only: 'students.error.readOnly' })) }),
  })
  const shown = target?.status === 'present' || target?.status === 'late' ? 'present' : target?.status === 'absent' ? 'absent' : null
  const sessionText = !target
    ? t('profile.quick.noSession')
    : `${target.live ? t('profile.quick.live') : target.at ? t('profile.quick.session', { date: fmt.date(target.at, 'medium') }) : t('profile.quick.live')} · ${target.group || t('attendance.wholeClass')}`
  const canMark = writable && target !== null && !mark.isPending
  const net = d.participation.net
  return (
    <section
      data-testid="student-details-quick"
      aria-label={t('profile.quick.label')}
      className="grid gap-3 rounded-2xl border border-border bg-surface p-3 shadow-sm md:flex md:items-center md:gap-5 md:px-4"
    >
      <div data-testid="student-details-quick-attendance" className="flex min-w-0 items-center justify-between gap-3 md:flex-1">
        <div data-testid="student-details-quick-attendance-text" className="min-w-0">
          <p data-testid="student-details-quick-attendance-label" className="text-body-sm font-semibold">
            {t('profile.kpi.attendance')}
          </p>
          <p data-testid="student-details-quick-session" className="truncate text-caption text-fg-muted">
            {sessionText}
          </p>
        </div>
        <div data-testid="student-details-quick-toggle" role="group" aria-label={t('profile.kpi.attendance')} className="inline-flex shrink-0 gap-0.5 rounded-lg bg-segmented-track p-1">
          {(['present', 'absent'] as const).map((s) => {
            const on = shown === s
            return (
              <button
                key={s}
                data-testid={`student-details-quick-${s}`}
                type="button"
                aria-pressed={on}
                disabled={!canMark}
                onClick={() => !on && mark.mutate(s)}
                className={cn(
                  'inline-flex min-h-8.5 items-center justify-center gap-1.5 rounded-control-sm px-3 text-body-sm whitespace-nowrap transition-[background-color,color,box-shadow] duration-150 ease-out motion-reduce:transition-none disabled:cursor-not-allowed disabled:opacity-60',
                  TOUCH_TARGET,
                  on ? cn('bg-surface font-semibold shadow-xs', s === 'present' ? 'text-success-fg' : 'text-danger-fg') : 'font-medium text-fg-muted enabled:hover:text-fg',
                )}
              >
                <Icon testId={`student-details-quick-${s}-icon`} name={s === 'present' ? 'check' : 'close'} size={15} />
                {t(`checkIn.status.${s}`)}
              </button>
            )
          })}
        </div>
      </div>
      <div data-testid="student-details-quick-divider" aria-hidden="true" className="h-px bg-divider md:h-9 md:w-px" />
      <div data-testid="student-details-quick-points" className="flex min-w-0 items-center justify-between gap-3 md:flex-1">
        <div data-testid="student-details-quick-points-text" className="min-w-0">
          <p data-testid="student-details-quick-points-label" className="text-body-sm font-semibold">
            {t('profile.kpi.participation')}
          </p>
          <p data-testid="student-details-quick-points-net" className="text-caption text-fg-muted tabular-nums">
            <bdi data-testid="student-details-quick-points-value" dir="ltr">{net > 0 ? `+${net}` : net < 0 ? `−${-net}` : '0'}</bdi>
            {t('profile.kpi.unit')}
          </p>
        </div>
        <div data-testid="student-details-quick-points-buttons" className="flex shrink-0 items-center gap-1.5">
          <IconButton testId="student-details-point-minus" label={t('profile.kpi.removePoint')} icon="minus" variant="secondary" size="sm" tone="danger" disabled={!writable || point.isPending} onClick={() => point.mutate(-1)} />
          <IconButton testId="student-details-point-plus" label={t('profile.kpi.addPoint')} icon="plus" variant="secondary" size="sm" tone="success" disabled={!writable || point.isPending} onClick={() => point.mutate(1)} />
          <Button testId="student-details-points-open" size="sm" variant="ghost" icon="star" disabled={!writable} onClick={onPoints}>
            {t('profile.quick.withReason')}
          </Button>
        </div>
      </div>
    </section>
  )
}

