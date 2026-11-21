import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  closeSession,
  currentSessionsQuery,
  deleteSession,
  openSession,
  sessionError,
  sessionMinutes,
  startSession,
  updateSession,
  wallClock,
  type AttendanceSession,
  type SessionField,
  type SessionInput,
  fetchPast,
  pastKey,
} from '../workspace/attendance-api'
import { AttendanceGrid } from './AttendanceGrid'
import { JustificationsPanel } from './Justifications'
import { AttendanceStats } from './AttendanceStats'
import { TimetableSection } from './ClassTimetable'
import { groupsQuery } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'

// Attendance sessions (M1-T10): the class header's "Start a session" and the
// Attendance tab's open and planned sessions, with "Projeter" for an open
// one (ProjectorPage, M1-T12). The live roster comes with M1-T14; the
// sessions list and grid with M1-T18.

/** The class header's button: starts a session now or plans one. */
export function StartSessionButton({ cls, onStarted, readOnly = false, className }: { cls: SchoolClass; onStarted: () => void; readOnly?: boolean; className?: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button testId="attendance-start" size="hero" icon="play" className={className} disabled={readOnly || cls.archived_at !== null} onClick={() => setOpen(true)}>
        {t('attendance.start')}
      </Button>
      {open && <SessionModal cls={cls} onClose={() => setOpen(false)} onSaved={onStarted} />}
    </>
  )
}

/**
 * The Attendance tab: a group filter and two views (M1-T18). "Séances": the
 * open sessions, then the planned ones (editable), then the past ones with
 * their counts, a page at a time. "Grille": the students × sessions grid.
 */
export function AttendanceTab({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const [view, setView] = useState<'sessions' | 'grid' | 'stats'>('sessions')
  const [groupId, setGroupId] = useState('')
  const groups = useQuery(groupsQuery(cls.id)).data ?? []
  return (
    <div data-testid="attendance-tab" className="flex flex-col gap-4">
      <div data-testid="attendance-toolbar" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="attendance-views" role="group" aria-label={t('attendance.view')} className="inline-flex rounded-xl border border-border bg-surface p-0.5 shadow-xs">
          {(['sessions', 'grid', 'stats'] as const).map((v) => (
            <Button key={v} testId={`attendance-view-${v}`} size="sm" variant={view === v ? 'secondary' : 'ghost'} aria-pressed={view === v} onClick={() => setView(v)}>
              {t(`attendance.view.${v}`)}
            </Button>
          ))}
        </div>
        <div data-testid="attendance-group-filter" className="w-56">
          <Select
            testId="attendance-group"
            label={t('attendance.group')}
            options={[{ value: '', label: t('attendance.wholeClass') }, ...groups.map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} ${g.name}` }))]}
            value={groupId}
            onChange={(e) => setGroupId(e.target.value)}
          />
        </div>
      </div>
      {view === 'stats' ? (
        <section data-testid="attendance-stats-section" aria-label={t('attendance.view.stats')} className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
          <AttendanceStats classId={cls.id} groupId={groupId} />
        </section>
      ) : view === 'grid' ? (
        <section data-testid="attendance-grid-section" aria-label={t('attendance.view.grid')} className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
          <AttendanceGrid classId={cls.id} groupId={groupId} readOnly={cls.archived_at !== null} />
        </section>
      ) : (
        <>
          <JustificationsPanel classId={cls.id} readOnly={cls.archived_at !== null} />
          <CurrentSessions cls={cls} />
          <TimetableSection cls={cls} />
          <PastSessions cls={cls} groupId={groupId} />
        </>
      )}
    </div>
  )
}

/** The open sessions, then the planned ones (M1-T10). */
function CurrentSessions({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const sessions = useQuery(currentSessionsQuery(cls.id))
  const [starting, setStarting] = useState(false)
  return (
    <section data-testid="attendance" aria-labelledby="attendance-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <div data-testid="attendance-head" className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="attendance-title" data-testid="attendance-title" className="text-base font-semibold">
          {t('attendance.current')}
        </h2>
        <Button testId="attendance-plan" variant="secondary" size="sm" disabled={cls.archived_at !== null} onClick={() => setStarting(true)}>
          {t('attendance.startOrPlan')}
        </Button>
      </div>
      {sessions.isPending ? (
        <SkeletonText testId="attendance-loading" lines={3} />
      ) : sessions.isError ? (
        <FormError testId="attendance-error" message={t(errorMessageKey(sessions.error))} />
      ) : sessions.data.length === 0 ? (
        <EmptyState testId="attendance-empty" icon="calendar" title={t('attendance.none')} description={t('attendance.noneHint')} />
      ) : (
        <ul data-testid="attendance-list" className="flex flex-col divide-y divide-border">
          {sessions.data.map((s) => (
            <SessionRow key={s.id} cls={cls} session={s} />
          ))}
        </ul>
      )}
      {/* The server lists 100 at most (the timetable alone may fill it, M7-T06). */}
      {sessions.data && sessions.data.length >= CURRENT_CAP && (
        <p data-testid="attendance-capped" className="text-sm text-fg-muted">
          {t('attendance.capped', { max: CURRENT_CAP })}
        </p>
      )}
      {starting && <SessionModal cls={cls} onClose={() => setStarting(false)} onSaved={() => undefined} />}
    </section>
  )
}

/** The server's bound on the open and planned sessions it lists. */
const CURRENT_CAP = 100

/** The closed sessions, newest first, with their counts; each opens its roster (to correct). */
function PastSessions({ cls, groupId }: { cls: SchoolClass; groupId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId } = classRoute.useParams()
  const past = useInfiniteQuery({
    queryKey: pastKey(cls.id, groupId),
    queryFn: ({ pageParam, signal }) => fetchPast(cls.id, groupId, pageParam, signal),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const rows = past.data?.pages.flatMap((p) => p.sessions) ?? []
  return (
    <section data-testid="attendance-past" aria-labelledby="attendance-past-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 id="attendance-past-title" data-testid="attendance-past-title" className="text-base font-semibold">
        {t('attendance.past')}
      </h2>
      {past.isPending ? (
        <SkeletonText testId="attendance-past-loading" lines={3} />
      ) : past.isError ? (
        <FormError testId="attendance-past-error" message={t(errorMessageKey(past.error))} />
      ) : rows.length === 0 ? (
        <p data-testid="attendance-past-empty" className="text-sm text-fg-muted">
          {t('attendance.pastNone')}
        </p>
      ) : (
        <ul data-testid="attendance-past-list" className="flex flex-col divide-y divide-border">
          {rows.map((s) => (
            <li key={s.id} data-testid={`attendance-past-${s.id}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
              <div data-testid={`attendance-past-${s.id}-text`} className="min-w-0">
                <p data-testid={`attendance-past-${s.id}-when`} className="font-medium">
                  {fmt.dateTime(s.opened_at!)} · {s.group_name || t('attendance.wholeClass')}
                </p>
                <p data-testid={`attendance-past-${s.id}-counts`} className="text-sm text-fg-muted">
                  {t('attendance.pastCounts', { present: fmt.number(s.present), late: fmt.number(s.late), absent: fmt.number(s.absent), excused: fmt.number(s.excused) })}
                </p>
              </div>
              <Link
                data-testid={`attendance-past-${s.id}-open`}
                to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
                params={{ orgId, classId: cls.id, sessionId: s.id }}
                className={buttonClasses('ghost', 'sm')}
              >
                {t('attendance.pastOpen')}
              </Link>
            </li>
          ))}
        </ul>
      )}
      {past.hasNextPage && (
        <Button testId="attendance-past-more" variant="secondary" size="sm" loading={past.isFetchingNextPage} onClick={() => void past.fetchNextPage()}>
          {t('attendance.pastMore')}
        </Button>
      )}
    </section>
  )
}

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

