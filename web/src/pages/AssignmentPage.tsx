// An assignment's editor (M5-T02a): its title, points, category, opening
// and due dates (its gradebook column's), its instructions in Markdown;
// "Ouvrir", the deletion of a draft nobody submitted to; its rubric
// (M5-T03b) and whether students see its detail with their grade
// ("Montrer la grille", M5-T05); then the class's students with their submission, each opening
// its revisions and files.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { useNow } from '../ui/useNow'
import { cn } from '../ui/cn'
import {
  ASSIGNMENT_BODY_MAX,
  ASSIGNMENT_ERRORS,
  ASSIGNMENT_TITLE_MAX,
  assignmentKey,
  assignmentQuery,
  deleteAssignment,
  openAssignment,
  setAssignmentExtension,
  setShowRubric,
  submissionQuery,
  submissionsQuery,
  updateAssignment,
  type Assignment,
  type SubmissionRow,
} from '../workspace/assignments-api'
import { wallClock } from '../workspace/attendance-api'
import { classQuery } from '../workspace/classes-api'
import { entryOf, GRADEBOOK_ERRORS, gradebookQuery, setGrade, type BookCell } from '../workspace/gradebook-api'
import { gradingQuery } from '../workspace/grading-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { numberOf } from '../workspace/questions-api'
import { setAssignmentRubric } from '../workspace/rubrics-api'
import { RubricAttach } from './RubricAttach'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/assignments/$assignmentId')

export function AssignmentPage() {
  const { t } = useI18n()
  const { orgId, classId, assignmentId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const a = useQuery(assignmentQuery(classId, assignmentId))
  const qc = useQueryClient()
  const readOnly = cls.data ? cls.data.archived_at !== null : true
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="assignment-back" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'assignments' }}>
        {t('assignments.back')}
      </BackLink>
      {a.isPending ? (
        <SkeletonText testId="assignment-loading" lines={6} />
      ) : a.isError ? (
        isApiError(a.error) && a.error.status === 404 ? (
          <EmptyState testId="assignment-missing" icon="inbox" title={t('assignments.missing')} />
        ) : (
          <FormError testId="assignment-error" message={t(errorMessageKey(a.error))} />
        )
      ) : (
        <>
          <PageHeader
            testId="assignment-header"
            title={a.data.title}
            actions={
              <Badge testId="assignment-state" tone={a.data.state === 'open' ? 'success' : 'neutral'}>
                {t(`assignments.state.${a.data.state}`)}
              </Badge>
            }
          />
          {/* Keyed on the assignment: opening it or a refetch keeps unsaved edits. */}
          <Editor key={a.data.id} orgId={orgId} classId={classId} a={a.data} readOnly={readOnly} />
          <RubricAttach
            testId="assignment-rubric"
            orgId={orgId}
            item="assignment"
            rubric={a.data.rubric}
            graded={a.data.graded}
            itemPoints={a.data.max_points}
            readOnly={readOnly}
            onSet={(id) => setAssignmentRubric(qc, classId, assignmentId, id)}
            onStale={() => void qc.invalidateQueries({ queryKey: assignmentKey(classId, assignmentId), exact: true })}
          >
            {(a.data.rubric !== null || a.data.show_rubric) && <ShowRubric classId={classId} a={a.data} readOnly={readOnly} />}
          </RubricAttach>
          <Submissions orgId={orgId} classId={classId} a={a.data} readOnly={readOnly} />
        </>
      )}
    </ProfessorShell>
  )
}

