// A lab's editor (M4-T01a): its title and instructions (Markdown), its
// session (a live lab, while a draft) or its dates (a normal lab, the org's
// time zone), its state (open, close, delete a draft) and its exercises
// (Markdown; added, changed and reordered; deleted while a draft). A closed
// lab is read only. A live lab's exercises are released one by one (M4-T03).
// Once open, the students' answers fill a live grid (M4-T04); an answer
// takes quick feedback, OK or à refaire with a comment (M4-T05). A lab may
// be graded /20 in a category (M4-T07): its gradebook column, typed in the
// grid's grade column or in the gradebook.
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
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { SkeletonText } from '../ui/Skeleton'
import { cn } from '../ui/cn'
import { currentSessionsQuery, wallClock } from '../workspace/attendance-api'
import { classQuery } from '../workspace/classes-api'
import { entryOf, GRADEBOOK_ERRORS, gradebookKey, gradebookQuery, setGrade, type BookStudent } from '../workspace/gradebook-api'
import { gradingQuery } from '../workspace/grading-api'
import { gridRows, leaveGrid, sameGridRow, watchGrid, type GridRowData } from '../workspace/lab-grid-api'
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
  type LabExercise,
  type LabFile,
} from '../workspace/labs-api'
import { ProfessorShell } from '../workspace/ProfessorShell'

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
        {t('labs.back')}
      </BackLink>
      {lab.isPending || cls.isPending ? (
        <SkeletonText testId="lab-loading" lines={6} />
      ) : lab.isError || cls.isError ? (
        isApiError(lab.error) && lab.error.status === 404 ? (
          <EmptyState testId="lab-missing" icon="inbox" title={t('labs.missing')} />
        ) : (
          <FormError testId="lab-error" message={t(errorMessageKey(lab.error ?? cls.error, LAB_ERRORS))} />
        )
      ) : (
        <Editor key={lab.data.id} classId={classId} lab={lab.data} readOnly={cls.data.archived_at !== null} />
      )}
    </ProfessorShell>
  )
}