function SessionRow({ cls, session: s }: { cls: SchoolClass; session: AttendanceSession }) {
  const { orgId } = classRoute.useParams()
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState<'close' | 'delete' | null>(null)
  const id = s.id
  const act = useMutation({
    mutationFn: (what: 'open' | 'close' | 'delete') =>
      what === 'open' ? openSession(queryClient, cls.id, id) : what === 'close' ? closeSession(queryClient, cls.id, id) : deleteSession(queryClient, cls.id, id),
    onSuccess: (_, what) => {
      setConfirming(null)
      toast.push({ kind: 'success', message: t(`attendance.done.${what}`) })
    },
    onError: (err) => {
      setConfirming(null)
      toast.push({ kind: 'error', message: t(sessionError(err)!.key) })
    },
  })
  const group = s.group_id ? s.group_name : t('attendance.wholeClass')
  const open = s.status === 'open'
  return (
    <li data-testid={`attendance-session-${id}`} className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div data-testid={`attendance-session-${id}-text`} className="flex min-w-0 flex-col gap-1">
        <div data-testid={`attendance-session-${id}-title`} className="flex flex-wrap items-center gap-2">
          <span data-testid={`attendance-session-${id}-group`} className="font-medium">
            {group}
          </span>
          <Badge testId={`attendance-session-${id}-status`} tone={open ? 'success' : 'brand'}>
            {t(`attendance.status.${s.status}`)}
          </Badge>
          {s.slot_id && (
            <Badge testId={`attendance-session-${id}-generated`} tone="neutral">
              {t('attendance.generated')}
            </Badge>
          )}
          {s.room && (
            <span data-testid={`attendance-session-${id}-room`} className="text-sm text-fg-muted">
              {t('timetable.room', { room: s.room })}
            </span>
          )}
        </div>
        <p data-testid={`attendance-session-${id}-when`} className="text-sm text-fg-muted">
          {open
            ? t('attendance.openWhen', { start: fmt.time(s.opened_at!), end: fmt.time(s.ends_at) })
            : t('attendance.plannedWhen', { start: fmt.dateTime(s.planned_for!), minutes: fmt.number(sessionMinutes(s)) })}
          {' · '}
          {t('attendance.lateAfter', { minutes: fmt.number(s.late_after_minutes) })}
        </p>
        {open && (
          <p data-testid={`attendance-session-${id}-counts`} className="text-sm text-fg-muted">
            {t('attendance.counts', { present: fmt.number(s.present), late: fmt.number(s.late) })}
          </p>
        )}
      </div>
      <div data-testid={`attendance-session-${id}-actions`} className="flex flex-wrap gap-2">
        {!open && (
          <Button testId={`attendance-session-${id}-open`} size="sm" loading={act.isPending && act.variables === 'open'} onClick={() => act.mutate('open')}>
            {t('attendance.openNow')}
          </Button>
        )}
        {open && (
          <Link
            data-testid={`attendance-session-${id}-project`}
            to="/workspace/$orgId/classes/$classId/sessions/$sessionId/projector"
            params={{ orgId, classId: cls.id, sessionId: s.id }}
            className={buttonClasses('primary', 'sm')}
          >
            <Icon testId={`attendance-session-${id}-project-icon`} name="monitor" className="size-4" />
            {t('projector.open')}
          </Link>
        )}
        {open && (
          <Link
            data-testid={`attendance-session-${id}-live`}
            to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
            params={{ orgId, classId: cls.id, sessionId: s.id }}
            className={buttonClasses('secondary', 'sm')}
          >
            {t('live.open')}
          </Link>
        )}
        <Button testId={`attendance-session-${id}-edit`} variant="secondary" size="sm" onClick={() => setEditing(true)}>
          {t('common.edit')}
        </Button>
        <Button testId={`attendance-session-${id}-${open ? 'close' : 'delete'}`} variant="ghost" size="sm" onClick={() => setConfirming(open ? 'close' : 'delete')}>
          {open ? t('attendance.close') : t('common.delete')}
        </Button>
      </div>
      <ConfirmModal
        testId={`attendance-session-${id}-confirm`}
        open={confirming !== null}
        title={confirming === 'close' ? t('attendance.close') : t('attendance.deleteTitle')}
        body={confirming === 'close' ? t('attendance.closeBody') : t(s.slot_id ? 'attendance.deleteBodyGenerated' : 'attendance.deleteBody')}
        confirmLabel={confirming === 'close' ? t('attendance.close') : t('common.delete')}
        pending={act.isPending}
        onConfirm={() => confirming && act.mutate(confirming)}
        onClose={() => setConfirming(null)}
      />
      {editing && <SessionModal cls={cls} session={s} onClose={() => setEditing(false)} onSaved={() => undefined} />}
    </li>
  )
}