/** "Montrer la grille" (M5-T05): saved when ticked or unticked. */
function ShowRubric({ classId, a, readOnly }: { classId: string; a: Assignment; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const set = useMutation({ mutationFn: (show: boolean) => setShowRubric(qc, classId, a.id, show) })
  return (
    <div data-testid="assignment-show-rubric-box" className="flex flex-col gap-2 border-t border-border pt-3">
      <Checkbox
        testId="assignment-show-rubric"
        label={t('assignments.showRubric')}
        hint={t('assignments.showRubricHint')}
        checked={set.isPending ? set.variables : a.show_rubric}
        disabled={readOnly || set.isPending}
        onChange={(e) => set.mutate(e.currentTarget.checked)}
      />
      {set.isError && <FormError testId="assignment-show-rubric-error" message={t(errorMessageKey(set.error, ASSIGNMENT_ERRORS))} />}
    </div>
  )
}

function Editor(props: { orgId: string; classId: string; a: Assignment; readOnly: boolean }) {
  // The dates are the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="assignment-editor">{(tz) => <EditorForm {...props} tz={tz} />}</WithTimeZone>
}

function EditorForm({ orgId, classId, a, readOnly, tz }: { orgId: string; classId: string; a: Assignment; readOnly: boolean; tz: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const navigate = useNavigate()
  const grading = useQuery(gradingQuery(classId))
  const [form, setForm] = useState({
    title: a.title,
    points: fmt.number(a.max_points, { maximumFractionDigits: 2, useGrouping: false }),
    category: a.category_id ?? '',
    opens: a.opens_at ? wallClock(a.opens_at, tz) : '',
    closes: a.closes_at ? wallClock(a.closes_at, tz) : '',
    body: a.body_md,
  })
  const set = (patch: Partial<typeof form>) => setForm((f) => ({ ...f, ...patch }))
  const input = () => ({ title: form.title, max_points: numberOf(form.points) ?? 0, category_id: form.category || null, opens_at: form.opens, closes_at: form.closes, body_md: form.body })
  const save = useMutation({ mutationFn: () => updateAssignment(qc, classId, a.id, input()), onSuccess: () => toast.push({ kind: 'success', message: t('assignments.saved') }) })
  const open = useMutation({ mutationFn: () => openAssignment(qc, classId, a.id), onSuccess: () => toast.push({ kind: 'success', message: t('assignments.opened') }) })
  const remove = useMutation({
    mutationFn: () => deleteAssignment(qc, classId, a.id),
    onSuccess: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'assignments' } }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!save.isPending) save.mutate()
  }
  const error = save.error ?? open.error ?? remove.error
  return (
    <form data-testid="assignment-form" noValidate onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <Input testId="assignment-title" label={t('assignments.title')} dir="auto" value={form.title} maxLength={ASSIGNMENT_TITLE_MAX} disabled={readOnly} onChange={(e) => set({ title: e.target.value })} />
      <div data-testid="assignment-fields" className="grid gap-4 sm:grid-cols-2">
        <Input testId="assignment-points" label={t('assignments.points')} inputMode="decimal" dir="ltr" value={form.points} maxLength={7} disabled={readOnly} onChange={(e) => set({ points: e.target.value })} />
        <Select
          testId="assignment-category"
          label={t('assignments.category')}
          value={form.category}
          disabled={readOnly}
          options={[...(grading.data?.categories ?? []).map((c) => ({ value: c.id, label: c.name })), { value: '', label: t('labs.grade.noCategory') }]}
          onChange={(e) => set({ category: e.target.value })}
        />
        <Input testId="assignment-opens" type="datetime-local" label={t('assignments.opens', { zone: tz })} hint={t('assignments.opensHint')} value={form.opens} disabled={readOnly} onChange={(e) => set({ opens: e.target.value })} />
        <Input testId="assignment-closes" type="datetime-local" label={t('assignments.due', { zone: tz })} value={form.closes} disabled={readOnly} onChange={(e) => set({ closes: e.target.value })} />
      </div>
      {readOnly ? (
        a.body_md !== '' && (
          <Suspense fallback={<SkeletonText testId="assignment-body-view-loading" lines={4} />}>
            <Markdown testId="assignment-body-view" source={a.body_md} />
          </Suspense>
        )
      ) : (
        <Suspense fallback={<SkeletonText testId="assignment-body-loading" lines={8} />}>
          <MarkdownEditor testId="assignment-body" label={t('assignments.body')} value={form.body} maxLength={ASSIGNMENT_BODY_MAX} rows={10} onChange={(v) => set({ body: v })} />
        </Suspense>
      )}
      {error && <FormError testId="assignment-save-error" message={t(errorMessageKey(error, ASSIGNMENT_ERRORS))} />}
      {!readOnly && (
        <div data-testid="assignment-actions" className="flex flex-wrap gap-2">
          <Button testId="assignment-save" type="submit" loading={save.isPending}>
            {t('assignments.save')}
          </Button>
          {a.state === 'draft' && (
            <Button testId="assignment-open" variant="secondary" loading={open.isPending} onClick={() => open.mutate()}>
              {t('assignments.open')}
            </Button>
          )}
          {a.submissions === 0 && (
            <Button testId="assignment-delete" variant="ghost" loading={remove.isPending} onClick={() => remove.mutate()}>
              {t('assignments.delete')}
            </Button>
          )}
        </div>
      )}
    </form>
  )
}

