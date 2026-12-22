// A lab's page (M4-T01a, redesigned in UX10-T03): three tabs under its
// header. "Réponses": the KPIs (who started, each exercise's answers, the
// hardest one; UX10-T01s), the students' progress grid, filled live (M4-T04),
// and the open answer with its quick feedback, OK or à refaire with a comment
// (M4-T05), a reopen per student (M4-T06), and the typing signal; a phone
// draws a list with one chip per exercise and a sheet. "Sujet et exercices":
// the title and instructions (Markdown), the documents and the exercises
// (added, changed and reordered; deleted while a draft; a live lab's are
// released one by one, M4-T03). "Note et réglages": its session (a live lab,
// while a draft) or its dates (a normal lab, the org's time zone) and its
// grade /20 in a category (M4-T07: its gradebook column, typed in the grid's
// grade column or in the gradebook). Opening, closing and deleting a draft
// are in the header. A closed lab, or an archived class, is read only.
import { FinalSwitch } from '../workspace/FinalSwitch'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, memo, Suspense, useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { Modal } from '../ui/Modal'
import { useNow } from '../ui/useNow'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { formatBytes } from '../i18n/format'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { AnswerChip, AnswerTile, type AnswerTone } from '../ui/AnswerTile'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { Skeleton, SkeletonText } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Tabs } from '../ui/Tabs'
import { useIsPhone } from '../ui/useIsPhone'
import { cn } from '../ui/cn'
import { currentSessionsQuery, wallClock } from '../workspace/attendance-api'
import { classQuery } from '../workspace/classes-api'
import { entryOf, GRADEBOOK_ERRORS, gradebookKey, gradebookQuery, setGrade, type BookStudent } from '../workspace/gradebook-api'
import { gradingQuery } from '../workspace/grading-api'
import { gridRows, gridStats, leaveGrid, openExercises, rowProgress, sameGridRow, watchGrid, type GridRowData, type GridStats } from '../workspace/lab-grid-api'
import {
  addExercise,
  attachLabFile,
  deleteExercise,
  detachLabFile,
  deleteLab,
  LAB_BODY_MAX,
  LAB_ERRORS,
  LAB_EXERCISES_MAX,
  LAB_FILES_MAX,
  LAB_STATE_TONE,
  LAB_TITLE_MAX,
  labKey,
  labQuery,
  labsKey,
  labSubmissionQuery,
  labSubmissionsQuery,
  orderExercises,
  releaseExercise,
  removeLabGrade,
  saveExercise,
  saveLab,
  sessionLabel,
  setExerciseFile,
  setExtension,
  setFeedback,
  setLabGrade,
  setLabState,
  activeMark,
  FEEDBACK_COMMENT_MAX,
  type Lab,
  type LabFeedbackStatus,
  type LabSubmission,
  type LabSubmissionSummary,
  type LabExercise,
  type LabFile,
} from '../workspace/labs-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { LiveAside, LiveHeaderActions, LiveKpis, RoomGrid, RoomLegend } from './LiveLab'
import { LabCloseButton } from './LabCloseButton'
import { behindExercise, liveFilterRows, LIVE_FILTERS, roomQuery, type LiveFilter } from '../workspace/lab-live-api'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))

const route = getRouteApi('/workspace/$orgId/classes/$classId/labs/$labId')

export function LabPage() {
  const { t } = useI18n()
  const { orgId, classId, labId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const lab = useQuery(labQuery(classId, labId))
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="lab-back" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'labs' }}>
        {cls.data ? t('lpage.back', { class: cls.data.title }) : t('labs.back')}
      </BackLink>
      {lab.isPending || cls.isPending ? (
        <LabSkeleton />
      ) : lab.isError || cls.isError ? (
        isApiError(lab.error) && lab.error.status === 404 ? (
          <EmptyState testId="lab-missing" icon="inbox" title={t('labs.missing')} />
        ) : (
          <div data-testid="lab-failed" className="flex flex-wrap items-center gap-3">
            <FormError testId="lab-error" message={t(errorMessageKey(lab.error ?? cls.error, LAB_ERRORS))} />
            <Button testId="lab-retry" size="sm" variant="secondary" onClick={() => void (lab.isError ? lab.refetch() : cls.refetch())}>
              {t('lpage.retry')}
            </Button>
          </div>
        )
      ) : (
        <Editor key={lab.data.id} classId={classId} lab={lab.data} readOnly={cls.data.archived_at !== null} />
      )}
    </ProfessorShell>
  )
}

/** The page's final layout while it loads: header, tabs, the KPI tiles and the rows. */
function LabSkeleton() {
  return (
    <div data-testid="lab-loading" aria-hidden="true" className="flex flex-col gap-4">
      <Skeleton testId="lab-loading-title" className="h-9 w-2/3 rounded-xl" />
      <Skeleton testId="lab-loading-tabs" className="h-11 w-full max-w-md rounded-xl" />
      <div data-testid="lab-loading-kpis" className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} testId={`lab-loading-kpi-${i}`} className="h-24 rounded-xl" />
        ))}
      </div>
      <Skeleton testId="lab-loading-grid" className="h-64 rounded-2xl" />
    </div>
  )
}

type TabId = 'answers' | 'subject' | 'settings'

/** The time left until an instant, as "1 j 4 h", "3 h 20 min" or "12 min"; '' once past. */
function timeLeft(t: ReturnType<typeof useI18n>['t'], until: string, now: number): string {
  const minutes = Math.floor((Date.parse(until) - now) / 60_000)
  if (minutes <= 0) return ''
  const d = Math.floor(minutes / 1440)
  const h = Math.floor((minutes % 1440) / 60)
  const m = minutes % 60
  return d > 0 ? t('lpage.dur.dh', { d, h }) : h > 0 ? t('lpage.dur.hm', { h, m }) : t('lpage.dur.m', { m })
}

function Editor({ classId, lab, readOnly }: { classId: string; lab: Lab; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { orgId } = route.useParams()
  const [deleting, setDeleting] = useState(false)
  const now = useNow([lab.closes_at])
  const act = useMutation({ mutationFn: (to: 'open') => setLabState(qc, classId, lab.id, to) })
  const remove = useMutation({
    mutationFn: () => deleteLab(qc, classId, lab.id),
    onSuccess: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'labs' } }),
  })
  const editable = !readOnly && lab.state !== 'closed'
  // A live lab that is running (LiveLab): its header says so, with the room's size and the session.
  const liveOpen = lab.kind === 'live' && lab.state === 'open'
  const phone = useIsPhone()
  const room = useQuery({ ...roomQuery(classId, lab.id), enabled: liveOpen })
  const left = lab.state === 'open' && lab.closes_at ? timeLeft(t, lab.closes_at, now) : ''
  const meta = [
    lab.kind === 'live'
      ? t('labs.liveOn', { date: lab.session_at ? fmt.dateTime(lab.session_at, 'short') : '' })
      : lab.opens_at && lab.state !== 'draft'
        ? t('lpage.meta.opened', { date: fmt.dateTime(lab.opens_at, 'short') })
        : '',
    liveOpen && room.data ? t('lpage.live.present', { count: room.data.room }) : '',
    liveOpen && lab.session_id ? (
      <Link
        key="session"
        data-testid="lab-session-link"
        to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
        params={{ orgId, classId, sessionId: lab.session_id }}
        search={{}}
        className="font-semibold text-accent hover:underline"
      >
        {t('lpage.live.session')}
      </Link>
    ) : (
      ''
    ),
    lab.kind === 'normal' && lab.closes_at ? `${t('labs.dueOn', { date: fmt.dateTime(lab.closes_at, 'short') })}${left ? ` · ${t('lpage.meta.in', { value: left })}` : ''}` : '',
    lab.grade ? t('lpage.meta.graded') : t('lpage.meta.notGraded'),
  ].filter(Boolean)
  return (
    <>
      <PageHeader
        testId="lab-header"
        title={lab.title}
        meta={meta}
        titleAside={
          <>
            {!liveOpen && (
              <Badge testId="lab-kind" tone={lab.kind === 'live' ? 'accent' : 'neutral'} icon={lab.kind === 'live' ? 'live' : 'upload'}>
                {t(`labs.kind.${lab.kind}`)}
              </Badge>
            )}
            <Badge testId="lab-state" tone={liveOpen ? 'success' : LAB_STATE_TONE[lab.state]} dot={liveOpen}>
              {t(liveOpen ? 'lpage.live.pill' : `labs.state.${lab.state}`)}
            </Badge>
          </>
        }
        actions={
          <div data-testid="lab-actions" className="flex flex-wrap items-center gap-2">
            {liveOpen && <LiveHeaderActions orgId={orgId} classId={classId} lab={lab} readOnly={readOnly} phone={phone} />}
            {!readOnly && lab.state === 'draft' && (
              <Button testId="lab-open" loading={act.isPending} onClick={() => act.mutate('open')}>
                {t('labs.open')}
              </Button>
            )}
            {!readOnly && lab.state === 'open' && <LabCloseButton classId={classId} lab={lab} testId="lab-close" label={t(liveOpen ? 'lpage.live.finish' : 'labs.close')} />}
            {!readOnly && lab.state === 'draft' && (
              <Button testId="lab-delete" variant="ghost" size="icon" aria-label={t('labs.delete')} onClick={() => setDeleting(true)}>
                <Icon testId="lab-delete-icon" name="trash" className="size-4" />
              </Button>
            )}
          </div>
        }
      />
      {act.isError && <FormError testId="lab-action-error" message={t(errorMessageKey(act.error, LAB_ERRORS))} />}
      {/* A live lab opened before its session started: students see it only once the session opens (labs.md, Live labs). */}
      {lab.kind === 'live' && lab.state === 'open' && lab.session_status === 'planned' && (
        <p data-testid="lab-waiting-session" role="status" className="mb-4 rounded-xl bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
          {t('lpage.live.waitingSession')}{' '}
          {lab.session_id && (
            <Link
              data-testid="lab-waiting-session-link"
              to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
              params={{ orgId, classId, sessionId: lab.session_id }}
              search={{}}
              className="font-semibold underline"
            >
              {t('lpage.live.startSession')}
            </Link>
          )}
        </p>
      )}
      {lab.state === 'closed' && (
        <p data-testid="lab-locked" className="mb-4 text-sm text-fg-muted">
          {t('labs.lockedClosed')}
        </p>
      )}
      {readOnly && (
        <p data-testid="lab-read-only" role="status" className="mb-4 rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('lpage.readOnly')}
        </p>
      )}
      <LabTabs classId={classId} lab={lab} readOnly={readOnly} editable={editable} />
      <ConfirmModal
        testId="lab-delete-confirm"
        open={deleting}
        title={t('labs.deleteTitle', { title: lab.title })}
        body={t('labs.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, LAB_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setDeleting(false)
          remove.reset()
        }}
      />
    </>
  )
}