function Editor({ classId, lab, readOnly }: { classId: string; lab: Lab; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { orgId } = route.useParams()
  const [deleting, setDeleting] = useState(false)
  const act = useMutation({ mutationFn: (to: 'open' | 'close') => setLabState(qc, classId, lab.id, to) })
  const remove = useMutation({
    mutationFn: () => deleteLab(qc, classId, lab.id),
    onSuccess: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'labs' } }),
  })
  const editable = !readOnly && lab.state !== 'closed'
  const description =
    lab.kind === 'live'
      ? t('labs.liveOn', { date: lab.session_at ? fmt.dateTime(lab.session_at, 'short') : '' })
      : lab.closes_at
        ? t('labs.dueOn', { date: fmt.dateTime(lab.closes_at, 'short') })
        : t('labs.kind.normal')
  return (
    <>
      <PageHeader
        testId="lab-header"
        title={lab.title}
        description={description}
        actions={
          <div data-testid="lab-actions" className="flex flex-wrap items-center gap-2">
            <Badge testId="lab-kind" tone={lab.kind === 'live' ? 'brand' : 'neutral'}>
              {t(`labs.kind.${lab.kind}`)}
            </Badge>
            <Badge testId="lab-state" tone={LAB_STATE_TONE[lab.state]}>
              {t(`labs.state.${lab.state}`)}
            </Badge>
            {!readOnly && lab.state === 'draft' && (
              <Button testId="lab-open" loading={act.isPending} onClick={() => act.mutate('open')}>
                {t('labs.open')}
              </Button>
            )}
            {!readOnly && lab.state === 'open' && (
              <Button testId="lab-close" variant="danger" loading={act.isPending} onClick={() => act.mutate('close')}>
                {t('labs.close')}
              </Button>
            )}
            {!readOnly && lab.state === 'draft' && (
              <Button testId="lab-delete" variant="ghost" size="icon" aria-label={t('labs.delete')} onClick={() => setDeleting(true)}>
                <Icon testId="lab-delete-icon" name="trash" className="size-4" />
              </Button>
            )}
          </div>
        }
      />
      {act.isError && <FormError testId="lab-action-error" message={t(errorMessageKey(act.error, LAB_ERRORS))} />}
      {lab.state === 'closed' && (
        <p data-testid="lab-locked" className="mb-4 text-sm text-fg-muted">
          {t('labs.lockedClosed')}
        </p>
      )}
      <div data-testid="lab-sections" className="flex flex-col gap-6">
        <Settings classId={classId} lab={lab} editable={editable} />
        <GradeSettings classId={classId} lab={lab} readOnly={readOnly} />
        <Materials classId={classId} lab={lab} editable={editable} />
        <Exercises classId={classId} lab={lab} editable={editable} />
        {lab.state !== 'draft' && <Answers classId={classId} lab={lab} readOnly={readOnly} />}
      </div>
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

function Settings(props: { classId: string; lab: Lab; editable: boolean }) {
  // The dates are the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="lab-settings">{(tz) => <SettingsForm {...props} tz={tz} />}</WithTimeZone>
}

function SettingsForm({ classId, lab, editable, tz }: { classId: string; lab: Lab; editable: boolean; tz: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const initial = {
    title: lab.title,
    body: lab.body_md,
    session: lab.session_id ?? '',
    opens: lab.opens_at ? wallClock(lab.opens_at, tz) : '',
    closes: lab.closes_at ? wallClock(lab.closes_at, tz) : '',
  }
  const [form, setForm] = useState(initial)
  const set = (patch: Partial<typeof form>) => setForm((f) => ({ ...f, ...patch }))
  // The server trims the title: a trailing space is no change.
  const dirty = JSON.stringify({ ...form, title: form.title.trim() }) !== JSON.stringify(initial)
  // A live lab's session changes while it is a draft: the class's planned or open sessions.
  const sessions = useQuery({ ...currentSessionsQuery(classId), enabled: editable && lab.kind === 'live' && lab.state === 'draft' })
  // The lab's own session stays listed (it may be closed by now: not offered to others).
  const open = (sessions.data ?? []).filter((s) => (s.status === 'planned' || s.status === 'open') && s.id !== lab.session_id)
  const save = useMutation({
    mutationFn: () =>
      saveLab(qc, classId, lab.id, {
        title: form.title.trim(),
        body_md: form.body,
        session_id: lab.kind === 'live' ? form.session || null : null,
        opens_at: lab.kind === 'normal' ? form.opens : '',
        closes_at: lab.kind === 'normal' ? form.closes : '',
      }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && form.title.trim() && !save.isPending) save.mutate()
  }
  return (
    <form data-testid="lab-settings" noValidate onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="lab-settings-title" className="text-base font-semibold">
        {t('labs.settings')}
      </h2>
      <Input testId="lab-title" label={t('labs.title')} dir="auto" value={form.title} maxLength={LAB_TITLE_MAX} disabled={!editable} onChange={(e) => set({ title: e.target.value })} />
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
              ...open.map((s) => ({ value: s.id, label: sessionLabel(s, fmt, t('attendance.wholeClass')) })),
            ]}
            onChange={(e) => set({ session: e.target.value })}
          />
        ) : (
          <p data-testid="lab-session-fixed" className="text-sm text-fg-muted">
            {t('labs.liveOn', { date: lab.session_at ? fmt.dateTime(lab.session_at, 'short') : '' })}
          </p>
        )
      ) : (
        <div data-testid="lab-dates" className="flex flex-wrap gap-4">
          <Input testId="lab-opens" type="datetime-local" label={t('labs.opensAt', { zone: tz })} hint={t('labs.datesHint')} value={form.opens} disabled={!editable} onChange={(e) => set({ opens: e.target.value })} />
          <Input testId="lab-closes" type="datetime-local" label={t('labs.closesAt', { zone: tz })} value={form.closes} disabled={!editable} onChange={(e) => set({ closes: e.target.value })} />
        </div>
      )}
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
      {save.isError && <FormError testId="lab-save-error" message={t(errorMessageKey(save.error, LAB_ERRORS))} />}
      {editable && (
        <div data-testid="lab-settings-actions" className="flex justify-end gap-2">
          <Button testId="lab-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setForm(initial)}>
            {t('common.cancel')}
          </Button>
          <Button testId="lab-save" type="submit" disabled={!dirty || !form.title.trim()} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      )}
    </form>
  )
}

