import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { formatNumber, formatPercent, gradeParts } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { AltName } from '../ui/AltName'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { InfoBanner } from '../ui/InfoBanner'
import { ProgressBar, type ProgressTone } from '../ui/ProgressBar'
import { StatCard, StatGrid } from '../ui/StatCard'
import { useToast } from '../ui/toast-context'
import { awardPoints, muteStudents, removeStudents } from '../workspace/students-api'
import { memberDetailsKey, type MemberDetails } from '../workspace/member-details-api'
import { sendReminder, type ActivityKind, type StudentProfile } from '../workspace/student-profile-api'
import { sectionId, type ProfileSection } from './profile-sections'
import { neighbour, positionOf, readStudentsOrder } from '../workspace/students-order'
import { FlagIcons } from './RiskFlags'

// The professor's student profile (UX4-T06): the pieces drawn from the
// profile read (docs/specs/student-profile.md); the page (StudentDetailsPage)
// composes them with the member page's own sections.

const attendanceTone = (pct: number): ProgressTone => (pct < 70 ? 'danger' : pct < 80 ? 'warning' : 'success')

/** The previous / next student in the students list's order, with "n sur total". Absent when the list was not opened in this session. */
export function StudentNav({ orgId, classId, memberId }: { orgId: string; classId: string; memberId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  // An arrow whose neighbouring page came back empty stays off for this student.
  const [blocked, setBlocked] = useState('')
  const order = readStudentsOrder(classId)
  const at = positionOf(order, memberId)
  if (!order || !at) return null
  const i = order.ids.indexOf(memberId)
  const hasPrev = i > 0 || (order.firstPage ?? order.page) > 1
  const hasNext = i < order.ids.length - 1 || order.next !== ''
  const go = async (dir: -1 | 1) => {
    if (busy) return
    setBusy(true)
    try {
      const id = await neighbour(qc, classId, memberId, dir)
      if (!id) setBlocked(`${memberId}:${dir}`)
      else await navigate({ to: '/workspace/$orgId/classes/$classId/students/$memberId', params: { orgId, classId, memberId: id } })
    } catch {
      // The neighbouring page could not be read: the arrow does nothing, the list stays the way back.
    } finally {
      setBusy(false)
    }
  }
  return (
    <div data-testid="student-details-nav" role="group" aria-label={t('profile.nav')} className="flex items-center gap-1.5 text-body-sm text-fg-muted">
      <span data-testid="student-details-position" className="tabular-nums">
        {t('profile.position', { position: at.position, total: at.total })}
      </span>
      <IconButton testId="student-details-prev" label={t('profile.prev')} icon="chevronLeft" mirror variant="secondary" size="sm" disabled={!hasPrev || busy || blocked === `${memberId}:-1`} onClick={() => void go(-1)} />
      <IconButton testId="student-details-next" label={t('profile.next')} icon="chevronRight" mirror variant="secondary" size="sm" disabled={!hasNext || busy || blocked === `${memberId}:1`} onClick={() => void go(1)} />
    </div>
  )
}

/** "Envoyer un rappel": one bell reminder, once a day per student (429 says when it may go again). */
export function RemindButton({
  testId,
  classId,
  memberId,
  name,
  profile,
  writable,
  variant = 'primary',
}: {
  testId: string
  classId: string
  memberId: string
  name: string
  profile: StudentProfile
  writable: boolean
  variant?: 'primary' | 'secondary' | 'ghost'
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const send = useMutation({
    mutationFn: () => sendReminder(qc, classId, memberId),
    onSuccess: () => toast.push({ kind: 'success', message: t('profile.remind.sent', { name }) }),
    onError: (err) => {
      let message: string
      if (isApiError(err) && err.code === 'reminder_too_soon') {
        const next = err.retryAfter !== undefined ? new Date(Date.now() + err.retryAfter * 1000).toISOString() : (profile.reminder.next_at ?? new Date(Date.now() + 86_400_000).toISOString())
        message = t('profile.remind.tooSoon', { when: fmt.relative(next) })
      } else if (isApiError(err) && err.code === 'rate_limited') message = t('profile.remind.limit')
      else if (isApiError(err) && err.code === 'account_disabled') message = t('profile.remind.disabled')
      else if (isApiError(err) && err.code === 'class_read_only') message = t('profile.remind.readOnly')
      else message = t(errorMessageKey(err))
      toast.push({ kind: 'error', message })
      // Another tab may have sent one: the state is read again.
      void qc.invalidateQueries({ queryKey: [...memberDetailsKey(classId, memberId), 'profile'], exact: true })
    },
  })
  return (
    <Button testId={testId} variant={variant} size="sm" icon="bell" loading={send.isPending} disabled={!writable || !profile.reminder.can_send} onClick={() => send.mutate()}>
      {t('profile.remind')}
    </Button>
  )
}

/** The reminder's state under the actions: the real cause when it cannot go, else when the last went and when the next may. Nothing when there is nothing to say. */
export function ReminderHint({ profile, cause }: { profile: StudentProfile; cause: 'impersonation' | 'readOnly' | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const r = profile.reminder
  let text: string | null = null
  if (!profile.member.account_active) text = t('profile.remind.disabled')
  else if (cause === 'impersonation') text = t('profile.remind.impersonating')
  else if (cause === 'readOnly') text = t('profile.remind.readOnly')
  else if (!r.can_send && r.next_at) text = t('profile.remind.next', { when: fmt.relative(r.next_at) })
  else if (!r.can_send) text = t('profile.remind.unavailable')
  else if (r.last_sent_at) text = t('profile.remind.last', { when: fmt.relative(r.last_sent_at) })
  if (!text) return null
  return (
    <p data-testid="student-details-remind-hint" className="basis-full text-end text-caption text-fg-muted">
      {text}
    </p>
  )
}

/** The header card: avatar, name, status chips, identity line, group chips; the actions come from the page. */
export function ProfileHeader({ d, profile, actions }: { d: MemberDetails; profile: StudentProfile | undefined; actions: ReactNode }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const m = d.member
  const groups = profile?.member.groups ?? m.groups
  const matched = profile ? profile.member.matched : m.roster_matched
  const muted = profile ? profile.member.muted : Boolean(m.chat_muted_at)
  return (
    <section data-testid="student-details-header" aria-label={m.name} className="flex flex-wrap items-center gap-4 rounded-2xl border border-border bg-surface p-5 max-md:flex-col max-md:border-0 max-md:bg-transparent max-md:p-0 max-md:text-center">
      <Avatar testId="student-details-avatar" name={m.name} toneKey={m.member_id} size={72} />
      <div data-testid="student-details-heading" className="min-w-0 flex-[1_1_20rem] max-md:flex-none">
        <div data-testid="student-details-title-row" className="flex flex-wrap items-center gap-2.5 max-md:justify-center">
          <h1 data-testid="student-details-header-title" dir="auto" className="font-display text-title-1 font-semibold">
            {m.name}
          </h1>
          <Badge testId="student-details-status" tone={m.status === 'active' ? 'success' : 'warning'}>
            {t(`details.status.${m.status}`)}
          </Badge>
          {matched === false && (
            <Badge testId="student-details-unmatched" tone="todo">
              {t('details.rosterNone')}
            </Badge>
          )}
          {muted && (
            <Badge testId="student-details-muted" tone="warning">
              {t('students.chatMuted')}
            </Badge>
          )}
        </div>
        <AltName name={m.alt_name ?? profile?.member.alt_name} testId="student-details-alt-name" className="mt-0.5 block" />
        <div data-testid="student-details-meta" className="mt-1.5 flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-body-sm text-fg-muted max-md:justify-center">
          <span data-testid="student-details-header-email" dir="ltr">
            {m.email}
          </span>
          {m.institutional_id && (
            <span data-testid="student-details-header-code" dir="ltr" className="font-mono">
              {m.institutional_id}
            </span>
          )}
          <span data-testid="student-details-header-joined">{`${t('details.field.joined')} ${fmt.date(m.joined_at, 'long')}`}</span>
          {groups.length > 0 && (
            <span data-testid="student-details-chips" className="inline-flex flex-wrap gap-1">
              {groups.map((g) => (
                <Badge key={g.id} testId={`student-details-chip-${g.id}`} tone={g.kind === 'cours' ? 'accent' : g.kind === 'td' ? 'blue' : 'pink'}>
                  {g.kind === 'cours' ? g.name : `${t(`students.kind.${g.kind}`)} ${g.name}`}
                </Badge>
              ))}
            </span>
          )}
        </div>
      </div>
      <div data-testid="student-details-actions" className="flex flex-col items-end gap-1.5 max-md:w-full max-md:items-stretch">
        <div data-testid="student-details-actions-row" className="flex flex-wrap items-center justify-end gap-2 max-md:justify-center">
          {actions}
        </div>
      </div>
    </section>
  )
}

/** The alert banner, written from the alert's fields; absent when no flag fires. The icons of the flags that fired sit beside the sentence. */
export function AlertBanner({ profile, actions }: { profile: StudentProfile; actions: ReactNode }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const a = profile.alert
  if (a.flags.length === 0) return null
  const run = a.consecutive_absences
  const absences = a.flags.some((f) => f.rule === 'absences') && run.count > 0
  const parts: string[] = []
  if (absences && run.since) parts.push(t('profile.alert.since', { date: fmt.date(run.since, 'medium') }))
  const lowRate = a.rate !== null && a.rate_threshold > 0 && a.rate < a.rate_threshold
  if (lowRate) parts.push(t('profile.alert.rate', { rate: formatPercent(fmt, a.rate, 1), threshold: formatPercent(fmt, a.rate_threshold, 0) }))
  if (a.average !== null && a.average < a.pass_mark) parts.push(t('profile.alert.average', { average: formatNumber(fmt, a.average, 1), max: formatNumber(fmt, 20) }))
  const title = absences ? t('profile.alert.absences', { count: run.count }) : t('profile.alert.flags', { count: a.flags.length })
  return (
    <InfoBanner
      testId="student-details-alert"
      tone="danger"
      live="none"
      title={title}
      actions={
        <>
          <span data-testid="student-details-alert-flags" className="inline-flex items-center gap-1.5">
            {a.flags.map((f) => (
              <FlagIcons key={f.rule} flag={f} prefix="student-details-alert" />
            ))}
          </span>
          {actions}
        </>
      }
    >
      <span data-testid="student-details-alert-facts">{parts.join(' · ')}</span>
    </InfoBanner>
  )
}

/** Attendance, provisional average, course progress and participation (with its two point buttons). */
export function ProfileKpis({ classId, memberId, name, profile, net, plus, minus, writable }: { classId: string; memberId: string; name: string; profile: StudentProfile; net: number; plus: number; minus: number; writable: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const at = profile.attendance
  const g = profile.grades
  const pr = profile.progress
  const avg = gradeParts(fmt, g.final_rounded)
  const point = useMutation({
    mutationFn: (value: 1 | -1) => awardPoints(qc, classId, [memberId], value, '', crypto.randomUUID()),
    onSuccess: (_n, value) => {
      toast.push({ kind: 'success', message: t(value === 1 ? 'profile.kpi.pointAdded' : 'profile.kpi.pointRemoved', { name }) })
      void qc.invalidateQueries({ queryKey: memberDetailsKey(classId, memberId) })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, { class_read_only: 'students.error.readOnly' })) }),
  })
  const categories = g.categories.filter((k) => k.average !== null).map((k) => `${k.name} ${formatNumber(fmt, k.average, 1)}`)
  return (
    <StatGrid testId="student-details-kpis" label={t('profile.kpi.title')}>
      <StatCard
        testId="student-details-kpi-attendance"
        label={t('profile.kpi.attendance')}
        value={formatPercent(fmt, at.rate, 1)}
        tone={at.rate !== null && profile.alert.rate_threshold > 0 && at.rate < profile.alert.rate_threshold ? 'danger' : 'default'}
        note={at.rate === null ? t('profile.kpi.attendanceNone') : at.late === 0 ? t('profile.kpi.attendanceNoteShort', { attended: at.attended, sessions: at.sessions }) : t('profile.kpi.attendanceNote', { attended: at.attended, sessions: at.sessions, late: at.late, count: at.late })}
      />
      <StatCard
        testId="student-details-kpi-average"
        label={t('profile.kpi.average')}
        value={avg.value}
        unit={g.final_rounded === null ? undefined : ` ${avg.suffix}`}
        tone={g.passed === false ? 'danger' : 'default'}
        note={g.final_rounded === null ? t('profile.kpi.averageNone') : categories.join(' · ') || undefined}
      />
      <StatCard
        testId="student-details-kpi-progress"
        label={t('profile.kpi.progress')}
        value={pr.percent === null ? '–' : formatPercent(fmt, pr.percent, 0)}
        note={pr.percent === null ? t('profile.kpi.progressNone') : t('profile.kpi.progressNote')}
      />
      <StatCard
        testId="student-details-kpi-participation"
        label={t('profile.kpi.participation')}
        value={net > 0 ? `\u200e+${net}` : net < 0 ? `\u200e−${-net}` : '0'}
        unit={t('profile.kpi.unit')}
        note={
          <>
            <bdi data-testid="student-details-kpi-participation-split" dir="ltr">{`+${plus} / −${minus}`}</bdi> {t('profile.kpi.participationNote')}
          </>
        }
        aside={
          <span data-testid="student-details-kpi-points" className="inline-flex gap-1.5">
            <IconButton testId="student-details-point-minus" label={t('profile.kpi.removePoint')} icon="minus" variant="secondary" size="sm" tone="danger" disabled={!writable || point.isPending} onClick={() => point.mutate(-1)} />
            <IconButton testId="student-details-point-plus" label={t('profile.kpi.addPoint')} icon="plus" variant="secondary" size="sm" tone="success" disabled={!writable || point.isPending} onClick={() => point.mutate(1)} />
          </span>
        }
      />
    </StatGrid>
  )
}

const CELL_TONE = { present: 'bg-success', late: 'bg-warning', absent: 'bg-danger', excused: 'bg-accent-muted' } as const

/** The sessions as a strip (oldest to newest) with the counts and the per-group rates. */
export function AttendanceStrip({ records, profile }: { records: MemberDetails['attendance']['records']; profile: StudentProfile }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const at = profile.attendance
  const ordered = records.filter((r) => r.session_status === 'closed').sort((a, b) => a.opened_at.localeCompare(b.opened_at))
  return (
    <div data-testid="student-details-strip-wrap" className="mb-4 flex flex-col gap-3">
      {ordered.length > 0 && (
        <div data-testid="student-details-strip" role="img" aria-label={t('profile.attendance.strip', { count: ordered.length })} className="flex flex-wrap gap-1">
          {ordered.map((r) => (
            <span
              key={r.session_id}
              data-testid={`student-details-strip-${r.session_id}`}
              data-status={r.status}
              title={`${fmt.dateTime(r.opened_at)} · ${r.group_name || t('attendance.wholeClass')} · ${t(`checkIn.status.${r.status}`)}`}
              className={cn('h-5 w-2.5 rounded-sm', CELL_TONE[r.status])}
            />
          ))}
        </div>
      )}
      <ul data-testid="student-details-legend" className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-fg-secondary">
        {(['present', 'late', 'absent', 'excused'] as const).map((k) => (
          <li key={k} data-testid={`student-details-legend-${k}`} className="inline-flex items-center gap-1.5">
            <span data-testid={`student-details-legend-${k}-dot`} aria-hidden="true" className={cn('size-2 rounded-full', CELL_TONE[k])} />
            {t(`profile.attendance.${k}`, { count: at[k] })}
          </li>
        ))}
      </ul>
      {at.groups.length > 0 && (
        <ul data-testid="student-details-group-rates" aria-label={t('profile.attendance.groups')} className="flex flex-wrap gap-x-4 gap-y-1 text-body-sm text-fg-muted">
          {at.groups.map((g, i) => (
            <li key={g.group_id} data-testid={`student-details-rate-${i}`}>
              {t('profile.attendance.group', {
                group: g.kind === 'cours' ? g.name : `${t(`students.kind.${g.kind}`)} ${g.name}`,
                rate: g.rate === null ? t('profile.attendance.groupNone') : formatPercent(fmt, g.rate, 1),
              })}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** The four counts of the course as bars, and the last activity on the platform. */
export function CourseProgress({ profile }: { profile: StudentProfile }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const rows = (['materials', 'assignments', 'labs', 'quizzes'] as const).map((k) => ({ k, ...profile.progress[k] }))
  return (
    <section data-testid="student-details-course" aria-labelledby="student-details-course-title" className="rounded-2xl border border-border bg-surface p-5">
      <h2 data-testid="student-details-course-title" id="student-details-course-title" className="mb-3 text-base font-semibold">
        {t('profile.progress.title')}
      </h2>
      <div data-testid="student-details-course-bars" className="flex flex-col gap-3">
        {rows.map((r) => {
          const pct = r.total === 0 ? 0 : Math.round((r.done / r.total) * 100)
          const text = t('profile.progress.value', { done: r.done, total: r.total })
          return (
            <div key={r.k} data-testid={`student-details-course-${r.k}`}>
              <div data-testid={`student-details-course-${r.k}-head`} className="mb-1 flex justify-between gap-2 text-body-sm">
                <span data-testid={`student-details-course-${r.k}-label`}>{t(`profile.progress.${r.k}`)}</span>
                <span data-testid={`student-details-course-${r.k}-value`} className="tabular-nums text-fg-muted">
                  {text}
                </span>
              </div>
              <ProgressBar testId={`student-details-course-${r.k}-bar`} value={pct} tone={r.total === 0 ? 'accent' : attendanceTone(pct)} label={t(`profile.progress.${r.k}`)} valueText={text} />
            </div>
          )
        })}
      </div>
      <p data-testid="student-details-last-activity" className="mt-3 text-caption text-fg-muted">
        {profile.last_activity_at ? t('profile.progress.last', { when: fmt.relative(profile.last_activity_at) }) : t('profile.progress.lastNone')}
      </p>
    </section>
  )
}

const ACTIVITY_ICON: Record<ActivityKind, IconName> = { attendance: 'calendar', material: 'fileText', lab: 'terminal', assignment: 'upload', quiz: 'checkSquare', message: 'message' }

/** Her latest events in the class (at most 12), newest first. */
export function ActivityFeed({ profile }: { profile: StudentProfile }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <section data-testid="student-details-activity" aria-labelledby="student-details-activity-title" className="rounded-2xl border border-border bg-surface p-5">
      <h2 data-testid="student-details-activity-title" id="student-details-activity-title" className="mb-3 text-base font-semibold">
        {t('profile.activity.title')}
      </h2>
      {profile.activity.length === 0 ? (
        <p data-testid="student-details-activity-empty" className="text-body-sm text-fg-muted">
          {t('profile.activity.empty')}
        </p>
      ) : (
        <ul data-testid="student-details-activity-list" className="flex flex-col gap-3">
          {profile.activity.map((e, i) => {
            const status = e.kind === 'attendance' ? t(`checkIn.status.${e.detail as 'present' | 'late' | 'absent' | 'excused'}`) : ''
            const state = e.kind === 'quiz' ? t(`details.attemptState.${e.detail as 'in_progress' | 'submitted' | 'grading' | 'scored'}`) : ''
            return (
              <li key={`${e.kind}-${e.ref_id}-${i}`} data-testid={`student-details-event-${i}`} data-kind={e.kind} className="flex items-start gap-2.5 text-body-sm">
                <span data-testid={`student-details-event-${i}-badge`} aria-hidden="true" className="mt-0.5 inline-flex size-6 shrink-0 items-center justify-center rounded-full bg-neutral-subtle text-fg-secondary">
                  <Icon testId={`student-details-event-${i}-icon`} name={ACTIVITY_ICON[e.kind]} size={14} />
                </span>
                <span data-testid={`student-details-event-${i}-text`} dir="auto" className="min-w-0">
                  {t(`profile.activity.${e.kind}`, { title: e.title, status, state })}
                  <span data-testid={`student-details-event-${i}-when`} className="block text-caption text-fg-muted">
                    {fmt.dateTime(e.at)}
                  </span>
                </span>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

/** The discussion's counts for the semester. */
export function DiscussionStats({ profile }: { profile: StudentProfile }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const d = profile.discussion
  return (
    <section data-testid="student-details-discussion" aria-labelledby="student-details-discussion-title" className="rounded-2xl border border-border bg-surface p-5">
      <h2 data-testid="student-details-discussion-title" id="student-details-discussion-title" className="mb-2 text-base font-semibold">
        {t('profile.discussion.title')}
      </h2>
      <p data-testid="student-details-discussion-counts" className="text-body-sm">
        {t('profile.discussion.messages', { count: d.messages })} · {t('profile.discussion.reports', { count: d.reports })}
      </p>
      <p data-testid="student-details-discussion-last" className="mt-1 text-caption text-fg-muted">
        {d.last_message_at ? t('profile.discussion.last', { when: fmt.relative(d.last_message_at) }) : t('profile.discussion.none')}
        {d.semester ? ` · ${t('profile.discussion.semester', { semester: d.semester })}` : ''}
      </p>
    </section>
  )
}

const REMOVE_ERRORS: Partial<Record<string, MessageKey>> = { class_read_only: 'students.error.readOnly' }

/** Mute and remove, each confirmed; removal returns to the students list. */
export function SensitiveZone({ orgId, classId, memberId, name, muted, canMute, canWrite }: { orgId: string; classId: string; memberId: string; name: string; muted: boolean; canMute: boolean; canWrite: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const [dialog, setDialog] = useState<'mute' | 'remove' | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: memberDetailsKey(classId, memberId) })
  const mute = useMutation({
    mutationFn: (to: boolean) => muteStudents(qc, classId, [memberId], to),
    onSuccess: (_n, to) => {
      toast.push({ kind: 'success', message: t(to ? 'chat.mute.done' : 'chat.mute.undone', { name }) })
      setDialog(null)
      void refresh()
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, REMOVE_ERRORS)) }),
  })
  const remove = useMutation({
    mutationFn: () => removeStudents(qc, classId, [memberId]),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('students.removed', { name }) })
      setDialog(null)
      void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'students' } })
    },
  })
  return (
    <section data-testid="student-details-sensitive" aria-labelledby="student-details-sensitive-title" className="rounded-2xl border border-border bg-surface p-5">
      <h2 data-testid="student-details-sensitive-title" id="student-details-sensitive-title" className="mb-3 text-base font-semibold">
        {t('profile.sensitive.title')}
      </h2>
      <div data-testid="student-details-sensitive-actions" className="flex flex-wrap gap-2">
        <Button
          testId="student-details-mute"
          variant="secondary"
          size="sm"
          icon="volumeOff"
          disabled={!canMute}
          loading={mute.isPending && dialog === null}
          onClick={() => (muted ? mute.mutate(false) : setDialog('mute'))}
        >
          {t(muted ? 'students.menu.unmute' : 'students.mute')}
        </Button>
        <Button testId="student-details-remove" variant="danger" size="sm" icon="trash" disabled={!canWrite} onClick={() => setDialog('remove')}>
          {t('students.menu.remove')}
        </Button>
      </div>
      {!canMute && canWrite && (
        <p data-testid="student-details-mute-off" className="mt-2 text-caption text-fg-muted">
          {t('profile.sensitive.muteOff')}
        </p>
      )}
      <p data-testid="student-details-sensitive-hint" className="mt-2 text-caption text-fg-muted">
        {t('profile.sensitive.hint')}
      </p>
      <ConfirmModal
        testId="student-details-mute-confirm"
        open={dialog === 'mute'}
        title={t('students.confirm.muteTitle', { count: 1 })}
        body={t('students.confirm.muteBody', { count: 1 })}
        confirmLabel={t('students.mute')}
        pending={mute.isPending}
        onConfirm={() => mute.mutate(true)}
        onClose={() => setDialog(null)}
      />
      <ConfirmModal
        testId="student-details-remove-confirm"
        open={dialog === 'remove'}
        title={t('students.removeTitle', { name })}
        body={t('students.removeBody')}
        confirmLabel={t('students.remove')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, REMOVE_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          remove.reset()
          setDialog(null)
        }}
      />
    </section>
  )
}

/** The profile read failed (not a 404): say so, with a retry. */
export function ProfileLoadError({ onRetry }: { onRetry: () => void }) {
  const { t } = useI18n()
  return (
    <div data-testid="student-details-profile-error" role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-danger-border bg-danger-subtle-alt px-4 py-3 text-body-sm text-danger-banner-fg">
      <span data-testid="student-details-profile-error-text">{t('profile.loadError')}</span>
      <Button testId="student-details-profile-retry" variant="secondary" size="sm" onClick={onRetry}>
        {t('profile.retry')}
      </Button>
    </div>
  )
}

/**
 * The phone profile's anchored section nav (MobileStudentProfile): chips that
 * scroll to their section and follow the one on screen. It sticks under the
 * page's top while the sections scroll; from 768 px the page needs none.
 */
export function SectionNav({ sections }: { sections: readonly ProfileSection[] }) {
  const { t } = useI18n()
  const [active, setActive] = useState<ProfileSection>(sections[0] ?? 'summary')
  // A chip's own scroll is not followed by the spy (it would flick through the sections on its way).
  const locked = useRef(false)
  const unlock = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => (unlock.current ? clearTimeout(unlock.current) : undefined), [])
  const key = sections.join()
  useEffect(() => {
    const spy = () => {
      if (locked.current) return
      const atEnd = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4
      let current = sections[0]
      for (const s of sections) {
        const top = document.getElementById(sectionId(s))?.getBoundingClientRect().top
        if (top !== undefined && top <= 140) current = s
      }
      if (atEnd && window.scrollY > 0) current = sections[sections.length - 1]
      if (current) setActive(current)
    }
    window.addEventListener('scroll', spy, { passive: true })
    return () => window.removeEventListener('scroll', spy)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  const go = (s: ProfileSection) => {
    setActive(s)
    locked.current = true
    if (unlock.current) clearTimeout(unlock.current)
    unlock.current = setTimeout(() => (locked.current = false), 900)
    const reduce = typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
    document.getElementById(sectionId(s))?.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' })
  }
  return (
    <nav data-testid="student-details-sections" aria-label={t('profile.sections.label')} className="sticky top-[var(--banner-h,0px)] z-10 -mx-4 mb-1.5 border-b border-divider bg-canvas md:hidden">
      <ChipRow testId="student-details-sections-chips" label={t('profile.sections.label')}>
        {sections.map((s) => (
          <FilterChip key={s} testId={`student-details-sections-${s}`} pressed={active === s} current={active === s} onClick={() => go(s)}>
            {t(`profile.sections.${s}`)}
          </FilterChip>
        ))}
      </ChipRow>
    </nav>
  )
}
