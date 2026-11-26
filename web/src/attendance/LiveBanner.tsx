import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { useToast } from '../ui/toast-context'
import { useNow } from '../ui/useNow'
import { cancellable, closeSession, sessionError, type AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import { formatDuration } from '../i18n/format'
import { CancelSessionDialog } from './CancelSession'

/** Now (ms), once a second. */
function useSecondTick(): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [])
  return now
}

/**
 * The banner of an open session (Presence): who has arrived, the late
 * countdown, the counts, and the way to the live screen. The totals come from
 * the class list (`total`: the students it expects, null when not known): the
 * live roster itself is the live screen's.
 */
export function LiveBanner({ cls, session: s, total, orgId, readOnly }: { cls: SchoolClass; session: AttendanceSession; total: number | null; orgId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const endNow = useNow([s.ends_at])
  const canCancel = !readOnly && cancellable(s.status, s.ends_at, endNow)
  const lateAt = s.opened_at ? Date.parse(s.opened_at) + s.late_after_minutes * 60_000 : 0
  const now = useSecondTick()
  const untilLate = Math.max(0, Math.ceil((lateAt - now) / 1000))
  const arrived = s.present + s.late
  const expected = total !== null ? Math.max(total, arrived) : null
  const pct = (n: number) => (expected ? Math.min(100, (n / expected) * 100) : 0)
  const close = useMutation({
    mutationFn: () => closeSession(queryClient, cls.id, s.id),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('attendance.done.close') })
    },
    onError: (err) => {
      setConfirming(false)
      toast.push({ kind: 'error', message: t(sessionError(err)!.key) })
    },
  })
  const id = s.id
  const group = s.group_id ? s.group_name : t('attendance.wholeClass')
  const origin = s.slot_id ? t('attendance.live.fromTimetable') : s.auto_opened ? t('attendance.live.autoOpened') : null
  return (
    <section
      data-testid={`attendance-session-${id}`}
      aria-label={t('attendance.live.label', { group })}
      className="flex flex-wrap items-center gap-x-5 gap-y-3.5 rounded-4xl bg-live px-4 py-4 text-brand-fg md:px-5 md:py-4.5"
    >
      <div data-testid={`attendance-session-${id}-text`} className="min-w-0 flex-[1_1_16rem] md:flex-[1_1_20rem]">
        <p data-testid={`attendance-session-${id}-title`} className="flex items-center gap-2.5 text-caption font-bold tracking-[0.08em] text-live-fg uppercase">
          <span aria-hidden="true" data-testid={`attendance-session-${id}-dot`} className="size-2.5 shrink-0 rounded-full bg-live-dot ring-4 ring-live-dot/20" />
          <span data-testid={`attendance-session-${id}-status`}>{t('attendance.status.open')}</span>
          <span data-testid={`attendance-session-${id}-open-call`}>· {t('attendance.live.callOpen')}</span>
        </p>
        <p data-testid={`attendance-session-${id}-group`} className="mt-1.5 font-display text-title-2 font-semibold">
          {group}
          {s.room && <span data-testid={`attendance-session-${id}-room`}> · {t('timetable.room', { room: s.room })}</span>}
        </p>
        <p data-testid={`attendance-session-${id}-when`} className="mt-0.5 text-body-sm text-live-fg">
          {fmt.time(s.opened_at!)} – {fmt.time(s.ends_at)} · {t('attendance.lateAfter', { minutes: fmt.number(s.late_after_minutes) })}
          {origin && ` · ${origin}`}
        </p>
      </div>
      <div data-testid={`attendance-session-${id}-progress`} className="min-w-0 flex-[1_1_14rem] md:flex-[1_1_16rem]">
        <p data-testid={`attendance-session-${id}-figures`} className="flex flex-wrap items-baseline justify-between gap-x-3 text-body-sm">
          <span data-testid={`attendance-session-${id}-arrived`}>
            <strong data-testid={`attendance-session-${id}-arrived-count`} className="text-heading-lg tabular-nums">{fmt.number(arrived)}</strong>
            {expected !== null && <span data-testid={`attendance-session-${id}-expected`}> / {fmt.number(expected)}</span>} {t('attendance.live.arrived')}
          </span>
          <span data-testid={`attendance-session-${id}-late-countdown`} className="text-live-fg tabular-nums">
            {untilLate > 0 ? t('projector.lateIn', { time: formatDuration(fmt, untilLate, { clock: true }) }) : t('projector.lateNow')}
          </span>
        </p>
        <div data-testid={`attendance-session-${id}-bar`} aria-hidden="true" className="mt-2 flex h-2 overflow-hidden rounded-pill bg-brand-fg/15">
          <span data-testid={`attendance-session-${id}-bar-present`} className="bg-live-bar" style={{ inlineSize: `${pct(s.present)}%` }} />
          <span data-testid={`attendance-session-${id}-bar-late`} className="bg-warning-bright" style={{ inlineSize: `${pct(s.late)}%` }} />
        </div>
        <p data-testid={`attendance-session-${id}-counts`} className="mt-1.5 text-caption text-live-fg">
          {t('attendance.live.counts', { present: fmt.number(s.present), late: fmt.number(s.late) })}
          {expected !== null && ` · ${t('attendance.live.missing', { count: fmt.number(Math.max(0, expected - arrived)) })}`}
        </p>
      </div>
      <div data-testid={`attendance-session-${id}-actions`} className="flex w-full flex-wrap items-center gap-2 md:w-auto">
        <Link
          data-testid={`attendance-session-${id}-live`}
          to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
          params={{ orgId, classId: cls.id, sessionId: id }}
          className={cn(buttonClasses('secondary', 'hero'), 'border-transparent bg-brand-fg font-bold text-live hover:bg-brand-fg/90 max-md:flex-1')}
        >
          {t('attendance.live.openCall')}
          <Icon testId={`attendance-session-${id}-live-icon`} name="chevronRight" size={16} mirror />
        </Link>
        {/* The phone's own entry: the session screen as a remote (one student at a time). */}
        <Link
          data-testid={`attendance-session-${id}-remote`}
          to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
          params={{ orgId, classId: cls.id, sessionId: id }}
          search={{ remote: true }}
          className={cn(buttonClasses('ghost', 'md'), 'text-brand-fg hover:bg-brand-fg/10 md:hidden')}
        >
          <Icon testId={`attendance-session-${id}-remote-icon`} name="hand" size={16} />
          {t('live.remote')}
        </Link>
        <Link
          data-testid={`attendance-session-${id}-project`}
          to="/workspace/$orgId/classes/$classId/sessions/$sessionId/projector"
          params={{ orgId, classId: cls.id, sessionId: id }}
          className={cn(buttonClasses('ghost', 'md'), 'text-brand-fg hover:bg-brand-fg/10 max-md:hidden')}
        >
          <Icon testId={`attendance-session-${id}-project-icon`} name="monitor" size={16} />
          {t('projector.open')}
        </Link>
        {!readOnly && (
          <Button testId={`attendance-session-${id}-close`} variant="ghost" size="md" className="text-brand-fg hover:bg-brand-fg/10" onClick={() => setConfirming(true)}>
            {t('attendance.close')}
          </Button>
        )}
        {canCancel && (
          <Button testId={`attendance-session-${id}-cancel`} variant="ghost" size="md" className="text-brand-fg hover:bg-brand-fg/10" onClick={() => setCancelling(true)}>
            {t('attendance.cancel.action')}
          </Button>
        )}
      </div>
      {cancelling && <CancelSessionDialog testId={`attendance-session-${id}-cancel-dialog`} classId={cls.id} sessionId={id} onClose={() => setCancelling(false)} />}
      <ConfirmModal
        testId={`attendance-session-${id}-confirm`}
        open={confirming}
        title={t('attendance.close')}
        body={t('attendance.closeBody')}
        confirmLabel={t('attendance.close')}
        pending={close.isPending}
        onConfirm={() => close.mutate()}
        onClose={() => setConfirming(false)}
      />
    </section>
  )
}