// The lab's grade (M4-T07): "Noter ce TP sur 20" in a category of the
// class. Turned on, the gradebook gets one manual column over 20 for the
// lab, a draft until published there; turned off, the column goes, only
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
function Answers({ classId, lab, readOnly }: { classId: string; lab: Lab; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const socket = useSocket()
  const { status } = useSocketState()
  const grid = useQuery(labSubmissionsQuery(classId, lab.id))
  const [open, setOpen] = useState<string | null>(null)
  // Online (again): attach to the channel, then read the grid again.
  useEffect(() => {
    if (status !== 'online') return
    watchGrid(socket, qc, lab.id).catch(() => undefined)
  }, [status, socket, qc, lab.id])
  useEffect(() => () => leaveGrid(socket), [socket, lab.id])
  const exercises = lab.exercises_list
  const rows = useMemo(() => (grid.data ? gridRows(grid.data, exercises) : []), [grid.data, exercises])
  const toggle = useCallback((id: string) => setOpen((cur) => (cur === id ? null : id)), [])
  // The student whose reopen (M4-T06) is being set, in the dialog.
  const [extending, setExtending] = useState<string | null>(null)
  const extend = useCallback((memberId: string) => setExtending(memberId), [])
  const extendRow = extending ? rows.find((r) => r.member_id === extending) : undefined
  // Re-rendered when a running reopen ends, so its row says so on time.
  const now = useNow(useMemo(() => rows.map((r) => r.extension), [rows]))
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
  return (
    <section data-testid="lab-answers" aria-labelledby="lab-answers-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 id="lab-answers-title" data-testid="lab-answers-title" className="text-base font-semibold">
        {t('labs.answers')}
      </h2>
      {grid.isPending ? (
        <SkeletonText testId="lab-answers-loading" lines={3} />
      ) : grid.isError ? (
        <FormError testId="lab-answers-error" message={t(errorMessageKey(grid.error, LAB_ERRORS))} />
      ) : rows.length === 0 ? (
        <p data-testid="lab-answers-empty" className="text-sm text-fg-muted">
          {t('labs.gridEmpty')}
        </p>
      ) : (
        <>
          <p data-testid="lab-grid-hint" className="text-sm text-fg-muted">
            {t('labs.gridHint')}
          </p>
          <div data-testid="lab-grid" className="max-h-[70vh] overflow-auto rounded-lg border border-border">
            <table data-testid="lab-grid-table" className="w-full border-collapse text-sm">
              <thead data-testid="lab-grid-head" className="sticky top-0 z-10 bg-surface-muted">
                <tr data-testid="lab-grid-head-row">
                  <th data-testid="lab-grid-head-student" scope="col" className="sticky start-0 bg-surface-muted px-3 py-2 text-start font-medium">
                    {t('labs.gridStudent')}
                  </th>
                  {exercises.map((e, i) => (
                    <th key={e.id} data-testid={`lab-grid-col-${e.id}`} scope="col" className="px-3 py-2 text-start font-medium whitespace-nowrap">
                      <span data-testid={`lab-grid-col-${e.id}-title`} title={e.title}>
                        {t('labs.exerciseNumber', { n: i + 1 })}
                      </span>
                      {live && e.released_at === null && (
                        <span data-testid={`lab-grid-col-${e.id}-unreleased`} className="ms-2">
                          <Badge testId={`lab-grid-col-${e.id}-unreleased-badge`} tone="neutral">
                            {t('labs.notReleased')}
                          </Badge>
                        </span>
                      )}
                    </th>
                  ))}
                  {columnId && (
                    <th data-testid="lab-grid-col-grade" scope="col" className="px-3 py-2 text-start font-medium whitespace-nowrap">
                      {t('labs.grade.column')}
                    </th>
                  )}
                </tr>
              </thead>
              <tbody data-testid="lab-grid-body" className="divide-y divide-border">
                {rows.map((row) => (
                  <GridRow
                    key={row.member_id}
                    row={row}
                    exercises={exercises}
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
          {columnId !== null && (
            <p data-testid="lab-grid-grade-hint" className="text-sm text-fg-muted">
              {t('labs.grade.gridHint')}
            </p>
          )}
          {gradeError !== null && <FormError testId="lab-grid-grade-error" message={t(errorMessageKey(gradeError, GRADEBOOK_ERRORS))} />}
          {columnId !== null && book.isError && <FormError testId="lab-grid-grades-load-error" message={t(errorMessageKey(book.error, GRADEBOOK_ERRORS))} />}
          {opened && (
            <div data-testid="lab-grid-detail" className="rounded-lg border border-border p-3">
              <div data-testid="lab-grid-detail-head" className="flex items-center gap-2">
                <h3 data-testid="lab-grid-detail-title" dir="auto" className="min-w-0 flex-1 truncate text-sm font-semibold">
                  {opened.name} · {t('labs.exerciseNumber', { n: number(opened.exercise_id) })}
                </h3>
                <Button testId="lab-grid-detail-close" variant="ghost" size="sm" onClick={() => setOpen(null)}>
                  {t('common.close')}
                </Button>
              </div>
              <AnswerDetail classId={classId} labId={lab.id} id={opened.id} readOnly={readOnly} />
            </div>
          )}
        </>
      )}
      {extendRow && <ExtensionDialog key={extendRow.member_id} classId={classId} lab={lab} row={extendRow} now={now} onClose={() => setExtending(null)} />}
    </section>
  )
}

interface GridRowProps {
  row: GridRowData
  exercises: LabExercise[]
  /** The answer open below the grid when it is in this row. */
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
  a.exercises === b.exercises && a.open === b.open && a.onOpen === b.onOpen && a.onExtend === b.onExtend && a.now === b.now && a.graded === b.graded && sameGrade(a.grade, b.grade) && sameGridRow(a.row, b.row)

/** A reopen (M4-T06) still running at now. */
const stillRunning = (until: string | null, now: number) => until !== null && Date.parse(until) > now

const GridRow = memo(function GridRow({ row, exercises, open, onOpen, onExtend, now, grade, graded }: GridRowProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `lab-grid-row-${row.member_id}`
  const running = stillRunning(row.extension, now)
  const until = row.extension ? t(running ? 'labs.extension.until' : 'labs.extension.expired', { date: fmt.dateTime(row.extension, 'short') }) : null
  return (
    <tr data-testid={id}>
      <th data-testid={`${id}-name`} scope="row" className="sticky start-0 max-w-64 bg-surface px-3 py-2 text-start font-medium">
        <span data-testid={`${id}-name-text`} dir="auto" className="block truncate">
          {row.name}
        </span>
        {row.former && (
          <span data-testid={`${id}-former`} title={t('labs.gridFormerHint')}>
            <Badge testId={`${id}-former-badge`} tone="warning">
              {t('labs.gridFormer')}
            </Badge>
          </span>
        )}
        {/* A student no longer listed shows a reopen they still hold, to remove it. */}
        {(!row.former || row.extension !== null) &&
          (onExtend ? (
            <button
              type="button"
              data-testid={`${id}-extension`}
              aria-label={t(row.former ? 'labs.extension.removeLabel' : 'labs.extension.label', { name: row.name }) + (until ? ` · ${until}` : '')}
              className={cn('mt-0.5 block text-xs font-normal hover:underline', running ? 'text-success-fg' : 'text-accent')}
              onClick={() => onExtend(row.member_id)}
            >
              {until ?? t('labs.extension.grant')}
            </button>
          ) : (
            until && (
              <span data-testid={`${id}-extension-text`} className={cn('mt-0.5 block text-xs font-normal', running ? 'text-success-fg' : 'text-fg-muted')}>
                {until}
              </span>
            )
          ))}
      </th>
      {exercises.map((e, i) => {
        const s = row.cells[i]
        const cell = `lab-grid-cell-${row.member_id}-${e.id}`
        const mark = s ? activeMark(s) : null
        return (
          <td key={e.id} data-testid={cell} className="px-1 py-1">
            {s ? (
              <button
                type="button"
                data-testid={`${cell}-open`}
                aria-pressed={open === s.id}
                aria-label={
                  t('labs.gridCell', { name: row.name, n: i + 1, rev: s.rev, date: fmt.dateTime(s.updated_at, 'short') }) + (mark ? ` · ${t(`labs.feedback.${mark.status}`)}` : '')
                }
                className={cn('flex w-full flex-col items-start rounded-md px-2 py-1 text-start hover:bg-surface-muted', open === s.id && 'bg-surface-muted ring-1 ring-accent')}
                onClick={() => onOpen(s.id)}
              >
                <span data-testid={`${cell}-rev`} className="text-xs font-medium text-success-fg">
                  {t('labs.answerRev', { rev: s.rev })}
                </span>
                <span data-testid={`${cell}-at`} className="text-xs tabular-nums text-fg-muted">
                  {fmt.dateTime(s.updated_at, 'short')}
                </span>
                {mark && (
                  <span data-testid={`${cell}-mark`} className="mt-0.5">
                    <Badge testId={`${cell}-mark-badge`} tone={mark.status === 'ok' ? 'success' : 'warning'}>
                      {t(`labs.feedback.${mark.status}`)}
                    </Badge>
                  </span>
                )}
              </button>
            ) : (
              <span data-testid={`${cell}-none`} className="block px-2 py-1 text-fg-muted">
                <span data-testid={`${cell}-none-dash`} aria-hidden="true">
                  —
                </span>
                <span data-testid={`${cell}-none-label`} className="sr-only">
                  {t('labs.gridNoAnswer')}
                </span>
              </span>
            )}
          </td>
        )
      })}
      {graded && (
        <td data-testid={`lab-grid-grade-${row.member_id}`} className="px-1 py-1">
          {grade && <GradeCell memberId={row.member_id} name={row.name} grade={grade} />}
        </td>
      )}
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
