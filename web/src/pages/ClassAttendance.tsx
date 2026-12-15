import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { AutoOpenCard } from '../attendance/AutoOpenCard'
import { LiveBanner } from '../attendance/LiveBanner'
import { PastSessions } from '../attendance/PastSessions'
import { UpcomingSessions } from '../attendance/UpcomingSessions'
import { useAttendanceReadOnly } from '../attendance/useReadOnly'
import { useI18n } from '../i18n/i18n-context'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Select } from '../ui/Select'
import { useIsPhone } from '../ui/useIsPhone'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  currentSessionsQuery,
  sessionError,
  sessionMinutes,
  startSession,
  updateSession,
  wallClock,
  type AttendanceSession,
  type SessionField,
  type SessionInput,
} from '../workspace/attendance-api'
import { JustificationsPanel } from './Justifications'
import { TimetableSection } from './ClassTimetable'
import { groupsQuery } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import { overviewQuery } from '../workspace/overview-api'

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

/** The views of the Presence tab, as the segmented control lists them. */
const VIEWS = ['sessions', 'grid', 'stats'] as const
type View = (typeof VIEWS)[number]

// The grid and the statistics are only drawn on their own view: their code is
// a chunk of its own, not part of the class page's.
const AttendanceGrid = lazy(() => import('./AttendanceGrid').then((m) => ({ default: m.AttendanceGrid })))
const AttendanceStats = lazy(() => import('./AttendanceStats').then((m) => ({ default: m.AttendanceStats })))

/**
 * The Presence tab (M1-T18, redesigned in UX5-T02): the view switch (Séances,
 * Grille, Statistiques) and the group selector. "Séances": the banner of each
 * open session, then the planned sessions (editable), the past ones with
 * their counts, a page at a time, the timetable as a week grid and the
 * class's auto-open switch. "Grille": the students × sessions grid.
 */
