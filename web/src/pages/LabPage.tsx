// A lab's editor (M4-T01a): its title and instructions (Markdown), its
// session (a live lab, while a draft) or its dates (a normal lab, the org's
// time zone), its state (open, close, delete a draft) and its exercises
// (Markdown; added, changed and reordered; deleted while a draft). A closed
// lab is read only. Students' answers come with M4-T02.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { currentSessionsQuery, wallClock } from '../workspace/attendance-api'
import { classQuery } from '../workspace/classes-api'
import {
  addExercise,
  deleteExercise,
  deleteLab,
  LAB_BODY_MAX,
  LAB_ERRORS,
  LAB_EXERCISES_MAX,
  LAB_STATE_TONE,
  LAB_TITLE_MAX,
  labQuery,
  orderExercises,
  saveExercise,
  saveLab,
  sessionLabel,
  setLabState,
  type Lab,
  type LabExercise,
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
        <Exercises classId={classId} lab={lab} editable={editable} />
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

function Settings({ classId, lab, editable }: { classId: string; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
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
  const open = (sessions.data ?? []).filter((s) => s.status !== 'closed' && s.id !== lab.session_id)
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
          <Input testId="lab-opens" type="datetime-local" label={t('labs.opensAt')} hint={t('labs.datesHint')} value={form.opens} disabled={!editable} onChange={(e) => set({ opens: e.target.value })} />
          <Input testId="lab-closes" type="datetime-local" label={t('labs.closesAt')} value={form.closes} disabled={!editable} onChange={(e) => set({ closes: e.target.value })} />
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

function Exercises({ classId, lab, editable }: { classId: string; lab: Lab; editable: boolean }) {
  const { t } = useI18n()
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
                {!editable && e.body_md !== '' && (
                  <div data-testid={`lab-exercise-${e.id}-body`} className="basis-full">
                    <Suspense fallback={<SkeletonText testId={`lab-exercise-${e.id}-body-loading`} lines={2} />}>
                      <Markdown testId={`lab-exercise-${e.id}-body-view`} source={e.body_md} />
                    </Suspense>
                  </div>
                )}
                {editable && (
                  <div data-testid={`lab-exercise-${e.id}-actions`} className="flex items-center gap-1">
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
      {(move.isError || remove.isError) && <FormError testId="lab-exercises-error" message={t(errorMessageKey(move.error ?? remove.error, LAB_ERRORS))} />}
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