function Submissions({ orgId, classId, a, readOnly }: { orgId: string; classId: string; a: Assignment; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(submissionsQuery(classId, a.id))
  // The grades are the gradebook's (M5-T02b): this column's cells, typed here.
  const book = useQuery(gradebookQuery(classId))
  const col = book.data ? book.data.columns.findIndex((c) => c.id === a.id) : -1
  const cellOf = (memberId: string) => (col < 0 ? undefined : book.data?.students.find((s) => s.member_id === memberId)?.cells[col])
  const [open, setOpen] = useState<string | null>(null)
  // The student whose extension (M5-T02c) is being set, in the dialog.
  const [extending, setExtending] = useState<string | null>(null)
  const extendRow = extending === null ? undefined : list.data?.find((s) => s.member_id === extending)
  // Re-rendered when a running extension ends, so its row says so on time.
  const now = useNow(useMemo(() => (list.data ?? []).map((s) => s.extension_until), [list.data]))
  return (
    <section data-testid="assignment-submissions" aria-labelledby="assignment-submissions-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="assignment-submissions-head" className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="assignment-submissions-title" data-testid="assignment-submissions-title" className="font-semibold">
          {t('assignments.submissions')}
        </h2>
        {/* The speed grader (M5-T04b): one student at a time, the rubric or points, the comment. */}
        {(list.data?.length ?? 0) > 0 && (
          <Link
            data-testid="assignment-grader"
            to="/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade"
            params={{ orgId, classId, assignmentId: a.id }}
            className="text-sm font-medium text-accent hover:underline"
          >
            {t('grader.open')}
          </Link>
        )}
      </div>
      {list.isPending ? (
        <SkeletonText testId="assignment-submissions-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="assignment-submissions-error" message={t(errorMessageKey(list.error))} />
      ) : list.data.length === 0 ? (
        <p data-testid="assignment-submissions-empty" className="text-sm text-fg-muted">
          {t('assignments.noStudents')}
        </p>
      ) : (
        <ul data-testid="assignment-submissions-list" className="flex flex-col divide-y divide-border">
          {list.data.map((s) => {
            const id = `assignment-sub-${s.member_id}`
            return (
              <li key={s.member_id} data-testid={id} className="flex flex-col gap-2 py-2">
                <div data-testid={`${id}-row`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                  <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 text-sm font-medium">
                    {s.name}
                  </span>
                  <GradeField key={s.member_id} id={id} classId={classId} a={a} memberId={s.member_id} name={s.name} cell={cellOf(s.member_id)} readOnly={readOnly} />
                  {s.submission_id ? (
                    <Button testId={`${id}-open`} variant="ghost" size="sm" aria-expanded={open === s.submission_id} onClick={() => setOpen(open === s.submission_id ? null : s.submission_id)}>
                      {t('assignments.submittedOn', { date: fmt.dateTime(s.submitted_at!, 'short'), rev: s.rev! })}
                    </Button>
                  ) : (
                    <span data-testid={`${id}-none`} className="text-sm text-fg-muted">
                      {t('assignments.notSubmitted')}
                    </span>
                  )}
                  {s.submission_id && (
                    <Link
                      data-testid={`${id}-grade-open`}
                      to="/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade"
                      params={{ orgId, classId, assignmentId: a.id }}
                      search={{ student: s.member_id }}
                      aria-label={t('grader.openOneLabel', { name: s.name })}
                      className="text-sm font-medium text-accent hover:underline"
                    >
                      {t('grader.openOne')}
                    </Link>
                  )}
                  <ExtensionControl id={id} row={s} now={now} closesAt={a.closes_at} onExtend={readOnly || a.state !== 'open' ? null : () => setExtending(s.member_id)} />
                </div>
                {s.submission_id && open === s.submission_id && <Revisions classId={classId} assignmentId={a.id} sid={s.submission_id} />}
              </li>
            )
          })}
        </ul>
      )}
      {extendRow && <ExtensionDialog key={extendRow.member_id} classId={classId} a={a} row={extendRow} now={now} onClose={() => setExtending(null)} />}
    </section>
  )
}

/** An extension (M5-T02c) that ends on or before the due date gives no extra time (the due date was moved past it). */
const inert = (until: string | null, closesAt: string | null) => until !== null && closesAt !== null && Date.parse(until) <= Date.parse(closesAt)

/** An extension (M5-T02c) still giving extra time at now: not ended, and after the due date. */
const stillRunning = (until: string | null, now: number, closesAt: string | null) => until !== null && Date.parse(until) > now && !inert(until, closesAt)

/** A student's extension in the list: the button that sets it (onExtend null: read only, shown when there is one). */
function ExtensionControl({ id, row, now, closesAt, onExtend }: { id: string; row: SubmissionRow; now: number; closesAt: string | null; onExtend: (() => void) | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const running = stillRunning(row.extension_until, now, closesAt)
  const key = running ? 'assignments.extension.until' : inert(row.extension_until, closesAt) ? 'assignments.extension.inert' : 'assignments.extension.expired'
  const until = row.extension_until ? t(key, { date: fmt.dateTime(row.extension_until, 'short') }) : null
  if (!onExtend) {
    return until ? (
      <span data-testid={`${id}-extension-text`} className={cn('text-xs', running ? 'text-success-fg' : 'text-fg-muted')}>
        {until}
      </span>
    ) : null
  }
  return (
    <button
      type="button"
      data-testid={`${id}-extension`}
      aria-label={t('assignments.extension.label', { name: row.name }) + (until ? ` · ${until}` : '')}
      className={cn('text-xs hover:underline', running ? 'text-success-fg' : 'text-accent')}
      onClick={onExtend}
    >
      {until ?? t('assignments.extension.grant')}
    </button>
  )
}

/**
 * Extends the assignment for one student until a date (M5-T02c): the org's
 * wall clock, after the due date. Only that student submits until then;
 * their empty cell of the gradebook waits.
 */
function ExtensionDialog(props: { classId: string; a: Assignment; row: SubmissionRow; now: number; onClose: () => void }) {
  return <WithTimeZone testId="assignment-extension">{(tz) => <ExtensionForm {...props} tz={tz} />}</WithTimeZone>
}

function ExtensionForm({ classId, a, row, now, onClose, tz }: { classId: string; a: Assignment; row: SubmissionRow; now: number; onClose: () => void; tz: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  // A running extension's date; otherwise a day after the due date, or after now once it has passed
  // (never an inert date on or before the due date, which the server refuses).
  const [until, setUntil] = useState(() =>
    wallClock(stillRunning(row.extension_until, now, a.closes_at) ? row.extension_until! : new Date(Math.max(now, a.closes_at ? Date.parse(a.closes_at) : now) + 24 * 3600_000), tz),
  )
  const save = useMutation({
    mutationFn: (v: string | null) => setAssignmentExtension(qc, classId, a.id, row.member_id, v),
    onSuccess: onClose,
  })
  const id = 'assignment-extension'
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (until !== '' && !save.isPending) save.mutate(until)
  }
  return (
    <Modal
      testId={id}
      open
      onClose={onClose}
      busy={save.isPending}
      title={t('assignments.extension.title', { name: row.name })}
      closeLabel={t('common.close')}
      footer={
        <>
          {row.extension_until && (
            <Button testId={`${id}-remove`} variant="ghost" loading={save.isPending && save.variables === null} disabled={save.isPending} onClick={() => save.mutate(null)}>
              {t('assignments.extension.remove')}
            </Button>
          )}
          <Button testId={`${id}-cancel`} variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${id}-submit`} type="submit" form={`${id}-form`} disabled={until === '' || save.isPending} loading={save.isPending && save.variables !== null}>
            {t('assignments.extension.save')}
          </Button>
        </>
      }
    >
      <form id={`${id}-form`} data-testid={`${id}-form`} noValidate onSubmit={submit} className="flex flex-col gap-3">
        <p data-testid={`${id}-hint`} className="text-sm text-fg-muted">
          {t('assignments.extension.hint')}
        </p>
        <Input testId={`${id}-until`} type="datetime-local" label={t('assignments.extension.field', { zone: tz })} hint={t('assignments.extension.fieldHint')} value={until} onChange={(e) => setUntil(e.target.value)} />
        {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, ASSIGNMENT_ERRORS))} />}
      </form>
    </Modal>
  )
}

/**
 * A student's grade of the assignment, in its points: the gradebook's cell,
 * saved on Enter or when the field is left; emptied, the grade is removed.
 * An overridden cell is shown, not typed in (the gradebook changes it).
 */
function GradeField({ id, classId, a, memberId, name, cell, readOnly }: { id: string; classId: string; a: Assignment; memberId: string; name: string; cell: BookCell | undefined; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const stored = cell?.points ?? null
  const shown = stored === null ? '' : fmt.number(stored, { maximumFractionDigits: 2, useGrouping: false })
  // The typed text while the field is in use; null: the stored grade (so a grade changed elsewhere shows, and the field keeps its focus through a save).
  const [draft, setDraft] = useState<string | null>(null)
  const text = draft ?? shown
  const value = entryOf(text, a.max_points)
  const save = useMutation({
    mutationFn: (v: number | null) => setGrade(qc, classId, a.id, memberId, v),
    // The assignment is read again by the write (its rubric's lock, M5-T03b).
    onSuccess: () => setDraft(null),
  })
  if (!cell) return null
  if (cell.overridden || readOnly) {
    return (
      <span data-testid={`${id}-grade-text`} className="text-sm tabular-nums">
        {cell.status === 'excused' ? t('labs.grade.excused') : shown || '—'}
      </span>
    )
  }
  const commit = () => {
    if (draft === null || value === undefined || save.isPending) return
    if (value === stored) setDraft(null)
    else save.mutate(value)
  }
  return (
    <span data-testid={`${id}-grade`} className="flex items-center gap-1">
      <input
        data-testid={`${id}-grade-input`}
        aria-label={t('assignments.gradeOf', { name, max: fmt.number(a.max_points) })}
        aria-invalid={value === undefined || save.isError || undefined}
        inputMode="decimal"
        dir="ltr"
        value={text}
        maxLength={8}
        // Not typed in during a save (read only keeps the focus): nothing typed meanwhile is dropped.
        readOnly={save.isPending}
        placeholder={cell.status === 'pending' ? t('assignments.toGrade') : '—'}
        onChange={(e) => {
          save.reset()
          setDraft(e.target.value)
        }}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            commit()
          } else if (e.key === 'Escape') setDraft(null)
        }}
        className="h-8 w-24 rounded-lg border border-border-strong bg-surface px-2 text-end text-sm tabular-nums focus-visible:border-ring focus-visible:outline-hidden aria-[invalid=true]:border-danger"
      />
      <span data-testid={`${id}-grade-max`} className="text-xs text-fg-muted">
        / {fmt.number(a.max_points)}
      </span>
      {save.isError && (
        <span data-testid={`${id}-grade-error`} role="alert" className="text-xs text-danger-fg">
          {t(errorMessageKey(save.error, GRADEBOOK_ERRORS))}
        </span>
      )}
    </span>
  )
}

function Revisions({ classId, assignmentId, sid }: { classId: string; assignmentId: string; sid: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const sub = useQuery(submissionQuery(classId, assignmentId, sid))
  if (sub.isPending) return <SkeletonText testId={`assignment-revs-${sid}-loading`} lines={2} />
  if (sub.isError) return <FormError testId={`assignment-revs-${sid}-error`} message={t(errorMessageKey(sub.error))} />
  return (
    <ol data-testid={`assignment-revs-${sid}`} className="flex flex-col gap-2 ps-2">
      {sub.data.revisions.map((r) => {
        const id = `assignment-revs-${sid}-${r.rev}`
        return (
          <li key={r.rev} data-testid={id} className="flex flex-col gap-1 rounded-lg border border-border p-3">
            <span data-testid={`${id}-meta`} className="text-xs text-fg-muted">
              {t('assignments.revision', { rev: r.rev, date: fmt.dateTime(r.created_at, 'short') })}
            </span>
            {r.text_md !== '' && (
              <p data-testid={`${id}-text`} dir="auto" className="whitespace-pre-wrap text-sm">
                {r.text_md}
              </p>
            )}
            {r.files.map((f) => (
              <a key={f.id} data-testid={`${id}-file-${f.id}`} href={f.url} target="_blank" rel="noreferrer" dir="auto" className="text-sm font-medium text-accent hover:underline">
                {f.name} ({formatBytes(fmt, f.size)})
              </a>
            ))}
          </li>
        )
      })}
    </ol>
  )
}