export function AttendanceTab({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const { orgId } = classRoute.useParams()
  const [view, setView] = useState<View>('sessions')
  const [groupId, setGroupId] = useState('')
  const groups = useQuery(groupsQuery(cls.id)).data ?? []
  const readOnly = useAttendanceReadOnly(cls)
  const phone = useIsPhone()
  return (
    <div data-testid="attendance-tab" className="flex flex-col gap-4">
      <div data-testid="attendance-toolbar" className="flex flex-wrap items-center gap-2">
        <SegmentedControl
          testId="attendance-view"
          label={t('attendance.view')}
          semantics="tabs"
          controls={(v) => `attendance-panel-${v}`}
          options={VIEWS.map((v) => ({ value: v, label: t(`attendance.view.${v}`) }))}
          value={view}
          fill={phone}
          className={phone ? 'w-full' : undefined}
          onChange={(v) => setView(v as View)}
        />
        <Select
          testId="attendance-group"
          variant="chip"
          label={t('attendance.group')}
          options={[{ value: '', label: t('attendance.wholeClass') }, ...groups.map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} ${g.name}` }))]}
          value={groupId}
          onChange={(e) => setGroupId(e.target.value)}
        />
      </div>
      <div id={`attendance-panel-${view}`} role="tabpanel" data-testid={`attendance-panel-${view}`}>
        {view === 'stats' ? (
          <section data-testid="attendance-stats-section" aria-label={t('attendance.view.stats')} className="rounded-2xl border border-border bg-surface p-5">
            <Suspense fallback={<SkeletonText testId="attendance-stats-loading" lines={4} />}>
              <AttendanceStats classId={cls.id} groupId={groupId} />
            </Suspense>
          </section>
        ) : view === 'grid' ? (
          <section data-testid="attendance-grid-section" aria-label={t('attendance.view.grid')} className="rounded-2xl border border-border bg-surface p-2 md:p-5">
            <Suspense fallback={<SkeletonText testId="attendance-grid-loading" lines={6} />}>
              <AttendanceGrid classId={cls.id} groupId={groupId} readOnly={cls.archived_at !== null} />
            </Suspense>
          </section>
        ) : (
          <SessionsView cls={cls} groupId={groupId} orgId={orgId} readOnly={readOnly} />
        )}
      </div>
    </div>
  )
}

/** The server's bound on the open and planned sessions it lists. */
const CURRENT_CAP = 100

/** The "Séances" view: open sessions across the top, then two columns (the lists; the timetable and the switch). */
function SessionsView({ cls, groupId, orgId, readOnly }: { cls: SchoolClass; groupId: string; orgId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const sessions = useQuery(currentSessionsQuery(cls.id))
  const groups = useQuery(groupsQuery(cls.id)).data ?? []
  const students = useQuery(overviewQuery(cls.id)).data?.counts.students
  const [editing, setEditing] = useState<AttendanceSession | 'new' | null>(null)
  // A group filter keeps that group's sessions and the whole class's (which concern it too).
  const shown = (sessions.data ?? []).filter((s) => !groupId || s.group_id === null || s.group_id === groupId)
  const open = shown.filter((s) => s.status === 'open')
  // The server lists the cancelled ones among the planned, by start (H-T01s).
  const upcoming = shown.filter((s) => s.status === 'planned' || s.status === 'cancelled')
  const totalOf = (s: AttendanceSession) => (s.group_id ? (groups.find((g) => g.id === s.group_id)?.members ?? null) : (students ?? null))
  return (
    <div data-testid="attendance-sessions" className="flex flex-col gap-4">
      {open.map((s) => (
        <LiveBanner key={s.id} cls={cls} session={s} total={totalOf(s)} orgId={orgId} readOnly={readOnly} />
      ))}
      <div data-testid="attendance-columns" className="flex flex-wrap items-start gap-4">
        <div data-testid="attendance-main" className="flex min-w-0 flex-[999_1_37.5rem] flex-col gap-4">
          <JustificationsPanel classId={cls.id} readOnly={cls.archived_at !== null} />
          {sessions.isPending ? (
            <SkeletonText testId="attendance-loading" lines={3} />
          ) : sessions.isError ? (
            <FormError testId="attendance-error" message={t(errorMessageKey(sessions.error))} />
          ) : (
            <UpcomingSessions
              cls={cls}
              sessions={upcoming}
              capped={sessions.data.length >= CURRENT_CAP ? CURRENT_CAP : null}
              readOnly={readOnly}
              onPlan={() => setEditing('new')}
              onEdit={setEditing}
            />
          )}
          <PastSessions cls={cls} groupId={groupId} orgId={orgId} readOnly={readOnly} />
        </div>
        <div data-testid="attendance-aside" className="flex min-w-0 max-w-115 flex-[1_1_26rem] flex-col gap-4">
          <TimetableSection cls={cls} />
          <AutoOpenCard cls={cls} orgId={orgId} readOnly={readOnly} />
        </div>
      </div>
      {editing && <SessionModal cls={cls} session={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} onSaved={() => undefined} />}
    </div>
  )
}

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

interface Draft {
  group: string // '' = the whole class
  when: 'now' | 'planned' | 'past'
  plannedFor: string
  heldAt: string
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
          heldAt: '',
          minutes: String(sessionMinutes(session)),
          late: String(session.late_after_minutes),
        }
      : { group: '', when: 'now', plannedFor: '', heldAt: '', minutes: String(cls.default_session_minutes), late: String(cls.default_late_after_minutes) }
  const [draft, setDraft] = useState<Draft>(blank)
  const [local, setLocal] = useState<SessionField | null>(null)
  const isOpen = session?.status === 'open'
  const save = useMutation({
    mutationFn: () => {
      if (!session) {
        const input: SessionInput = { group_id: draft.group || null, minutes: Number(draft.minutes), late_after_minutes: Number(draft.late) }
        if (draft.when === 'planned') input.planned_for = draft.plannedFor
        if (draft.when === 'past') input.held_at = draft.heldAt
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
      toast.push({ kind: 'success', message: t(session ? 'attendance.saved' : s.status === 'open' ? 'attendance.started' : s.status === 'closed' ? 'attendance.recorded' : 'attendance.planned') })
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
          : draft.when === 'past' && !draft.heldAt
            ? 'held_at'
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
            {session ? t('common.save') : draft.when === 'now' ? t('attendance.startNow') : draft.when === 'past' ? t('attendance.record') : t('attendance.plan')}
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
            {(['now', 'planned', 'past'] as const).map((w) => (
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
        {draft.when === 'past' && (
          <Input
            testId="attendance-held-at"
            label={t('attendance.plannedFor', { zone: timeZone })}
            hint={t('attendance.heldAtHint')}
            type="datetime-local"
            required
            value={draft.heldAt}
            error={fieldError('held_at')}
            onChange={(e) => setDraft({ ...draft, heldAt: e.target.value })}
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
  held_at: 'attendance.error.heldAt',
} as const

const inRange = (text: string, min: number, max: number) => /^\d+$/.test(text) && Number(text) >= min && Number(text) <= max