/**
 * The tabs (Lab): the answers (KPIs, the grid, the side panel), the subject
 * and exercises (the title, the instructions, the documents, the exercises)
 * and the grade and settings (the session or dates, the grade). The two
 * settings cards share one form, so one save sends the title, the
 * instructions and the dates together; their tabs stay mounted, so
 * nothing typed is lost when another tab shows.
 */
function LabTabs({ classId, lab, readOnly, editable }: { classId: string; lab: Lab; readOnly: boolean; editable: boolean }) {
  const { t } = useI18n()
  // The dates are the org's wall clock: their card waits for its zone (M7-T09); the other tabs do not.
  const tz = useTimeZone()
  const settings = useSettings({ classId, lab, editable, tz })
  const [tab, setTab] = useState<TabId>(lab.state === 'draft' ? 'subject' : 'answers')
  return (
    <Tabs
      testId="lab-tabs"
      label={t('lpage.tabs.label')}
      value={tab}
      onChange={(id) => setTab(id as TabId)}
      tabs={[
        { id: 'answers', label: t('lpage.tab.answers'), keepMounted: true, content: <Answers classId={classId} lab={lab} readOnly={readOnly} editable={editable} onGoto={setTab} /> },
        {
          id: 'subject',
          label: t('lpage.tab.subject'),
          keepMounted: true,
          content: (
            <div data-testid="lab-subject" className="flex flex-col gap-4">
              <SubjectCard s={settings} lab={lab} editable={editable} />
              <Materials classId={classId} lab={lab} editable={editable} />
              <Exercises classId={classId} lab={lab} editable={editable} />
            </div>
          ),
        },
        {
          id: 'settings',
          label: t('lpage.tab.settings'),
          keepMounted: true,
          content: (
            <div data-testid="lab-schedule-tab" className="flex flex-col gap-4">
              <ScheduleCard s={settings} lab={lab} editable={editable} />
              <GradeSettings classId={classId} lab={lab} readOnly={readOnly} />
            </div>
          ),
        },
      ]}
    />
  )
}

/**
 * The settings form's state (title, instructions, session or dates), shared by the two cards that edit it:
 * what the professor typed over the lab's own values (`edits`), so a lab read again, or a zone that arrives
 * late, never loses it. Nothing is saved before the org's zone is known: the dates would be empty.
 */
function useSettings({ classId, lab, editable, tz }: { classId: string; lab: Lab; editable: boolean; tz: string | null }) {
  const qc = useQueryClient()
  const initial = {
    title: lab.title,
    body: lab.body_md,
    session: lab.session_id ?? '',
    opens: lab.opens_at && tz ? wallClock(lab.opens_at, tz) : '',
    closes: lab.closes_at && tz ? wallClock(lab.closes_at, tz) : '',
  }
  const [edits, setEdits] = useState<Partial<typeof initial>>({})
  const form = { ...initial, ...edits }
  // The card whose save was pressed shows the error.
  const [origin, setOrigin] = useState<'subject' | 'schedule'>('subject')
  const set = (patch: Partial<typeof initial>) => setEdits((e) => ({ ...e, ...patch }))
  // The server trims the title: a trailing space is no change.
  const dirty = JSON.stringify({ ...form, title: form.title.trim() }) !== JSON.stringify(initial)
  // A live lab's session changes while it is a draft: the class's planned or open sessions.
  const sessions = useQuery({ ...currentSessionsQuery(classId), enabled: editable && lab.kind === 'live' && lab.state === 'draft' })
  // The lab's own session stays listed (it may be closed by now: not offered to others).
  const open = (sessions.data ?? []).filter((x) => (x.status === 'planned' || x.status === 'open') && x.id !== lab.session_id)
  const save = useMutation({
    mutationFn: () =>
      saveLab(qc, classId, lab.id, {
        title: form.title.trim(),
        body_md: form.body,
        session_id: lab.kind === 'live' ? form.session || null : null,
        opens_at: lab.kind === 'normal' ? form.opens : '',
        closes_at: lab.kind === 'normal' ? form.closes : '',
      }),
    onSuccess: () => setEdits({}),
  })
  const ready = tz !== null && form.title.trim() !== ''
  const submit = (from: 'subject' | 'schedule') => (e: FormEvent) => {
    e.preventDefault()
    if (dirty && ready && !save.isPending) {
      setOrigin(from)
      save.mutate()
    }
  }
  return { form, set, dirty, ready, reset: () => setEdits({}), open, save, origin, submit }
}

type Settings = ReturnType<typeof useSettings>

/** The card's save and cancel buttons. */
function SettingsActions({ s, prefix }: { s: Settings; prefix: 'lab' | 'lab-schedule' }) {
  const { t } = useI18n()
  return (
    <div data-testid={`${prefix}-settings-actions`} className="flex justify-end gap-2">
      <Button testId={`${prefix}-reset`} variant="ghost" disabled={!s.dirty || s.save.isPending} onClick={s.reset}>
        {t('common.cancel')}
      </Button>
      <Button testId={`${prefix}-save`} type="submit" disabled={!s.dirty || !s.ready} loading={s.save.isPending}>
        {t('common.save')}
      </Button>
    </div>
  )
}

