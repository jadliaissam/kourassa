import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import { formatDayParts } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { DayBadge } from '../ui/DayBadge'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Menu, MenuItem } from '../ui/Menu'
import { useToast } from '../ui/toast-context'
import { useNow } from '../ui/useNow'
import { cancellable, deleteSession, openSession, sessionError, sessionMinutes, type AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import { CancelSessionDialog } from './CancelSession'
import { dayOf, daysBetween, weekdayOf } from './months'

/** Planned sessions shown before "more". */
export const UPCOMING_SHOWN = 5

/**
 * The planned sessions (Presence): the date tile, the day and hours, where
 * the session comes from (a slot of the timetable or planned by hand), the
 * time it opens by itself when the class switch is on, "Ouvrir maintenant",
 * and the edit, cancel and delete actions. A cancelled session (H-T01s) stays
 * here, with its reason and date and no action.
 */
export function UpcomingSessions({
  cls,
  sessions,
  capped,
  readOnly,
  onPlan,
  onEdit,
}: {
  cls: SchoolClass
  sessions: AttendanceSession[]
  /** The server lists at most this many: more may exist. */
  capped: number | null
  readOnly: boolean
  onPlan: () => void
  onEdit: (s: AttendanceSession) => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [all, setAll] = useState(false)
  const shown = all ? sessions : sessions.slice(0, UPCOMING_SHOWN)
  const hidden = sessions.length - shown.length
  const last = sessions[sessions.length - 1]
  return (
    <Card testId="attendance-upcoming" as="section" variant="panel" aria-labelledby="attendance-upcoming-head-title" className="flex flex-col gap-1">
      <CardHeader
        testId="attendance-upcoming-head"
        titleId="attendance-upcoming-head-title"
        size="lg"
        title={t('attendance.upcoming')}
        action={
          !readOnly && (
            <Button testId="attendance-plan" variant="secondary" size="sm" icon="plus" onClick={onPlan}>
              {t('attendance.plan')}
            </Button>
          )
        }
      />
      {sessions.length === 0 ? (
        <EmptyState testId="attendance-empty" icon="calendar" title={t('attendance.none')} description={t('attendance.noneHint')} />
      ) : (
        <ul data-testid="attendance-list" className="flex flex-col">
          {shown.map((s) => (
            <UpcomingRow key={s.id} cls={cls} session={s} readOnly={readOnly} onEdit={onEdit} />
          ))}
        </ul>
      )}
      {hidden > 0 && (
        <button
          type="button"
          data-testid="attendance-upcoming-more"
          onClick={() => setAll(true)}
          className="border-t border-divider py-2.5 text-start text-body-sm font-semibold text-accent hover:text-accent-hover"
        >
          {t('attendance.upcomingMore', { count: hidden, date: last ? fmt.date(startOf(last), 'medium') : '' })}
        </button>
      )}
      {all && sessions.length > UPCOMING_SHOWN && (
        <button
          type="button"
          data-testid="attendance-upcoming-less"
          onClick={() => setAll(false)}
          className="border-t border-divider py-2.5 text-start text-body-sm font-semibold text-accent hover:text-accent-hover"
        >
          {t('attendance.upcomingLess')}
        </button>
      )}
      {/* The server lists 100 at most (the timetable alone may fill it, M7-T06). */}
      {capped !== null && (
        <p data-testid="attendance-capped" className="pt-1 text-caption text-fg-muted">
          {t('attendance.capped', { max: capped })}
        </p>
      )}
    </Card>
  )
}

/** A planned start; a session cancelled while open has its opening only. */
const startOf = (s: AttendanceSession) => s.planned_for ?? s.opened_at ?? s.ends_at

function UpcomingRow({ cls, session: s, readOnly, onEdit }: { cls: SchoolClass; session: AttendanceSession; readOnly: boolean; onEdit: (s: AttendanceSession) => void }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [deleting, setDeleting] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const cancelled = s.status === 'cancelled'
  const now = useNow([s.ends_at])
  const id = s.id
  const act = useMutation({
    mutationFn: (what: 'open' | 'delete') => (what === 'open' ? openSession(queryClient, cls.id, id) : deleteSession(queryClient, cls.id, id)),
    onSuccess: (_, what) => {
      setDeleting(false)
      toast.push({ kind: 'success', message: t(`attendance.done.${what}`) })
    },
    onError: (err) => {
      setDeleting(false)
      toast.push({ kind: 'error', message: t(sessionError(err)!.key) })
    },
  })
  const zone = fmt.timeZone
  const when = startOf(s)
  const parts = formatDayParts(fmt, when)
  const days = zone ? daysBetween(dayOf(new Date(), zone), dayOf(when, zone)) : null
  const dayName = days === 0 ? t('attendance.today') : days === 1 ? t('attendance.tomorrow') : zone ? weekdayOf(when, zone, locale) : ''
  const group = s.group_id ? s.group_name : t('attendance.wholeClass')
  const autoOpens = !cancelled && Boolean(cls.attendance_auto_open) && !readOnly
  return (
    <li data-testid={`attendance-session-${id}`} className="flex flex-wrap items-center gap-x-3.5 gap-y-2 border-t border-divider py-3">
      {parts && <DayBadge testId={`attendance-session-${id}-day`} tone={days === 0 ? 'accent' : 'default'} {...parts} />}
      <div data-testid={`attendance-session-${id}-text`} className="min-w-0 flex-[1_1_9rem] md:flex-[1_1_14rem]">
        <p data-testid={`attendance-session-${id}-title`} className="flex flex-wrap items-center gap-1.5">
          <span data-testid={`attendance-session-${id}-when`} className="font-semibold">
            {dayName} · {fmt.time(when)} – {fmt.time(s.ends_at)}
          </span>
          <Badge testId={`attendance-session-${id}-status`} tone={cancelled ? 'danger' : 'brand'} className={cancelled ? undefined : 'max-md:hidden'}>
            {t(`attendance.status.${s.status}`)}
          </Badge>
          {autoOpens && (
            <Badge testId={`attendance-session-${id}-auto`} tone="success">
              {t('attendance.upcoming.autoAt', { time: fmt.time(when) })}
            </Badge>
          )}
          {s.slot_id ? (
            <Badge testId={`attendance-session-${id}-generated`} tone="neutral" icon="repeat">
              {t('attendance.generated')}
            </Badge>
          ) : (
            <Badge testId={`attendance-session-${id}-manual`} tone="neutral">
              {t('attendance.manual')}
            </Badge>
          )}
        </p>
        <p data-testid={`attendance-session-${id}-meta`} className="mt-0.5 text-body-sm text-fg-muted">
          <span data-testid={`attendance-session-${id}-group`}>{group}</span>
          {s.room && (
            <>
              {' · '}
              <span data-testid={`attendance-session-${id}-room`}>{t('timetable.room', { room: s.room })}</span>
            </>
          )}
          {' · '}
          {t('attendance.minutesShort', { minutes: fmt.number(sessionMinutes(s)) })}
          <span data-testid={`attendance-session-${id}-late-after`} className="max-md:hidden">
            {' · '}
            {t('attendance.lateAfter', { minutes: fmt.number(s.late_after_minutes) })}
          </span>
        </p>
      </div>
      {cancelled && s.cancel_reason && (
        <div data-testid={`attendance-session-${id}-cancelled`} className="basis-full text-body-sm text-fg-muted">
          <p data-testid={`attendance-session-${id}-cancel-reason`} className="break-words">
            {t('attendance.cancel.reasonLine', { reason: `\u2068${s.cancel_reason}\u2069` })}
          </p>
          {s.cancelled_at && <p data-testid={`attendance-session-${id}-cancelled-at`}>{t('attendance.cancel.at', { date: fmt.dateTime(s.cancelled_at, 'short') })}</p>}
        </div>
      )}
      {!readOnly && !cancelled && (
        <div data-testid={`attendance-session-${id}-actions`} className="flex items-center gap-1.5 max-md:w-full">
          <Button testId={`attendance-session-${id}-open`} variant="primary" size="sm" className="bg-inverse text-inverse-fg hover:bg-inverse/90 max-md:flex-1" loading={act.isPending && act.variables === 'open'} onClick={() => act.mutate('open')}>
            {t('attendance.openNow')}
          </Button>
          <Menu testId={`attendance-session-${id}-menu`} label={t('attendance.actions')} triggerClassName="size-11 text-fg-muted hover:bg-surface-muted md:size-9" trigger={<Icon testId={`attendance-session-${id}-menu-icon`} name="more" size={18} />} fixed>
            {(close) => (
              <>
                <MenuItem testId={`attendance-session-${id}-edit`} icon="pencil" onSelect={() => onEdit(s)} close={close}>
                  {t('common.edit')}
                </MenuItem>
                {cancellable(s.status, s.ends_at, now) && (
                  <MenuItem testId={`attendance-session-${id}-cancel`} icon="close" tone="danger" onSelect={() => setCancelling(true)} close={close}>
                    {t('attendance.cancel.action')}
                  </MenuItem>
                )}
                <MenuItem testId={`attendance-session-${id}-delete`} icon="trash" tone="danger" onSelect={() => setDeleting(true)} close={close}>
                  {t('common.delete')}
                </MenuItem>
              </>
            )}
          </Menu>
        </div>
      )}
      {cancelling && <CancelSessionDialog testId={`attendance-session-${id}-cancel-dialog`} classId={cls.id} sessionId={id} onClose={() => setCancelling(false)} />}
      <ConfirmModal
        testId={`attendance-session-${id}-confirm`}
        open={deleting}
        title={t('attendance.deleteTitle')}
        body={t(s.slot_id ? 'attendance.deleteBodyGenerated' : 'attendance.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={act.isPending}
        onConfirm={() => act.mutate('delete')}
        onClose={() => setDeleting(false)}
      />
    </li>
  )
}