interface Draft {
  group: string // '' = the whole class
  when: 'now' | 'planned'
  plannedFor: string
  minutes: string
  late: string
}

/**
 * Starts or plans a session (no session), or edits one: the end and the
 * late window while open, and also the group and start while planned. Its
 * callers mount it only while it is open: one form in the page at a time,
 * and each opening starts from the current values.
 */
function SessionModal(props: { cls: SchoolClass; session?: AttendanceSession; onClose: () => void; onSaved: () => void }) {
  // A planned start is the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="attendance-modal">{(timeZone) => <SessionForm {...props} timeZone={timeZone} />}</WithTimeZone>
}

function SessionForm({ cls, session, onClose, onSaved, timeZone }: { cls: SchoolClass; session?: AttendanceSession; onClose: () => void; onSaved: () => void; timeZone: string }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const groups = useQuery(groupsQuery(cls.id))
  const blank = (): Draft =>
    session
      ? {
          group: session.group_id ?? '',
          when: session.status === 'planned' ? 'planned' : 'now',
          plannedFor: session.planned_for ? wallClock(session.planned_for, timeZone) : '',
          minutes: String(sessionMinutes(session)),
          late: String(session.late_after_minutes),
        }
      : { group: '', when: 'now', plannedFor: '', minutes: String(cls.default_session_minutes), late: String(cls.default_late_after_minutes) }
  const [draft, setDraft] = useState<Draft>(blank)
  const [local, setLocal] = useState<SessionField | null>(null)
  const isOpen = session?.status === 'open'
  const save = useMutation({
    mutationFn: () => {
      if (!session) {
        const input: SessionInput = { group_id: draft.group || null, minutes: Number(draft.minutes), late_after_minutes: Number(draft.late) }
        if (draft.when === 'planned') input.planned_for = draft.plannedFor
        return startSession(queryClient, cls.id, input)
      }
      // Only what changed: a resent start would be read again in the org's zone,
      // and this browser's tzdata may differ from the server's.
      const was = blank()
      const input: SessionInput = {}
      if (draft.minutes !== was.minutes) input.minutes = Number(draft.minutes)
      if (draft.late !== was.late) input.late_after_minutes = Number(draft.late)
      if (!isOpen && draft.group !== was.group) input.group_id = draft.group || null
      if (!isOpen && draft.plannedFor !== was.plannedFor) input.planned_for = draft.plannedFor
      return updateSession(queryClient, cls.id, session.id, input)
    },
    onSuccess: (s) => {
      toast.push({ kind: 'success', message: t(session ? 'attendance.saved' : s.status === 'open' ? 'attendance.started' : 'attendance.planned') })
      close()
      onSaved()
    },
  })
  const err = sessionError(save.error)

  function close() {
    save.reset()
    onClose()
  }

  const fieldError = (f: SessionField) =>
    local === f ? t(LOCAL_ERRORS[f]) : err?.field === f ? t(err.key) : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const bad: SessionField | null = !inRange(draft.minutes, 10, 480)
      ? 'minutes'
      : !inRange(draft.late, 0, 120)
        ? 'late_after_minutes'
        : draft.when === 'planned' && !draft.plannedFor
          ? 'planned_for'
          : null
    setLocal(bad)
    if (!bad && !save.isPending) save.mutate()
  }

  const groupOptions = [{ value: '', label: t('attendance.wholeClass') }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} · ${g.name}` }))]
  const title = session ? t('attendance.editTitle') : t('attendance.start')
  return (
    <Modal
      testId="attendance-modal"
      open
      onClose={close}
      title={title}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="attendance-modal-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="attendance-modal-submit" type="submit" form="attendance-form" loading={save.isPending}>
            {session ? t('common.save') : draft.when === 'now' ? t('attendance.startNow') : t('attendance.plan')}
          </Button>
        </>
      }
    >
      <form id="attendance-form" data-testid="attendance-form" onSubmit={submit} className="flex flex-col gap-4">
        {!isOpen && (
          <Select
            testId="attendance-group"
            label={t('attendance.group')}
            value={draft.group}
            error={fieldError('group_id')}
            onChange={(e) => setDraft({ ...draft, group: e.target.value })}
            options={groupOptions}
          />
        )}
        {!session && (
          <fieldset data-testid="attendance-when" className="flex flex-col gap-2">
            <legend data-testid="attendance-when-legend" className="mb-1 text-sm font-medium">
              {t('attendance.when')}
            </legend>
            {(['now', 'planned'] as const).map((w) => (
              <label key={w} data-testid={`attendance-when-${w}-label`} className="flex items-center gap-2 text-sm">
                <input
                  type="radio"
                  name="attendance-when"
                  data-testid={`attendance-when-${w}`}
                  checked={draft.when === w}
                  onChange={() => setDraft({ ...draft, when: w })}
                  className="size-4 accent-accent"
                />
                {t(`attendance.when.${w}`)}
              </label>
            ))}
          </fieldset>
        )}
        {draft.when === 'planned' && (
          <Input
            testId="attendance-planned-for"
            label={t('attendance.plannedFor', { zone: timeZone })}
            type="datetime-local"
            required
            value={draft.plannedFor}
            error={fieldError('planned_for')}
            onChange={(e) => setDraft({ ...draft, plannedFor: e.target.value })}
          />
        )}
        <div data-testid="attendance-numbers" className="grid gap-4 sm:grid-cols-2">
          <Input
            testId="attendance-minutes"
            label={t('attendance.minutes')}
            hint={isOpen ? t('attendance.minutesOpenHint') : undefined}
            type="number"
            inputMode="numeric"
            min={10}
            max={480}
            required
            value={draft.minutes}
            error={fieldError('minutes')}
            onChange={(e) => setDraft({ ...draft, minutes: e.target.value })}
          />
          <Input
            testId="attendance-late"
            label={t('class.field.default_late_after_minutes')}
            type="number"
            inputMode="numeric"
            min={0}
            max={120}
            required
            value={draft.late}
            error={fieldError('late_after_minutes')}
            onChange={(e) => setDraft({ ...draft, late: e.target.value })}
          />
        </div>
        {err && err.field === null && <FormError testId="attendance-form-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}

const LOCAL_ERRORS = {
  group_id: 'attendance.error.group',
  minutes: 'class.error.sessionMinutes',
  late_after_minutes: 'class.error.lateAfter',
  planned_for: 'attendance.error.plannedFor',
} as const

const inRange = (text: string, min: number, max: number) => /^\d+$/.test(text) && Number(text) >= min && Number(text) <= max