function SubjectCard({ s, lab, editable }: { s: Settings; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
  const { form, set } = s
  return (
    <form data-testid="lab-settings" noValidate onSubmit={s.submit('subject')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="lab-settings-title" className="text-base font-semibold">
        {t('labs.settings')}
      </h2>
      <Input testId="lab-title" label={t('labs.title')} dir="auto" value={form.title} maxLength={LAB_TITLE_MAX} disabled={!editable} onChange={(e) => set({ title: e.target.value })} />
      {editable ? (
        <Suspense fallback={<SkeletonText testId="lab-body-loading" lines={8} />}>
          <MarkdownEditor testId="lab-body" label={t('labs.body')} hint={t('labs.bodyHint')} value={form.body} maxLength={LAB_BODY_MAX} rows={10} onChange={(v) => set({ body: v })} />
        </Suspense>
      ) : (
        // Read only (a closed lab, an archived class): the instructions as written.
        lab.body_md !== '' && (
          <Suspense fallback={<SkeletonText testId="lab-body-view-loading" lines={4} />}>
            <Markdown testId="lab-body-view" source={lab.body_md} />
          </Suspense>
        )
      )}
      {s.save.isError && s.origin === 'subject' && <FormError testId="lab-save-error" message={t(errorMessageKey(s.save.error, LAB_ERRORS))} />}
      {editable && <SettingsActions s={s} prefix="lab" />}
    </form>
  )
}

function ScheduleCard({ s, lab, editable }: { s: Settings; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { form, set } = s
  return (
    <form data-testid="lab-schedule" noValidate onSubmit={s.submit('schedule')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="lab-schedule-title" className="text-base font-semibold">
        {t('lpage.schedule.title')}
      </h2>
      {lab.session_status === 'cancelled' && (
        <p data-testid="lab-session-cancelled" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {t(lab.state === 'draft' && editable ? 'labs.sessionCancelledPick' : 'labs.sessionCancelled')}
        </p>
      )}
      {lab.kind === 'live' ? (
        lab.state === 'draft' && editable ? (
          <Select
            testId="lab-session"
            label={t('labs.session')}
            value={form.session}
            options={[
              { value: lab.session_id ?? '', label: t('labs.liveOn', { date: lab.session_at ? fmt.dateTime(lab.session_at, 'short') : '' }) },
              ...s.open.map((x) => ({ value: x.id, label: sessionLabel(x, fmt, t('attendance.wholeClass')) })),
            ]}
            onChange={(e) => set({ session: e.target.value })}
          />
        ) : (
          <p data-testid="lab-session-fixed" className="text-sm text-fg-muted">
            {t('labs.liveOn', { date: lab.session_at ? fmt.dateTime(lab.session_at, 'short') : '' })}
          </p>
        )
      ) : (
        <WithTimeZone testId="lab-settings">
          {(tz) => (
            <div data-testid="lab-dates" className="flex flex-wrap gap-4">
              <Input testId="lab-opens" type="datetime-local" label={t('labs.opensAt', { zone: tz })} hint={t('labs.datesHint')} value={form.opens} disabled={!editable} onChange={(e) => set({ opens: e.target.value })} />
              <Input testId="lab-closes" type="datetime-local" label={t('labs.closesAt', { zone: tz })} value={form.closes} disabled={!editable} onChange={(e) => set({ closes: e.target.value })} />
            </div>
          )}
        </WithTimeZone>
      )}
      {s.save.isError && s.origin === 'schedule' && <FormError testId="lab-schedule-save-error" message={t(errorMessageKey(s.save.error, LAB_ERRORS))} />}
      {editable && <SettingsActions s={s} prefix="lab-schedule" />}
    </form>
  )
}


// The lab's grade (M4-T07): "Noter ce TP sur 20" in a category of the
// class. Turned on, the gradebook gets one manual column over 20 for the
// lab, provisional until added to the gradebook and a draft until
// published there (two switches, GF-T01); turned off, the column goes, only
// while it holds no grade. Any lab state; read only in an archived class.
function GradeSettings({ classId, lab, readOnly }: { classId: string; lab: Lab; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { orgId } = route.useParams()
  const grading = useQuery(gradingQuery(classId))
  const categories = grading.data?.categories ?? []
  const graded = Boolean(lab.grade)
  // The category picked before grading: the class's first, by default.
  const [picked, setPicked] = useState<string | null>(null)
  const category = graded ? (lab.grade!.category_id ?? '') : (picked ?? categories[0]?.id ?? '')
  const save = useMutation({
    mutationFn: (to: { on: true; category: string } | { on: false }) => (to.on ? setLabGrade(qc, classId, lab.id, to.category || null) : removeLabGrade(qc, classId, lab.id)),
  })
  const busy = save.isPending || grading.isPending
  return (
    <section data-testid="lab-grade" aria-labelledby="lab-grade-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="lab-grade-heading" className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="lab-grade-title" data-testid="lab-grade-title" className="text-base font-semibold">
          {t('labs.grade.section')}
        </h2>
        {lab.grade && (
          <Badge testId="lab-grade-published" tone={lab.grade.published_at ? 'success' : 'neutral'}>
            {lab.grade.published_at ? t('labs.grade.published', { date: fmt.dateTime(lab.grade.published_at, 'short') }) : t('labs.grade.draft')}
          </Badge>
        )}
      </div>
      <Checkbox
        testId="lab-grade-on"
        label={t('labs.grade.on')}
        hint={t('labs.grade.hint')}
        checked={graded}
        disabled={readOnly || busy}
        onChange={(e) => {
          save.reset()
          save.mutate(e.target.checked ? { on: true, category } : { on: false })
        }}
      />
      <Select
        testId="lab-grade-category"
        label={t('labs.grade.category')}
        value={category}
        disabled={readOnly || busy}
        options={[...categories.map((c) => ({ value: c.id, label: c.name })), { value: '', label: t('labs.grade.noCategory') }]}
        onChange={(e) => {
          save.reset()
          if (graded) save.mutate({ on: true, category: e.target.value })
          else setPicked(e.target.value)
        }}
      />
      {lab.grade && <FinalSwitch testId="lab-grade-final" classId={classId} columnId={lab.grade.column_id} readOnly={readOnly} />}
      {lab.grade && (
        <p data-testid="lab-grade-where" className="text-sm text-fg-muted">
          {t('labs.grade.where')}{' '}
          <Link data-testid="lab-grade-gradebook" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'grades' }} className="font-medium text-accent hover:underline">
            {t('labs.grade.gradebook')}
          </Link>
        </p>
      )}
      {save.isError && <FormError testId="lab-grade-error" message={t(errorMessageKey(save.error, LAB_ERRORS))} />}
      {grading.isError && <FormError testId="lab-grade-categories-error" message={t(errorMessageKey(grading.error, LAB_ERRORS))} />}
    </section>
  )
}

function Exercises({ classId, lab, editable }: { classId: string; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  const items = lab.exercises_list
  const move = useMutation({
    mutationFn: ({ from, to }: { from: number; to: number }) => {
      const ids = items.map((e) => e.id)
      const [x] = ids.splice(from, 1)
      ids.splice(to, 0, x!)
      return orderExercises(qc, classId, lab.id, ids)
    },
  })
  const remove = useMutation({ mutationFn: (id: string) => deleteExercise(qc, classId, lab.id, id) })
  // A live lab's exercises reach its students one by one, as released (M4-T03).
  const release = useMutation({
    mutationFn: (id: string) => releaseExercise(qc, classId, lab.id, id),
    // Closed meanwhile (the session's close, another tab): read the lab again.
    onError: (err) => {
      if (isApiError(err) && (err.code === 'lab_closed' || err.code === 'class_read_only')) {
        void qc.invalidateQueries({ queryKey: labKey(classId, lab.id) })
        void qc.invalidateQueries({ queryKey: labsKey(classId) })
      }
    },
  })
  const live = lab.kind === 'live'
  return (
    <section data-testid="lab-exercises" aria-labelledby="lab-exercises-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="lab-exercises-heading" className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="lab-exercises-title" data-testid="lab-exercises-title" className="text-base font-semibold">
          {t('labs.exercises')}
        </h2>
        {editable && !adding && items.length < LAB_EXERCISES_MAX && (
          <Button testId="lab-exercise-add" variant="secondary" size="sm" onClick={() => setAdding(true)}>
            <Icon testId="lab-exercise-add-icon" name="plus" className="size-4" />
            {t('labs.exerciseAdd')}
          </Button>
        )}
      </div>
      {live && editable && (
        <p data-testid="lab-exercises-release-hint" className="text-sm text-fg-muted">
          {t('labs.releaseHint')}
        </p>
      )}
      {items.length === 0 && !adding ? (
        <p data-testid="lab-exercises-empty" className="text-sm text-fg-muted">
          {t('labs.exercisesEmpty')}
        </p>
      ) : (
        <ol data-testid="lab-exercises-list" className="flex flex-col divide-y divide-border">
          {items.map((e, i) =>
            editing === e.id ? (
              <li key={e.id} data-testid={`lab-exercise-${e.id}`} className="py-3">
                <ExerciseForm classId={classId} lab={lab} exercise={e} onDone={() => setEditing(null)} />
              </li>
            ) : (
              <li key={e.id} data-testid={`lab-exercise-${e.id}`} className="flex flex-wrap items-center gap-2 py-3">
                <span data-testid={`lab-exercise-${e.id}-title`} dir="auto" className="min-w-0 flex-1 text-sm font-medium">
                  {t('labs.exerciseNumber', { n: i + 1 })} · {e.title}
                </span>
                {live && (
                  <Badge testId={`lab-exercise-${e.id}-released`} tone={e.released_at ? 'success' : 'neutral'}>
                    {e.released_at ? t('labs.released', { date: fmt.dateTime(e.released_at, 'short') }) : t('labs.notReleased')}
                  </Badge>
                )}
                {live && editable && !e.released_at && (
                  <Button
                    testId={`lab-exercise-${e.id}-release`}
                    variant="secondary"
                    size="sm"
                    aria-label={t('labs.releaseLabel', { title: e.title })}
                    loading={release.isPending && release.variables === e.id}
                    disabled={release.isPending}
                    onClick={() => release.mutate(e.id)}
                  >
                    {t('labs.release')}
                  </Button>
                )}
                <ExerciseFile classId={classId} lab={lab} exercise={e} editable={editable} />
                {!editable && e.body_md !== '' && (
                  <div data-testid={`lab-exercise-${e.id}-body`} className="basis-full">
                    <Suspense fallback={<SkeletonText testId={`lab-exercise-${e.id}-body-loading`} lines={2} />}>
                      <Markdown testId={`lab-exercise-${e.id}-body-view`} source={e.body_md} />
                    </Suspense>
                  </div>
                )}
                {editable && (
                  <div data-testid={`lab-exercise-${e.id}-actions`} className="flex items-center gap-1 pointer-coarse:gap-3">
                    <Button testId={`lab-exercise-${e.id}-up`} variant="ghost" size="icon" aria-label={t('labs.moveUp', { title: e.title })} disabled={i === 0 || move.isPending} onClick={() => move.mutate({ from: i, to: i - 1 })}>
                      <Icon testId={`lab-exercise-${e.id}-up-icon`} name="chevronUp" className="size-4" />
                    </Button>
                    <Button testId={`lab-exercise-${e.id}-down`} variant="ghost" size="icon" aria-label={t('labs.moveDown', { title: e.title })} disabled={i === items.length - 1 || move.isPending} onClick={() => move.mutate({ from: i, to: i + 1 })}>
                      <Icon testId={`lab-exercise-${e.id}-down-icon`} name="chevronDown" className="size-4" />
                    </Button>
                    <Button testId={`lab-exercise-${e.id}-edit`} variant="ghost" size="icon" aria-label={t('labs.exerciseEdit', { title: e.title })} onClick={() => setEditing(e.id)}>
                      <Icon testId={`lab-exercise-${e.id}-edit-icon`} name="pencil" className="size-4" />
                    </Button>
                    {lab.state === 'draft' && (
                      <Button testId={`lab-exercise-${e.id}-delete`} variant="ghost" size="icon" aria-label={t('labs.exerciseDelete', { title: e.title })} loading={remove.isPending && remove.variables === e.id} onClick={() => remove.mutate(e.id)}>
                        <Icon testId={`lab-exercise-${e.id}-delete-icon`} name="trash" className="size-4" />
                      </Button>
                    )}
                  </div>
                )}
              </li>
            ),
          )}
        </ol>
      )}
      {(move.isError || remove.isError || release.isError) && (
        <FormError testId="lab-exercises-error" message={t(errorMessageKey(move.error ?? remove.error ?? release.error, LAB_ERRORS))} />
      )}
      {adding && <ExerciseForm classId={classId} lab={lab} exercise={null} onDone={() => setAdding(false)} />}
    </section>
  )
}

function ExerciseForm({ classId, lab, exercise, onDone }: { classId: string; lab: Lab; exercise: LabExercise | null; onDone: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [title, setTitle] = useState(exercise?.title ?? '')
  const [body, setBody] = useState(exercise?.body_md ?? '')
  const id = exercise ? `lab-exercise-${exercise.id}-form` : 'lab-exercise-new'
  const save = useMutation({
    mutationFn: () => (exercise ? saveExercise(qc, classId, lab.id, exercise.id, { title, body_md: body }) : addExercise(qc, classId, lab.id, { title, body_md: body })),
    onSuccess: onDone,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && !save.isPending) save.mutate()
  }
  return (
    <form data-testid={id} noValidate onSubmit={submit} className="flex flex-col gap-3">
      <Input testId={`${id}-title`} label={t('labs.exerciseTitle')} dir="auto" value={title} maxLength={LAB_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
      <Suspense fallback={<SkeletonText testId={`${id}-body-loading`} lines={6} />}>
        <MarkdownEditor testId={`${id}-body`} label={t('labs.exerciseBody')} value={body} maxLength={LAB_BODY_MAX} rows={8} onChange={setBody} />
      </Suspense>
      {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, LAB_ERRORS))} />}
      <div data-testid={`${id}-actions`} className="flex justify-end gap-2">
        <Button testId={`${id}-cancel`} variant="ghost" onClick={onDone}>
          {t('common.cancel')}
        </Button>
        <Button testId={`${id}-submit`} type="submit" disabled={!title.trim()} loading={save.isPending}>
          {t('common.save')}
        </Button>
      </div>
    </form>
  )
}

/** A file picker that uploads on choice (testId: the input; `-field` its label). */
function PickFile({ testId, label, disabled, onPick }: { testId: string; label: string; disabled?: boolean; onPick: (f: File) => void }) {
  return (
    <label data-testid={`${testId}-field`} className="flex flex-col gap-1.5 text-sm font-medium">
      {label}
      <input
        data-testid={testId}
        type="file"
        disabled={disabled}
        className="h-10 w-full rounded-lg border border-border-strong bg-surface px-1.5 py-1 text-sm font-normal shadow-xs file:me-3 file:h-full file:rounded-md file:border-0 file:bg-surface-muted file:px-3"
        onChange={(e) => {
          const f = e.target.files?.[0]
          if (f) onPick(f)
          e.target.value = ''
        }}
      />
    </label>
  )
}

/** A file's link (a download) and its size in the locale's units. */
function FileLink({ testId, file }: { testId: string; file: LabFile }) {
  const fmt = useFormat()
  return (
    <a data-testid={testId} href={file.url} target="_blank" rel="noreferrer" dir="auto" className="min-w-0 truncate text-sm font-medium text-accent hover:underline">
      {file.name} <span data-testid={`${testId}-size`} className="text-xs font-normal tabular-nums text-fg-muted">({formatBytes(fmt, file.size)})</span>
    </a>
  )
}

// The lab's materials (M4-T01b): files added and removed while the lab is not closed.
function Materials({ classId, lab, editable }: { classId: string; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const add = useMutation({ mutationFn: (file: File) => attachLabFile(qc, classId, lab.id, file) })
  const remove = useMutation({ mutationFn: (id: string) => detachLabFile(qc, classId, lab.id, id) })
  if (!editable && lab.files.length === 0) return null
  return (
    <section data-testid="lab-files" aria-labelledby="lab-files-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 id="lab-files-title" data-testid="lab-files-title" className="text-base font-semibold">
        {t('labs.files')}
      </h2>
      {lab.files.length === 0 ? (
        <p data-testid="lab-files-empty" className="text-sm text-fg-muted">
          {t('labs.filesEmpty')}
        </p>
      ) : (
        <ul data-testid="lab-files-list" className="flex flex-col divide-y divide-border">
          {lab.files.map((f) => (
            <li key={f.id} data-testid={`lab-file-${f.id}`} className="flex items-center gap-2 py-2">
              <FileLink testId={`lab-file-${f.id}-link`} file={f} />
              {editable && (
                <Button
                  testId={`lab-file-${f.id}-remove`}
                  variant="ghost"
                  size="icon"
                  className="ms-auto"
                  aria-label={t('labs.fileRemove', { name: f.name })}
                  loading={remove.isPending && remove.variables === f.id}
                  onClick={() => {
                    // One error shown at a time: a new attempt clears the other's.
                    add.reset()
                    remove.mutate(f.id)
                  }}
                >
                  <Icon testId={`lab-file-${f.id}-remove-icon`} name="trash" className="size-4" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && lab.files.length < LAB_FILES_MAX && (
        <PickFile
          testId="lab-files-add"
          label={add.isPending ? t('items.uploading') : t('labs.fileAdd')}
          disabled={add.isPending}
          onPick={(f) => {
            remove.reset()
            add.mutate(f)
          }}
        />
      )}
      {(add.isError || remove.isError) && <FormError testId="lab-files-error" message={t(errorMessageKey(add.error ?? remove.error, LAB_ERRORS))} />}
    </section>
  )
}

// An exercise given as a file (M4-T01b): its link; a file chosen, replaced or removed while editable.
function ExerciseFile({ classId, lab, exercise, editable }: { classId: string; lab: Lab; exercise: LabExercise; editable: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const set = useMutation({ mutationFn: (file: File | null) => setExerciseFile(qc, classId, lab.id, exercise.id, file) })
  const id = `lab-exercise-${exercise.id}-file`
  if (!editable && !exercise.file) return null
  return (
    <div data-testid={id} className="flex basis-full flex-wrap items-end gap-2">
      {exercise.file && <FileLink testId={`${id}-link`} file={exercise.file} />}
      {editable && (
        <>
          <div data-testid={`${id}-pick`} className="min-w-0 flex-1 basis-56">
            <PickFile
              testId={`${id}-input`}
              label={set.isPending ? t('items.uploading') : exercise.file ? t('labs.exerciseFileReplace') : t('labs.exerciseFile')}
              disabled={set.isPending}
              onPick={(f) => set.mutate(f)}
            />
          </div>
          {exercise.file && (
            <Button testId={`${id}-remove`} variant="ghost" size="sm" disabled={set.isPending} onClick={() => set.mutate(null)}>
              {t('labs.exerciseFileRemove')}
            </Button>
          )}
        </>
      )}
      {set.isError && (
        <div data-testid={`${id}-failed`} className="basis-full">
          <FormError testId={`${id}-error`} message={t(errorMessageKey(set.error, LAB_ERRORS))} />
        </div>
      )}
    </div>
  )
}

// The progress grid (M4-T04, replacing M4-T02b's list): one row per student
// expected to answer (the class's active students, a live lab's session
// group only; a student who answered and is no longer listed comes last,
// marked), one column per exercise (a live lab's unreleased ones marked),
// each cell the student's latest version and its time. It fills live from
// the lab's staff channel (lab-grid-api.ts); a cell opens the answer with
// its revisions, newest first. Rows are memoized: a pushed cell re-renders
// its row only.
type RowFilter = LiveFilter
const ROW_FILTERS: RowFilter[] = ['all', 'none', 'done']

/** The Réponses tab: a draft has no answers yet; otherwise the KPIs, the grid and, on a desktop, the side panels. */
function Answers(props: { classId: string; lab: Lab; readOnly: boolean; editable: boolean; onGoto: (tab: TabId) => void }) {
  const { t } = useI18n()
  if (props.lab.state === 'draft') {
    return <EmptyState testId="lab-answers-draft" icon="inbox" title={t('lpage.draft.title')} description={t('lpage.draft.hint')} />
  }
  return <AnswersView {...props} />
}

function AnswersView({ classId, lab, readOnly, editable, onGoto }: { classId: string; lab: Lab; readOnly: boolean; editable: boolean; onGoto: (tab: TabId) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const socket = useSocket()
  const { status } = useSocketState()
  const phone = useIsPhone()
  // A live lab's room: the median times are the server's figures, read again each minute; the room read (help queue, idle students, threshold) each 30 s.
  const liveRoom = lab.kind === 'live' && lab.state === 'open'
  const grid = useQuery({ ...labSubmissionsQuery(classId, lab.id), refetchInterval: liveRoom ? 60_000 : false })
  const room = useQuery({ ...roomQuery(classId, lab.id), enabled: liveRoom })
  const [open, setOpen] = useState<string | null>(null)
  const [filter, setFilter] = useState<RowFilter>('all')
  // The student whose answers a phone's sheet lists.
  const [sheet, setSheet] = useState<string | null>(null)
  // Online (again): attach to the channel, then read the grid again.
  useEffect(() => {
    if (status !== 'online') return
    watchGrid(socket, qc, lab.id).catch(() => undefined)
  }, [status, socket, qc, lab.id])
  useEffect(() => () => leaveGrid(socket), [socket, lab.id])
  const exercises = lab.exercises_list
  const rows = useMemo(() => (grid.data ? gridRows(grid.data, exercises) : []), [grid.data, exercises])
  const openEx = useMemo(() => openExercises(lab), [lab])
  const stats = useMemo(() => gridStats(rows, lab), [rows, lab])
  const toggle = useCallback((id: string) => setOpen((cur) => (cur === id ? null : id)), [])
  const openSheet = useCallback((memberId: string) => setSheet(memberId), [])
  // The student whose reopen (M4-T06) is being set, in the dialog.
  const [extending, setExtending] = useState<string | null>(null)
  const extend = useCallback((memberId: string) => setExtending(memberId), [])
  const extendRow = extending ? rows.find((r) => r.member_id === extending) : undefined
  // Re-rendered when a running reopen ends or a typing signal lapses, so a row says so on time.
  const now = useNow(useMemo(() => rows.flatMap((r) => [r.extension, ...r.drafting]), [rows]))
  const live = lab.kind === 'live'
  // A graded lab (M4-T07): its column's cells, from the gradebook; a grade
  // typed here is the gradebook's cell write.
  const columnId = lab.grade?.column_id ?? null
  const book = useQuery({ ...gradebookQuery(classId), enabled: columnId !== null })
  const gradeIndex = columnId && book.data ? book.data.columns.findIndex((c) => c.id === columnId) : -1
  const bookStudents = useMemo(() => new Map((book.data?.students ?? []).map((s) => [s.member_id, s])), [book.data])
  const [gradeError, setGradeError] = useState<unknown>(null)
  const saveGrade = useCallback(
    async (memberId: string, value: number | null) => {
      if (!columnId) return false
      setGradeError(null)
      try {
        await setGrade(qc, classId, columnId, memberId, value)
        return true
      } catch (err) {
        setGradeError(err)
        void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
        return false
      }
    },
    [qc, classId, columnId],
  )
  const gradeOf = (memberId: string): GradeProps | null =>
    columnId === null ? null : { student: gradeIndex < 0 ? undefined : bookStudents.get(memberId), index: gradeIndex, loaded: !book.isPending, onSave: readOnly ? null : saveGrade }
  const opened = open ? grid.data?.submissions.find((s) => s.id === open) : undefined
  const number = (exerciseId: string) => exercises.findIndex((e) => e.id === exerciseId) + 1
  const helpSet = useMemo(() => new Set((room.data?.help ?? []).map((h) => h.member_id)), [room.data])
  const idleSet = useMemo(() => new Set((room.data?.inactive ?? []).map((x) => x.member_id)), [room.data])
  const behind = useMemo(() => behindExercise(lab), [lab])
  const filterCtx = useMemo(() => ({ help: helpSet, idle: idleSet, openEx, behind }), [helpSet, idleSet, openEx, behind])
  const counts = useMemo(() => {
    const c = {} as Record<RowFilter, number>
    for (const f of LIVE_FILTERS) c[f] = liveFilterRows(rows, f, filterCtx).length
    return c
  }, [rows, filterCtx])
  const shown = useMemo(() => liveFilterRows(rows, filter, filterCtx), [rows, filter, filterCtx])
  const filters = liveRoom ? LIVE_FILTERS.filter((f) => f !== 'behind' || behind !== null) : ROW_FILTERS
  const sheetRow = sheet ? rows.find((r) => r.member_id === sheet) : undefined
  const closeSheet = () => {
    setSheet(null)
    setOpen(null)
  }
  const panel = opened && (
    <AnswerPanel
      classId={classId}
      labId={lab.id}
      answer={opened}
      title={`${opened.name} · ${t('labs.exerciseNumber', { n: number(opened.exercise_id) })}`}
      readOnly={readOnly}
      onClose={() => setOpen(null)}
      onReopen={readOnly ? null : () => extend(opened.member_id)}
    />
  )
  return (
    <div data-testid="lab-answers-view" className="flex flex-col gap-4">
      {liveRoom ? !phone && <LiveKpis lab={lab} stats={stats} grid={grid.data} room={room} loading={grid.isPending} /> : <Kpis stats={stats} loading={grid.isPending} phone={phone} />}
      {liveRoom && phone && <LiveAside classId={classId} lab={lab} stats={stats} room={room} readOnly={readOnly} />}
      <div data-testid="lab-answers-main" className={cn('grid gap-4', !phone && (liveRoom ? 'lg:grid-cols-[minmax(0,1fr)_24rem] lg:items-start' : 'lg:grid-cols-[minmax(0,1fr)_21rem] lg:items-start'))}>
        <section data-testid="lab-answers" aria-labelledby="lab-answers-title" className="flex min-w-0 flex-col rounded-2xl border border-border bg-surface shadow-sm">
          <div data-testid="lab-answers-bar" className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4.5 pt-4 max-md:px-4">
            <div data-testid="lab-answers-heading" className="flex flex-wrap items-center gap-3">
              <h2 id="lab-answers-title" data-testid="lab-answers-title" className="text-heading font-semibold">
                {t(liveRoom ? 'lpage.live.room' : 'labs.answers')}
              </h2>
              {lab.state === 'open' && status === 'online' && (
                <Badge testId="lab-answers-live" tone="success" dot>
                  {t(liveRoom ? 'lpage.live.updating' : 'lpage.answers.live')}
                </Badge>
              )}
              {liveRoom && <RoomLegend />}
            </div>
            {rows.length > 0 && (
              <div data-testid="lab-answers-filters-slot" className="max-md:-mx-4 max-md:basis-full">
                <ChipRow testId="lab-answers-filters" label={t('lpage.filter.label')} className="md:py-0 max-md:py-1">
                  {filters.map((f) => (
                    <FilterChip key={f} testId={`lab-answers-filter-${f}`} pressed={filter === f} count={counts[f]} onClick={() => setFilter(f)}>
                      {f === 'behind' ? t('lpage.filter.behind', { n: (behind ?? 0) + 1 }) : t(`lpage.filter.${f}`)}
                    </FilterChip>
                  ))}
                </ChipRow>
              </div>
            )}
          </div>
          {grid.isPending ? (
            <div data-testid="lab-answers-loading" aria-hidden="true" className="flex flex-col gap-2 p-4">
              {[0, 1, 2, 3].map((i) => (
                <Skeleton key={i} testId={`lab-answers-loading-row-${i}`} className="h-12 rounded-xl" />
              ))}
            </div>
          ) : grid.isError ? (
            <div data-testid="lab-answers-failed" className="flex flex-wrap items-center gap-3 p-4">
              <FormError testId="lab-answers-error" message={t(errorMessageKey(grid.error, LAB_ERRORS))} />
              <Button testId="lab-answers-retry" size="sm" variant="secondary" onClick={() => void grid.refetch()}>
                {t('lpage.retry')}
              </Button>
            </div>
          ) : rows.length === 0 ? (
            <p data-testid="lab-answers-empty" className="p-4 text-sm text-fg-muted">
              {t('labs.gridEmpty')}
            </p>
          ) : shown.length === 0 ? (
            <div data-testid="lab-answers-nomatch-slot" className="p-4">
              <EmptyState
                testId="lab-answers-nomatch"
                icon="search"
                title={t('lpage.noMatch')}
                action={
                  <Button testId="lab-answers-clear" variant="secondary" onClick={() => setFilter('all')}>
                    {t('lpage.clear')}
                  </Button>
                }
              />
            </div>
          ) : liveRoom ? (
            <>
              <div data-testid="lab-grid-slot" className="mt-3">
                <RoomGrid
                  rows={shown}
                  exercises={exercises}
                  openEx={openEx}
                  help={helpSet}
                  idle={idleSet}
                  open={open}
                  onOpen={toggle}
                  onSheet={phone ? openSheet : null}
                  onExtend={readOnly ? null : extend}
                  now={now}
                  phone={phone}
                />
              </div>
              {room.data?.message && (
                <p data-testid="lab-room-message" dir="auto" className="mx-4.5 mt-3 rounded-xl bg-surface-muted px-3 py-2 text-body-sm text-fg-secondary max-md:mx-4">
                  <span data-testid="lab-room-message-label" className="font-semibold">
                    {t('lpage.live.lastMessage')}
                  </span>{' '}
                  {room.data.message.text}
                </p>
              )}
              <p data-testid="lab-room-hint" className="px-4.5 py-3 text-body-sm text-fg-muted max-md:px-4">
                {t(phone ? 'lpage.grid.legend' : 'lpage.live.footer', { shown: shown.length, total: rows.length })}
              </p>
            </>
          ) : phone ? (
            <>
              <ul data-testid="lab-grid-list" aria-label={t('lpage.grid.label')} className="mt-2 flex flex-col divide-y divide-border border-t border-border px-4">
                {shown.map((row) => (
                  <PhoneRow key={row.member_id} row={row} exercises={exercises} openEx={openEx} now={now} onOpen={openSheet} />
                ))}
              </ul>
              <p data-testid="lab-grid-legend" className="border-t border-border px-4 py-3 text-center text-caption text-fg-muted">
                {t('lpage.grid.legend')}
              </p>
            </>
          ) : (
            <>
              <div data-testid="lab-grid" className="mt-3 max-h-[70vh] overflow-auto border-y border-border">
                <table data-testid="lab-grid-table" className="w-full border-collapse text-sm">
                  <thead data-testid="lab-grid-head" className="sticky top-0 z-10 bg-surface-muted">
                    <tr data-testid="lab-grid-head-row">
                      <th data-testid="lab-grid-head-student" scope="col" className="sticky start-0 bg-surface-muted px-4.5 py-2.5 text-start text-body-sm font-medium text-fg-secondary">
                        {t('labs.gridStudent')}
                      </th>
                      {exercises.map((e, i) => (
                        <th key={e.id} data-testid={`lab-grid-col-${e.id}`} scope="col" className="min-w-40 px-1 py-2.5 text-start text-body-sm font-medium text-fg-secondary">
                          <span data-testid={`lab-grid-col-${e.id}-title`} title={e.title} className="line-clamp-2">
                            {t('lpage.grid.col', { n: i + 1, title: e.title })}
                          </span>
                          {live && e.released_at === null && (
                            <span data-testid={`lab-grid-col-${e.id}-not-open`} className="mt-0.5 block">
                              <Badge testId={`lab-grid-col-${e.id}-not-open-badge`} tone="neutral">
                                {t('labs.notReleased')}
                              </Badge>
                            </span>
                          )}
                        </th>
                      ))}
                      {columnId && (
                        <th data-testid="lab-grid-col-grade" scope="col" className="px-3 py-2.5 text-start text-body-sm font-medium whitespace-nowrap text-fg-secondary">
                          {t('labs.grade.column')}
                        </th>
                      )}
                      <th data-testid="lab-grid-col-actions" scope="col" className="px-4.5 py-2.5">
                        <span data-testid="lab-grid-col-actions-label" className="sr-only">
                          {t('lpage.grid.actions')}
                        </span>
                      </th>
                    </tr>
                  </thead>
                  <tbody data-testid="lab-grid-body" className="divide-y divide-border">
                    {shown.map((row) => (
                      <GridRow
                        key={row.member_id}
                        row={row}
                        exercises={exercises}
                        openEx={openEx}
                        open={open !== null && row.cells.some((c) => c?.id === open) ? open : null}
                        onOpen={toggle}
                        onExtend={readOnly ? null : extend}
                        now={now}
                        grade={row.former ? null : gradeOf(row.member_id)}
                        graded={columnId !== null}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
              <p data-testid="lab-grid-hint" className="px-4.5 py-3 text-body-sm text-fg-muted">
                {t('lpage.grid.footer', { shown: shown.length, total: rows.length })}
              </p>
            </>
          )}
          {columnId !== null && rows.length > 0 && !phone && !liveRoom && (
            <p data-testid="lab-grid-grade-hint" className="px-4.5 pb-3 text-body-sm text-fg-muted">
              {t('labs.grade.gridHint')}
            </p>
          )}
          {gradeError !== null && <FormError testId="lab-grid-grade-error" message={t(errorMessageKey(gradeError, GRADEBOOK_ERRORS))} />}
          {columnId !== null && book.isError && <FormError testId="lab-grid-grades-load-error" message={t(errorMessageKey(book.error, GRADEBOOK_ERRORS))} />}
        </section>
        {!phone && (
          <aside data-testid="lab-aside" aria-label={t('lpage.aside.label')} className="flex min-w-0 flex-col gap-4">
            {panel}
            {liveRoom ? (
              <LiveAside classId={classId} lab={lab} stats={stats} room={room} readOnly={readOnly} />
            ) : (
              <>
                <AsideExercises lab={lab} stats={stats} editable={editable} onGoto={onGoto} />
                <AsideGrade classId={classId} lab={lab} onGoto={onGoto} />
              </>
            )}
          </aside>
        )}
      </div>
      {phone && (
        <BottomSheet testId="lab-student-sheet" open={sheetRow !== undefined} onClose={closeSheet} title={sheetRow?.name ?? ''} closeLabel={t('common.close')}>
          {sheetRow && (
            <div data-testid="lab-student-sheet-content" className="flex flex-col gap-3 px-4 pb-4">
              <ul data-testid="lab-student-sheet-list" className="flex flex-col gap-1.5">
                {exercises.map((e, i) => {
                  const s = sheetRow.cells[i]
                  const cell = `lab-grid-cell-${sheetRow.member_id}-${e.id}`
                  return (
                    <li key={e.id} data-testid={cell}>
                      {s ? (
                        <AnswerTile
                          testId={`${cell}-open`}
                          tone="done"
                          selected={open === s.id}
                          label={t('lpage.sheet.cellLabel', { n: i + 1, rev: s.rev })}
                          onClick={() => toggle(s.id)}
                        >
                          {t('lpage.sheet.exercise', { n: i + 1 })} ·{' '}
                          <span data-testid={`${cell}-rev`} className="font-semibold">
                            {t('lpage.grid.rev', { rev: s.rev })}
                          </span>
                        </AnswerTile>
                      ) : (
                        <AnswerTile testId={`${cell}-none`} tone="none">
                          {t('lpage.sheet.exercise', { n: i + 1 })} · {t('labs.gridNoAnswer')}
                        </AnswerTile>
                      )}
                    </li>
                  )
                })}
              </ul>
              {panel}
              {!readOnly && (
                <Button
                  testId="lab-student-sheet-reopen"
                  variant="secondary"
                  onClick={() => {
                    closeSheet()
                    extend(sheetRow.member_id)
                  }}
                >
                  <Icon testId="lab-student-sheet-reopen-icon" name="rotateCcw" className="size-4" />
                  {t('labs.extension.grant')}
                </Button>
              )}
            </div>
          )}
        </BottomSheet>
      )}
      {extendRow && <ExtensionDialog key={extendRow.member_id} classId={classId} lab={lab} row={extendRow} now={now} onClose={() => setExtending(null)} />}
    </div>
  )
}

/** The lab's figures (Lab, MLab): who started, and each exercise's answers with its versions and, flagged, the hardest. */
function Kpis({ stats, loading, phone }: { stats: GridStats; loading: boolean; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (loading) {
    return (
      <div data-testid="lab-kpis-loading" aria-hidden="true" className="grid grid-cols-2 gap-2.5 md:grid-cols-[repeat(auto-fit,minmax(10.625rem,1fr))] md:gap-3">
        {[0, 1, 2, 3].slice(0, phone ? 2 : 4).map((i) => (
          <Skeleton key={i} testId={`lab-kpis-loading-${i}`} className="h-24 rounded-xl" />
        ))}
      </div>
    )
  }
  // The first exercises, each with its figure; a hardest beyond them is still flagged in the side list.
  const cards = stats.perExercise
    .map((x, i) => ({ ...x, n: i + 1 }))
    .filter((x) => x.open && (phone ? x.id === stats.hardest : true))
    .slice(0, 6)
  return (
    <StatGrid testId="lab-kpis" label={t('lpage.kpi.label')}>
      <StatCard
        testId="lab-kpi-started"
        label={t('lpage.kpi.started')}
        value={
          <span data-testid="lab-kpi-started-figure" dir="ltr">
            {fmt.number(stats.started)} / {fmt.number(stats.students)}
          </span>
        }
        note={stats.notStarted > 0 ? t(phone ? 'lpage.kpi.noneShort' : 'lpage.kpi.none', { count: stats.notStarted }) : undefined}
      />
      {cards.map((x) => {
        const hardest = x.id === stats.hardest
        const note = [
          phone ? t('lpage.kpi.answersShort') : t('lpage.kpi.answers'),
          !phone && x.revised > 0 ? t('lpage.kpi.revised', { count: x.revised }) : '',
          hardest ? t(phone ? 'lpage.kpi.hardestShort' : 'lpage.kpi.hardest') : '',
        ]
          .filter(Boolean)
          .join(' · ')
        return <StatCard key={x.id} testId={`lab-kpi-ex-${x.id}`} label={t('labs.exerciseNumber', { n: x.n })} value={fmt.number(x.answers)} tone={hardest ? 'warning' : 'default'} note={note} />
      })}
    </StatGrid>
  )
}

/** A phone row: the student and one chip per exercise; it opens the sheet with their answers. */
const PhoneRow = memo(
  function PhoneRow({ row, exercises, openEx, now, onOpen }: { row: GridRowData; exercises: LabExercise[]; openEx: boolean[]; now: number; onOpen: (memberId: string) => void }) {
    const { t } = useI18n()
    const id = `lab-grid-row-${row.member_id}`
    const { answered, total } = rowProgress(row, openEx)
    return (
      <li data-testid={id}>
        <button
          type="button"
          data-testid={`${id}-open`}
          aria-label={`${row.name} · ${t('lpage.grid.rendered', { done: answered, total })}`}
          onClick={() => onOpen(row.member_id)}
          className="flex min-h-14 w-full items-center gap-3 py-2 text-start"
        >
          <Avatar testId={`${id}-avatar`} name={row.name} toneKey={row.member_id} size={32} />
          <span data-testid={`${id}-name`} className="flex min-w-0 flex-1 flex-col">
            <span data-testid={`${id}-name-text`} dir="auto" className="truncate text-body font-semibold">
              {row.name}
            </span>
            {row.former && (
              <span data-testid={`${id}-former`} className="text-caption text-warning-fg">
                {t('labs.gridFormer')}
              </span>
            )}
          </span>
          <span data-testid={`${id}-chips`} className="flex shrink-0 items-center gap-1.5">
            {exercises.map((e, i) => {
              const typing = stillRunning(row.drafting[i] ?? null, now)
              const tone: AnswerTone = row.cells[i] ? 'done' : typing ? 'typing' : 'none'
              const state = tone === 'done' ? t('lpage.chip.done') : tone === 'typing' ? t('lpage.grid.typing') : t('labs.gridNoAnswer')
              return (
                <AnswerChip key={e.id} testId={`lab-grid-chip-${row.member_id}-${e.id}`} tone={tone} label={`${t('labs.exerciseNumber', { n: i + 1 })} : ${state}`}>
                  {i + 1}
                </AnswerChip>
              )
            })}
          </span>
        </button>
      </li>
    )
  },
  (a, b) => a.exercises === b.exercises && a.openEx === b.openEx && a.now === b.now && a.onOpen === b.onOpen && sameGridRow(a.row, b.row),
)

/** The open answer beside the grid (a bottom sheet on a phone): its versions, the professor's feedback, and "Rouvrir l'exercice". */
function AnswerPanel({
  classId,
  labId,
  answer,
  title,
  readOnly,
  onClose,
  onReopen,
}: {
  classId: string
  labId: string
  answer: LabSubmissionSummary
  title: string
  readOnly: boolean
  onClose: () => void
  onReopen: (() => void) | null
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <section data-testid="lab-grid-detail" aria-label={title} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4.5 shadow-sm">
      <div data-testid="lab-grid-detail-head" className="flex items-start gap-2">
        <h3 data-testid="lab-grid-detail-title" dir="auto" className="min-w-0 flex-1 text-heading font-semibold">
          {title}
        </h3>
        <IconButton testId="lab-grid-detail-close" label={t('common.close')} icon="close" size="sm" onClick={onClose} />
      </div>
      <div data-testid="lab-grid-detail-version">
        <Badge testId="lab-grid-detail-version-badge" tone="success">
          {t('labs.answerRev', { rev: answer.rev })} · {fmt.dateTime(answer.updated_at, 'short')}
        </Badge>
      </div>
      <AnswerDetail classId={classId} labId={labId} id={answer.id} readOnly={readOnly} />
      {onReopen && (
        <div data-testid="lab-grid-detail-actions" className="flex flex-wrap gap-2">
          <Button testId="lab-grid-detail-reopen" variant="secondary" size="sm" onClick={onReopen}>
            <Icon testId="lab-grid-detail-reopen-icon" name="rotateCcw" className="size-4" />
            {t('lpage.panel.reopen')}
          </Button>
        </div>
      )}
    </section>
  )
}

/** The side list of exercises (Lab): their number, files, answers over students and the hardest; the pencil and "Ajouter" go to the subject tab, where they are edited. */
function AsideExercises({ lab, stats, editable, onGoto }: { lab: Lab; stats: GridStats; editable: boolean; onGoto: (tab: TabId) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const per = new Map(stats.perExercise.map((x) => [x.id, x]))
  return (
    <section data-testid="lab-aside-exercises" aria-labelledby="lab-aside-exercises-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4.5 shadow-sm">
      <div data-testid="lab-aside-exercises-heading" className="flex items-center justify-between gap-2">
        <h2 id="lab-aside-exercises-title" data-testid="lab-aside-exercises-title" className="text-heading font-semibold">
          {t('labs.exercises')}
        </h2>
        {editable && lab.exercises_list.length < LAB_EXERCISES_MAX && (
          <Button testId="lab-aside-exercise-add" variant="secondary" size="sm" onClick={() => onGoto('subject')}>
            <Icon testId="lab-aside-exercise-add-icon" name="plus" className="size-4" />
            {t('lpage.aside.add')}
          </Button>
        )}
      </div>
      {lab.exercises_list.length === 0 ? (
        <p data-testid="lab-aside-exercises-empty" className="text-sm text-fg-muted">
          {t('labs.exercisesEmpty')}
        </p>
      ) : (
        <ol data-testid="lab-aside-exercises-list" className="flex flex-col">
          {lab.exercises_list.map((e, i) => {
            const x = per.get(e.id)
            return (
              <li key={e.id} data-testid={`lab-aside-exercise-${e.id}`} className="flex items-center gap-3 border-t border-border py-2.5 first:border-t-0">
                <span data-testid={`lab-aside-exercise-${e.id}-n`} aria-hidden="true" className="flex size-7 shrink-0 items-center justify-center rounded-sm bg-inverse text-caption font-semibold text-inverse-fg">
                  {i + 1}
                </span>
                <span data-testid={`lab-aside-exercise-${e.id}-text`} className="flex min-w-0 flex-1 flex-col">
                  <span data-testid={`lab-aside-exercise-${e.id}-title`} dir="auto" className="truncate text-body font-semibold">
                    {e.title}
                  </span>
                  <span data-testid={`lab-aside-exercise-${e.id}-meta`} className="truncate text-caption text-fg-muted">
                    {t(e.file ? 'lpage.aside.withFile' : 'lpage.aside.noFile')}
                    {lab.kind === 'live' && e.released_at === null ? ` · ${t('labs.notReleased')}` : ''}
                    {stats.hardest === e.id ? ` · ${t('lpage.kpi.hardest')}` : ''}
                  </span>
                </span>
                {x?.open && (
                  <span data-testid={`lab-aside-exercise-${e.id}-count`} dir="ltr" className="shrink-0 text-body-sm tabular-nums text-fg-muted">
                    <strong data-testid={`lab-aside-exercise-${e.id}-answers`} className="text-fg">
                      {fmt.number(x.answers)}
                    </strong>{' '}
                    / {fmt.number(stats.students)}
                  </span>
                )}
                {editable && (
                  <IconButton testId={`lab-aside-exercise-${e.id}-edit`} label={t('labs.exerciseEdit', { title: e.title })} icon="pencil" size="sm" onClick={() => onGoto('subject')} />
                )}
              </li>
            )
          })}
        </ol>
      )}
      {lab.files.length > 0 && (
        <ul data-testid="lab-aside-files" className="flex flex-col gap-2 border-t border-border pt-3">
          {lab.files.map((f) => (
            <li key={f.id} data-testid={`lab-aside-file-${f.id}`} className="flex min-w-0 items-center gap-2 rounded-xl bg-surface-muted px-3 py-2">
              <Icon testId={`lab-aside-file-${f.id}-icon`} name="file" className="size-4 shrink-0 text-fg-muted" />
              <FileLink testId={`lab-aside-file-${f.id}-link`} file={f} />
              <span data-testid={`lab-aside-file-${f.id}-hint`} className="shrink-0 text-caption text-fg-muted">
                · {t('lpage.aside.labFile')}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/** The side summary of the lab's grade; the checkbox and the category are in the settings tab. */
function AsideGrade({ classId, lab, onGoto }: { classId: string; lab: Lab; onGoto: (tab: TabId) => void }) {
  const { t } = useI18n()
  const grading = useQuery(gradingQuery(classId))
  const category = lab.grade?.category_id ? (grading.data?.categories ?? []).find((c) => c.id === lab.grade!.category_id)?.name : undefined
  return (
    <section data-testid="lab-aside-grade" aria-labelledby="lab-aside-grade-title" className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-4.5 shadow-sm">
      <h2 id="lab-aside-grade-title" data-testid="lab-aside-grade-title" className="text-heading font-semibold">
        {t('labs.grade.section')}
      </h2>
      <p data-testid="lab-aside-grade-text" className="text-body-sm text-fg-muted">
        {lab.grade ? (category ? t('lpage.aside.gradedIn', { category }) : t('lpage.aside.graded')) : t('lpage.aside.notGraded')}
      </p>
      <div data-testid="lab-aside-grade-actions">
        <Button testId="lab-aside-grade-edit" variant="secondary" size="sm" onClick={() => onGoto('settings')}>
          {t('lpage.aside.gradeEdit')}
        </Button>
      </div>
    </section>
  )
}

interface GridRowProps {
  row: GridRowData
  exercises: LabExercise[]
  /** Per exercise: whether students can answer it now (a live lab's released ones). */
  openEx: boolean[]
  /** The answer open beside the grid when it is in this row. */
  open: string | null
  onOpen: (id: string) => void
  /** Opens the reopen dialog of a student (M4-T06); null: read only. */
  onExtend: ((memberId: string) => void) | null
  /** The time a reopen is compared with (useNow: changes when one ends). */
  now: number
  /** A graded lab's grade cell of this row (M4-T07); null: none (not graded, or a student no longer listed). */
  grade: GradeProps | null
  /** Whether the lab is graded (the row then has a grade column, empty for a student no longer listed). */
  graded: boolean
}

/** A row's grade (M4-T07): the student's gradebook line (undefined: not loaded, or not listed there), the column's place in it, the save (null: read only). */
interface GradeProps {
  student: BookStudent | undefined
  index: number
  /** Whether the gradebook's read is over (done or failed). */
  loaded: boolean
  /** Answers whether the grade was saved. */
  onSave: ((memberId: string, value: number | null) => Promise<boolean>) | null
}

const sameGrade = (a: GradeProps | null, b: GradeProps | null) =>
  a === b || (a !== null && b !== null && a.student === b.student && a.index === b.index && a.loaded === b.loaded && a.onSave === b.onSave)

/** Rows re-render only when one of their own cells changed (a pushed revision touches one row). */
const sameRow = (a: GridRowProps, b: GridRowProps) =>
  a.exercises === b.exercises &&
  a.openEx === b.openEx &&
  a.open === b.open &&
  a.onOpen === b.onOpen &&
  a.onExtend === b.onExtend &&
  a.now === b.now &&
  a.graded === b.graded &&
  sameGrade(a.grade, b.grade) &&
  sameGridRow(a.row, b.row)

/** A reopen (M4-T06) still running at now. */
const stillRunning = (until: string | null, now: number) => until !== null && Date.parse(until) > now

const GridRow = memo(function GridRow({ row, exercises, openEx, open, onOpen, onExtend, now, grade, graded }: GridRowProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `lab-grid-row-${row.member_id}`
  const running = stillRunning(row.extension, now)
  const until = row.extension ? t(running ? 'labs.extension.until' : 'labs.extension.expired', { date: fmt.dateTime(row.extension, 'short') }) : null
  const { answered, total } = rowProgress(row, openEx)
  // A student no longer listed shows a reopen they still hold, to remove it.
  const reopenable = !row.former || row.extension !== null
  return (
    <tr data-testid={id}>
      <th data-testid={`${id}-name`} scope="row" className="sticky start-0 max-w-64 bg-surface px-4.5 py-2.5 text-start font-medium">
        <span data-testid={`${id}-who`} className="flex items-center gap-3">
          <Avatar testId={`${id}-avatar`} name={row.name} toneKey={row.member_id} size={32} />
          <span data-testid={`${id}-who-text`} className="flex min-w-0 flex-col">
            <span data-testid={`${id}-name-text`} dir="auto" className="block truncate text-body font-semibold">
              {row.name}
            </span>
            <span data-testid={`${id}-progress`} className="block text-caption font-normal text-fg-muted tabular-nums">
              {t('lpage.grid.rendered', { done: answered, total })}
            </span>
          </span>
        </span>
        {row.former && (
          <span data-testid={`${id}-former`} title={t('labs.gridFormerHint')}>
            <Badge testId={`${id}-former-badge`} tone="warning">
              {t('labs.gridFormer')}
            </Badge>
          </span>
        )}
      </th>
      {exercises.map((e, i) => {
        const s = row.cells[i]
        const cell = `lab-grid-cell-${row.member_id}-${e.id}`
        const mark = s ? activeMark(s) : null
        const typing = stillRunning(row.drafting[i] ?? null, now)
        return (
          <td key={e.id} data-testid={cell} className="px-1 py-1.5">
            {s ? (
              <AnswerTile
                testId={`${cell}-open`}
                tone="done"
                typing={typing}
                selected={open === s.id}
                label={t('labs.gridCell', { name: row.name, n: i + 1, rev: s.rev, date: fmt.dateTime(s.updated_at, 'short') }) + (mark ? ` · ${t(`labs.feedback.${mark.status}`)}` : '') + (typing ? ` · ${t('lpage.grid.typing')}` : '')}
                onClick={() => onOpen(s.id)}
              >
                <span data-testid={`${cell}-rev`} className="font-semibold">
                  {t('lpage.grid.rev', { rev: s.rev })}
                </span>
                {' · '}
                <span data-testid={`${cell}-at`}>{fmt.dateTime(s.updated_at, 'short')}</span>
                {mark && (
                  <span data-testid={`${cell}-mark`} className="ms-1.5">
                    <Badge testId={`${cell}-mark-badge`} tone={mark.status === 'ok' ? 'success' : 'warning'}>
                      {t(`labs.feedback.${mark.status}`)}
                    </Badge>
                  </span>
                )}
              </AnswerTile>
            ) : typing ? (
              <AnswerTile testId={`${cell}-typing`} tone="typing">
                {t('lpage.grid.typing')}
              </AnswerTile>
            ) : (
              <AnswerTile testId={`${cell}-none`} tone="none">
                <span data-testid={`${cell}-none-dash`} aria-hidden="true">
                  —
                </span>
                <span data-testid={`${cell}-none-label`} className="sr-only">
                  {t('labs.gridNoAnswer')}
                </span>
              </AnswerTile>
            )}
          </td>
        )
      })}
      {graded && (
        <td data-testid={`lab-grid-grade-${row.member_id}`} className="px-1 py-1">
          {grade && <GradeCell memberId={row.member_id} name={row.name} grade={grade} />}
        </td>
      )}
      <td data-testid={`${id}-actions`} className="px-4.5 py-1.5 text-end">
        {reopenable &&
          (onExtend ? (
            <button
              type="button"
              data-testid={`${id}-extension`}
              aria-label={t(row.former ? 'labs.extension.removeLabel' : 'labs.extension.label', { name: row.name }) + (until ? ` · ${until}` : '')}
              className={cn(
                'inline-flex min-h-8 items-center gap-1.5 rounded-sm px-1.5 text-body-sm font-medium whitespace-nowrap hover:underline pointer-coarse:min-h-11',
                running ? 'text-success-fg' : 'text-accent',
              )}
              onClick={() => onExtend(row.member_id)}
            >
              <Icon testId={`${id}-extension-icon`} name="rotateCcw" size={14} />
              {until ?? t('labs.extension.grant')}
            </button>
          ) : (
            until && (
              <span data-testid={`${id}-extension-text`} className={cn('text-body-sm whitespace-nowrap', running ? 'text-success-fg' : 'text-fg-muted')}>
                {until}
              </span>
            )
          ))}
      </td>
    </tr>
  )
}, sameRow)


/**
 * A student's grade of a graded lab (M4-T07), over 20, typed as in the
 * gradebook: Enter saves and goes down (Shift+Enter up), the up and down
 * arrows save and move, Escape gives up, leaving the field saves. An entry
 * that is not a grade, or that the server refused, stays, marked (not sent
 * again until changed). One save at a time per field; what is typed during
 * it is kept. An overridden grade is shown, not typed in (the gradebook
 * changes it).
 */
function GradeCell({ memberId, name, grade }: { memberId: string; name: string; grade: GradeProps }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `lab-grid-grade-${memberId}`
  const cell = grade.student && grade.index >= 0 ? grade.student.cells[grade.index] : undefined
  const stored = cell?.points ?? null
  const shown = stored === null ? '' : fmt.number(stored, { maximumFractionDigits: 2 })
  // The typed text while the field is in use; null: the stored grade.
  const [draft, setDraft] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  // The text the server refused (marked, not sent again until changed).
  const [refused, setRefused] = useState<string | null>(null)
  // A save in flight: a blur right after Enter does not send it twice.
  const inFlight = useRef(false)
  const text = draft ?? shown
  const value = entryOf(text, 20)
  const invalid = draft !== null && (value === undefined || draft === refused)
  if (!cell) {
    // Loading, or not in the gradebook's list (a membership changed, a failed read: said below the grid).
    return grade.loaded ? (
      <span data-testid={`${id}-none`} className="block px-2 py-1 text-fg-muted" aria-hidden="true">
        —
      </span>
    ) : (
      <span data-testid={`${id}-loading`} className="block px-2 py-1 text-fg-muted" aria-hidden="true">
        …
      </span>
    )
  }
  if (cell.overridden || grade.onSave === null) {
    const label = cell.status === 'excused' ? t('labs.grade.excused') : cell.status === 'missing' ? t('labs.grade.missing') : shown
    return (
      <span data-testid={`${id}-text`} title={cell.overridden ? t('labs.grade.overridden') : undefined} className="block px-2 py-1 tabular-nums">
        {label}
        {cell.overridden && (
          <span data-testid={`${id}-overridden`} className="ms-1 text-warning-fg" aria-label={t('labs.grade.overridden')}>
            •
          </span>
        )}
      </span>
    )
  }
  const save = grade.onSave
  const commit = async () => {
    if (draft === null || inFlight.current || draft === refused || value === undefined) return
    if (value === stored) {
      setDraft(null)
      return
    }
    const sent = draft
    inFlight.current = true
    setSaving(true)
    const ok = await save(memberId, value)
    inFlight.current = false
    setSaving(false)
    // Saved: the stored grade shows, unless something else was typed meanwhile.
    if (ok) setDraft((cur) => (cur === sent ? null : cur))
    else setRefused(sent)
  }
  // The next field gets the focus (this one's blur saves); at the end, saved here.
  const move = (from: HTMLInputElement, by: 1 | -1) => {
    const all = Array.from(from.closest('tbody')?.querySelectorAll<HTMLInputElement>('input[data-grade-input]') ?? [])
    const next = all[all.indexOf(from) + by]
    if (next) next.focus()
    else void commit()
  }
  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    const target = e.currentTarget
    const by = e.key === 'Enter' ? (e.shiftKey ? -1 : 1) : e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (by !== 0) {
      e.preventDefault()
      // A wrong or refused entry keeps the focus.
      if (invalid) return
      move(target, by)
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      setDraft(null)
    }
  }
  return (
    <input
      data-testid={id + '-input'}
      data-grade-input=""
      type="text"
      inputMode="decimal"
      dir="ltr"
      autoComplete="off"
      aria-label={t('labs.grade.cellLabel', { name })}
      aria-invalid={invalid || undefined}
      placeholder={cell.status === 'missing' ? t('labs.grade.missing') : undefined}
      title={draft !== null && draft === refused ? t('labs.grade.refused') : invalid ? t('labs.grade.invalid') : undefined}
      value={text}
      onChange={(e) => setDraft(e.target.value)}
      onKeyDown={onKeyDown}
      onBlur={() => void commit()}
      className={cn(
        'min-h-8 w-16 rounded-md border border-border-strong bg-surface px-2 text-end text-sm tabular-nums max-sm:text-base',
        invalid && 'border-danger ring-1 ring-danger',
        saving && 'opacity-60',
        cell.status === 'missing' && draft === null && 'placeholder:text-danger-fg',
      )}
    />
  )
}

/**
 * Reopens the lab for one student until a date (M4-T06): the org's wall
 * clock, like the lab's dates. Only that student answers until then, the
 * lab closed or not; a live lab's presence rule is lifted for them.
 */
function ExtensionDialog(props: { classId: string; lab: Lab; row: GridRowData; now: number; onClose: () => void }) {
  return <WithTimeZone testId="lab-extension">{(tz) => <ExtensionForm {...props} tz={tz} />}</WithTimeZone>
}

function ExtensionForm({ classId, lab, row, now, onClose, tz }: { classId: string; lab: Lab; row: GridRowData; now: number; onClose: () => void; tz: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [until, setUntil] = useState(() => wallClock(row.extension && stillRunning(row.extension, now) ? row.extension : new Date(now + 24 * 3600_000), tz))
  const save = useMutation({
    mutationFn: (v: string | null) => setExtension(qc, classId, lab.id, row.member_id, v),
    onSuccess: onClose,
  })
  const id = 'lab-extension'
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (until !== '' && !row.former && !save.isPending) save.mutate(until)
  }
  return (
    <Modal
      testId={id}
      open
      onClose={onClose}
      busy={save.isPending}
      title={t(row.former ? 'labs.extension.removeLabel' : 'labs.extension.title', { name: row.name })}
      closeLabel={t('common.close')}
      footer={
        <>
          {row.extension && (
            <Button testId={`${id}-remove`} variant="ghost" loading={save.isPending && save.variables === null} disabled={save.isPending} onClick={() => save.mutate(null)}>
              {t('labs.extension.remove')}
            </Button>
          )}
          <Button testId={`${id}-cancel`} variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {!row.former && (
            <Button testId={`${id}-submit`} type="submit" form={`${id}-form`} disabled={until === '' || save.isPending} loading={save.isPending && save.variables !== null}>
              {t('labs.extension.save')}
            </Button>
          )}
        </>
      }
    >
      <form id={`${id}-form`} data-testid={`${id}-form`} noValidate onSubmit={submit} className="flex flex-col gap-3">
        <p data-testid={`${id}-hint`} className="text-sm text-fg-muted">
          {t(row.former ? 'labs.extension.hintFormer' : lab.kind === 'live' ? 'labs.extension.hintLive' : 'labs.extension.hint')}
        </p>
        {/* A student no longer listed is not reopened again: removal only. */}
        {!row.former && (
          <Input testId={`${id}-until`} type="datetime-local" label={t('labs.extension.field', { zone: tz })} hint={t('labs.extension.fieldHint')} value={until} onChange={(e) => setUntil(e.target.value)} />
        )}
        {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, LAB_ERRORS))} />}
      </form>
    </Modal>
  )
}

function AnswerDetail({ classId, labId, id, readOnly }: { classId: string; labId: string; id: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const one = useQuery(labSubmissionQuery(classId, labId, id))
  if (one.isPending) return <SkeletonText testId={`lab-answer-${id}-loading`} lines={2} />
  if (one.isError) return <FormError testId={`lab-answer-${id}-error`} message={t(errorMessageKey(one.error, LAB_ERRORS))} />
  return (
    <>
      <FeedbackForm key={one.data.id} classId={classId} labId={labId} answer={one.data} readOnly={readOnly} />
      <ol data-testid={`lab-answer-${id}-revisions`} className="mt-2 flex flex-col gap-2">
        {one.data.revisions.map((r, i) => (
          <li key={r.rev} data-testid={`lab-answer-${id}-rev-${r.rev}`} className={cn('rounded-lg p-3', i === 0 ? 'bg-surface-muted' : 'border border-border')}>
            <p data-testid={`lab-answer-${id}-rev-${r.rev}-meta`} className="mb-1 text-xs text-fg-muted">
              {t('labs.answerRev', { rev: r.rev })} · {fmt.dateTime(r.created_at, 'short')}
              {i === 0 ? ` · ${t('labs.answerLatest')}` : ''}
            </p>
            {r.text_md !== '' && (
              <p data-testid={`lab-answer-${id}-rev-${r.rev}-text`} dir="auto" className="whitespace-pre-wrap text-sm">
                {r.text_md}
              </p>
            )}
            {r.files.map((f) => (
              <div key={f.id} data-testid={`lab-answer-${id}-rev-${r.rev}-file-${f.id}`}>
                <FileLink testId={`lab-answer-${id}-rev-${r.rev}-file-${f.id}-link`} file={f} />
              </div>
            ))}
          </li>
        ))}
      </ol>
    </>
  )
}

const FEEDBACK_ERRORS: Partial<Record<string, MessageKey>> = {
  ...LAB_ERRORS,
  invalid_comment: 'labs.feedback.errorComment',
  invalid_comment_chars: 'labs.feedback.errorChars',
  submission_changed: 'labs.feedback.errorChanged',
}

/**
 * Quick feedback on an answer (M4-T05): OK or à refaire, with an optional
 * comment, given on the version shown (the latest). A newer version from
 * the student clears the mark; the professor marks it again. Removing is
 * offered for a mark that still holds only.
 */
function FeedbackForm({ classId, labId, answer, readOnly }: { classId: string; labId: string; answer: LabSubmission; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const fb = answer.feedback ?? null
  const active = fb && !fb.cleared ? fb : null
  const [comment, setComment] = useState(active?.comment ?? '')
  // The draft and an error outlive a refetch of the answer (a 409 reads it
  // again): the form is keyed on the answer, the comment reset after a save.
  const save = useMutation({
    mutationFn: (status: LabFeedbackStatus | null) => setFeedback(qc, classId, labId, answer.id, status ? { status, comment, rev: answer.rev } : null),
    onSuccess: (stored) => setComment(stored?.comment ?? ''),
  })
  const id = `lab-answer-${answer.id}-feedback`
  const status = active
    ? t(`labs.feedback.${active.status}`)
    : fb
      ? t('labs.feedback.cleared', { rev: fb.rev })
      : t('labs.feedback.none')
  return (
    <div data-testid={id} className="mt-2 flex flex-col gap-2 rounded-lg border border-border p-3">
      <p data-testid={`${id}-status`} role="status" className="text-sm">
        <span data-testid={`${id}-label`} className="font-medium">
          {t('labs.feedback.title')}
        </span>{' '}
        {active ? (
          <Badge testId={`${id}-badge`} tone={active.status === 'ok' ? 'success' : 'warning'}>
            {status}
          </Badge>
        ) : (
          <span data-testid={`${id}-badge-none`} className="text-fg-muted">
            {status}
          </span>
        )}
      </p>
      {readOnly ? (
        active?.comment && (
          <p data-testid={`${id}-comment-text`} dir="auto" className="whitespace-pre-wrap text-sm">
            {active.comment}
          </p>
        )
      ) : (
        <>
          <Textarea
            testId={`${id}-comment`}
            label={t('labs.feedback.comment')}
            dir="auto"
            rows={2}
            maxLength={FEEDBACK_COMMENT_MAX}
            value={comment}
            onChange={(e) => setComment(e.target.value)}
          />
          {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, FEEDBACK_ERRORS))} />}
          <div data-testid={`${id}-actions`} className="flex flex-wrap items-center gap-2">
            <Button testId={`${id}-ok`} size="sm" variant="secondary" loading={save.isPending && save.variables === 'ok'} disabled={save.isPending} onClick={() => save.mutate('ok')}>
              {t('labs.feedback.ok')}
            </Button>
            <Button testId={`${id}-redo`} size="sm" variant="secondary" loading={save.isPending && save.variables === 'redo'} disabled={save.isPending} onClick={() => save.mutate('redo')}>
              {t('labs.feedback.redo')}
            </Button>
            {/* Only a mark the student still sees: a cleared one is already gone for them. */}
            {active && (
              <Button testId={`${id}-remove`} size="sm" variant="ghost" loading={save.isPending && save.variables === null} disabled={save.isPending} onClick={() => save.mutate(null)}>
                {t('labs.feedback.remove')}
              </Button>
            )}
          </div>
        </>
      )}
    </div>
  )
}
