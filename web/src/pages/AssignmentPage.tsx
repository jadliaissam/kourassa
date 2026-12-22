// An assignment's editor (M5-T02a): its title, points, category, opening
// and due dates (its gradebook column's), its instructions in Markdown;
// "Ouvrir", the deletion of a draft nobody submitted to; its rubric
// (M5-T03b) and whether students see its detail with their grade
// ("Montrer la grille", M5-T05); then the class's students with their submission, each opening
// its revisions and files.
import { FinalSwitch } from '../workspace/FinalSwitch'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes, formatNumber } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Tabs } from '../ui/Tabs'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { useNow } from '../ui/useNow'
import { cn } from '../ui/cn'
import {
  ASSIGNMENT_BODY_MAX,
  ASSIGNMENT_ERRORS,
  ASSIGNMENT_TITLE_MAX,
  REMINDER_ERRORS,
  assignmentKey,
  assignmentQuery,
  assignmentsKey,
  deleteAssignment,
  openAssignment,
  closeAssignment,
  remindStudent,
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
import { entryOf, GRADEBOOK_ERRORS, gradebookQuery, publishGrades, setGrade, type BookCell } from '../workspace/gradebook-api'
import { gradingQuery } from '../workspace/grading-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { numberOf } from '../workspace/questions-api'
import { criterionMax, setAssignmentRubric } from '../workspace/rubrics-api'
import { RubricAttach } from './RubricAttach'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/assignments/$assignmentId')

export function AssignmentPage() {
  const { t } = useI18n()
  const { orgId, classId, assignmentId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const a = useQuery(assignmentQuery(classId, assignmentId))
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
        <AssignmentView orgId={orgId} classId={classId} a={a.data} readOnly={readOnly} />
      )}
    </ProfessorShell>
  )
}

type TabId = 'submissions' | 'body' | 'rubric'

/** The page of a loaded assignment: header, tabs (Rendus, Consignes, Grille) and, on a desktop, the aside beside the students. */
function AssignmentView({ orgId, classId, a, readOnly }: { orgId: string; classId: string; a: Assignment; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const phone = useIsPhone()
  const [tab, setTab] = useState<TabId>('submissions')
  const grading = useQuery(gradingQuery(classId))
  const list = useQuery(submissionsQuery(classId, a.id))
  const now = useNow([a.closes_at])
  const s = a.stats
  const pastDue = a.state === 'open' && a.closes_at !== null && Date.parse(a.closes_at) <= now
  const closedByHand = Boolean(a.closed_at)
  // The manual close (owner 2026-12-05): an open assignment past its opening, before its due date.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const closable = !readOnly && !impersonating && a.state === 'open' && !closedByHand && !pastDue && (a.opens_at === null || Date.parse(a.opens_at) <= now)
  const category = a.category_id ? (grading.data?.categories ?? []).find((c) => c.id === a.category_id)?.name : undefined
  const points = formatNumber(fmt, a.max_points, 2)
  const meta = [
    category ? t('alist.pointsCategory', { points, category }) : t('alist.pointsLine', { points }),
    a.closes_at ? t('assignments.dueOn', { date: fmt.dateTime(a.closes_at, 'short') }) : '',
    a.state === 'open' && a.opens_at ? t('apage.meta.visible', { date: fmt.dateTime(a.opens_at, 'short') }) : '',
  ].filter(Boolean)
  const toGrade = s?.to_grade ?? 0
  const hasStudents = (list.data?.length ?? 0) > 0
  const graderLabel = toGrade > 0 ? t('apage.gradeAll', { count: toGrade }) : t('grader.open')
  const showAside = !phone && tab === 'submissions'
  const showRubricToggle = a.rubric !== null || a.show_rubric
  return (
    <>
      <PageHeader
        testId="assignment-header"
        title={a.title}
        meta={meta}
        titleAside={
          <>
            <Badge testId="assignment-state" tone={a.state === 'open' ? 'success' : 'neutral'}>
              {t(`assignments.state.${a.state}`)}
            </Badge>
            {closedByHand ? (
              <Badge testId="assignment-closed" tone="neutral" icon="lock">
                {t('apage.closed')}
              </Badge>
            ) : (
              pastDue && (
                <Badge testId="assignment-past-due" tone="warning">
                  {t('apage.pastDue')}
                </Badge>
              )
            )}
            {a.published_at !== null && (
              <Badge testId="assignment-published" tone="success">
                {t('alist.published')}
              </Badge>
            )}
          </>
        }
        actions={
          <>
            {!phone && !readOnly && a.state === 'open' && a.published_at === null && (s?.graded ?? 0) > 0 && <PublishButton classId={classId} a={a} />}
            {!phone && hasStudents && <GraderLink orgId={orgId} classId={classId} id={a.id} size="md" label={graderLabel} />}
            {closable && <CloseButton classId={classId} a={a} />}
          </>
        }
      />
      <Tabs
        testId="assignment-tabs"
        label={t('apage.tabs.label')}
        value={tab}
        onChange={(id) => setTab(id as TabId)}
        tabs={[
          {
            id: 'submissions',
            label: t('apage.tab.submissions'),
            badge:
              s && s.students > 0 && a.state === 'open'
                ? {
                    text: `${fmt.number(s.submitted)} / ${fmt.number(s.students)}`,
                    label: t('alist.phone.submitted', { submitted: fmt.number(s.submitted), total: fmt.number(s.students) }),
                    tone: 'muted',
                  }
                : undefined,
            content: (
              <div data-testid="assignment-main" className={cn('grid gap-4', showAside && 'lg:grid-cols-[minmax(0,1fr)_21rem] lg:items-start')}>
                <div data-testid="assignment-main-col" className="flex min-w-0 flex-col gap-4">
                  <Kpis a={a} phone={phone} />
                  <FinalSwitch testId="assignment-final" classId={classId} columnId={a.id} readOnly={readOnly} className="rounded-xl border border-border px-3.5" />
                  <Submissions orgId={orgId} classId={classId} a={a} readOnly={readOnly} phone={phone} />
                </div>
                {showAside && (
                  <aside data-testid="assignment-aside" aria-label={t('apage.aside.body')} className="flex min-w-0 flex-col gap-4">
                    <AsideInstructions a={a} readOnly={readOnly} onEdit={() => setTab('body')} />
                    <AsideRubric a={a} readOnly={readOnly} onManage={() => setTab('rubric')}>
                      {showRubricToggle && <ShowRubric classId={classId} a={a} readOnly={readOnly} />}
                    </AsideRubric>
                  </aside>
                )}
              </div>
            ),
          },
          {
            id: 'body',
            label: t('apage.tab.body'),
            keepMounted: true,
            // Keyed on the assignment: opening it or a refetch keeps unsaved edits.
            content: <Editor key={a.id} orgId={orgId} classId={classId} a={a} readOnly={readOnly} />,
          },
          {
            id: 'rubric',
            label: t('apage.tab.rubric'),
            keepMounted: true,
            content: (
              <RubricAttach
                testId="assignment-rubric"
                orgId={orgId}
                item="assignment"
                rubric={a.rubric}
                graded={a.graded}
                itemPoints={a.max_points}
                readOnly={readOnly}
                onSet={(id) => setAssignmentRubric(qc, classId, a.id, id)}
                onStale={() => void qc.invalidateQueries({ queryKey: assignmentKey(classId, a.id), exact: true })}
              >
                {phone && showRubricToggle && <ShowRubric classId={classId} a={a} readOnly={readOnly} />}
              </RubricAttach>
            ),
          },
        ]}
      />
      {phone && hasStudents && (
        <StickyActionBar testId="assignment-sticky">
          <GraderLink orgId={orgId} classId={classId} id={a.id} size="lg" label={toGrade > 0 ? t('apage.gradeSticky', { count: toGrade }) : t('grader.open')} />
        </StickyActionBar>
      )}
    </>
  )
}

/** The speed grader's link (M5-T04b): one student at a time, the rubric or points, the comment. */
function GraderLink({ orgId, classId, id, size, label }: { orgId: string; classId: string; id: string; size: 'md' | 'lg'; label: string }) {
  return (
    <Link
      data-testid="assignment-grader"
      to="/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade"
      params={{ orgId, classId, assignmentId: id }}
      className={buttonClasses('primary', size, size === 'lg' ? 'flex-1' : undefined)}
    >
      {label}
    </Link>
  )
}

/** "Fermer le devoir" (owner 2026-12-05): asks to confirm, then ends submission now (the due date becomes now; running extensions are kept). */
function CloseButton({ classId, a }: { classId: string; a: Assignment }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const close = useMutation({
    mutationFn: () => closeAssignment(qc, classId, a.id),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('assignments.closed') })
    },
  })
  return (
    <>
      <Button testId="assignment-close" variant="danger-outline" onClick={() => setConfirming(true)}>
        <Icon testId="assignment-close-icon" name="lock" className="size-4" />
        {t('assignments.close')}
      </Button>
      <ConfirmModal
        testId="assignment-close-confirm"
        open={confirming}
        title={t('assignments.closeTitle', { title: a.title })}
        body={t('assignments.closeBody')}
        confirmLabel={t('assignments.closeConfirm')}
        pending={close.isPending}
        error={close.isError ? t(errorMessageKey(close.error, ASSIGNMENT_ERRORS)) : undefined}
        onConfirm={() => close.mutate()}
        onClose={() => {
          setConfirming(false)
          close.reset()
        }}
      />
    </>
  )
}

/** "Publier les notes": the gradebook's publication of this column; with submissions still ungraded, the server asks to confirm. */
function PublishButton({ classId, a }: { classId: string; a: Assignment }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const publish = useMutation({
    mutationFn: (confirmUngraded: boolean) => publishGrades(qc, classId, [a.id], confirmUngraded),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('apage.published') })
      void qc.invalidateQueries({ queryKey: assignmentKey(classId, a.id), exact: true })
      void qc.invalidateQueries({ queryKey: assignmentsKey(classId) })
    },
    onError: (err) => {
      if (isApiError(err) && err.code === 'ungraded_work') setConfirming(true)
      else toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) })
    },
  })
  return (
    <>
      <Button testId="assignment-publish" variant="secondary" loading={publish.isPending && !confirming} disabled={publish.isPending} onClick={() => publish.mutate(false)}>
        {t('apage.publish')}
      </Button>
      {confirming && (
        <Modal
          testId="assignment-publish-confirm"
          open
          onClose={() => setConfirming(false)}
          busy={publish.isPending}
          title={t('apage.publish.confirmTitle')}
          closeLabel={t('common.close')}
          footer={
            <>
              <Button testId="assignment-publish-cancel" variant="ghost" disabled={publish.isPending} onClick={() => setConfirming(false)}>
                {t('common.cancel')}
              </Button>
              <Button testId="assignment-publish-submit" loading={publish.isPending} onClick={() => publish.mutate(true)}>
                {t('apage.publish.confirm')}
              </Button>
            </>
          }
        >
          <p data-testid="assignment-publish-confirm-body" className="text-sm text-fg-muted">
            {t('apage.publish.confirmBody')}
          </p>
        </Modal>
      )}
    </>
  )
}

/** The KPI cards from the read's stats (UX9-T01s); a phone keeps "Notés" and the average. */
function Kpis({ a, phone }: { a: Assignment; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const s = a.stats
  if (!s || s.students === 0 || a.state !== 'open') return null
  const submittedNote = [s.late > 0 ? t('apage.kpi.late', { count: s.late }) : '', s.extensions > 0 ? t('apage.kpi.extensions', { count: s.extensions }) : ''].filter(Boolean).join(' · ')
  return (
    <StatGrid testId="assignment-kpis" label={t('apage.kpi.label')}>
      {!phone && <StatCard testId="assignment-kpi-submitted" label={t('apage.kpi.submitted')} value={`${fmt.number(s.submitted)} / ${fmt.number(s.students)}`} note={submittedNote || undefined} />}
      <StatCard
        testId="assignment-kpi-graded"
        label={t('apage.kpi.graded')}
        value={`${fmt.number(s.graded)} / ${fmt.number(s.submitted)}`}
        note={s.to_grade > 0 ? t('apage.kpi.toGradeLeft', { count: s.to_grade }) : undefined}
        noteTone={s.to_grade > 0 ? 'todo' : undefined}
      />
      {s.average !== null && (
        <StatCard
          testId="assignment-kpi-average"
          label={t('apage.kpi.average')}
          value={formatNumber(fmt, s.average, 1)}
          unit={`/${formatNumber(fmt, a.max_points, 2)}`}
          note={t('apage.kpi.onCopies', { count: s.averaged })}
        />
      )}
      {!phone && (
        <StatCard
          testId="assignment-kpi-missing"
          label={t('apage.kpi.missing')}
          value={fmt.number(s.not_submitted)}
          note={s.not_submitted_expired > 0 ? t('apage.kpi.expired', { count: s.not_submitted_expired }) : undefined}
        />
      )}
    </StatGrid>
  )
}

/** The aside's instructions: the rendered text and the way to the editor. */
function AsideInstructions({ a, readOnly, onEdit }: { a: Assignment; readOnly: boolean; onEdit: () => void }) {
  const { t } = useI18n()
  return (
    <section data-testid="assignment-aside-body" aria-labelledby="assignment-aside-body-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <div data-testid="assignment-aside-body-head" className="flex items-center justify-between gap-2">
        <h2 id="assignment-aside-body-title" data-testid="assignment-aside-body-title" className="text-title-3 font-semibold">
          {t('apage.aside.body')}
        </h2>
        {!readOnly && (
          <Button testId="assignment-aside-edit" variant="ghost" size="sm" onClick={onEdit}>
            {t('apage.aside.edit')}
          </Button>
        )}
      </div>
      {a.body_md === '' ? (
        <p data-testid="assignment-aside-body-empty" className="text-sm text-fg-muted">
          {t('apage.aside.noBody')}
        </p>
      ) : (
        <Suspense fallback={<SkeletonText testId="assignment-aside-body-loading" lines={4} />}>
          <Markdown testId="assignment-aside-body-view" source={a.body_md} />
        </Suspense>
      )}
    </section>
  )
}

/** The aside's rubric summary (criteria and points), the locked note, then the show-rubric toggle (children). */
function AsideRubric({ a, readOnly, onManage, children }: { a: Assignment; readOnly: boolean; onManage: () => void; children?: ReactNode }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const r = a.rubric
  return (
    <section data-testid="assignment-aside-rubric" aria-labelledby="assignment-aside-rubric-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <div data-testid="assignment-aside-rubric-head" className="flex items-center justify-between gap-2">
        <h2 id="assignment-aside-rubric-title" data-testid="assignment-aside-rubric-title" className="text-title-3 font-semibold">
          {r ? t('apage.aside.rubric', { points: formatNumber(fmt, r.total_points, 2) }) : t('apage.tab.rubric')}
        </h2>
        {!readOnly && (
          <Button testId="assignment-aside-rubric-manage" variant="ghost" size="sm" onClick={onManage}>
            {t('apage.aside.rubricManage')}
          </Button>
        )}
      </div>
      {r ? (
        <>
          <p data-testid="assignment-aside-rubric-name" dir="auto" className="text-body-sm font-medium">
            {r.title}
          </p>
          <ul data-testid="assignment-aside-rubric-criteria" className="flex flex-col divide-y divide-border text-body-sm">
            {r.criteria.map((c) => (
              <li key={c.id} data-testid={`assignment-aside-rubric-c-${c.id}`} className="flex items-baseline justify-between gap-3 py-1.5">
                <span data-testid={`assignment-aside-rubric-c-${c.id}-title`} dir="auto" className="min-w-0">
                  {c.title}
                </span>
                <span data-testid={`assignment-aside-rubric-c-${c.id}-points`} className="shrink-0 tabular-nums text-fg-muted">
                  {t('alist.pointsLine', { points: formatNumber(fmt, criterionMax(c), 2) })}
                </span>
              </li>
            ))}
          </ul>
          {a.graded && (
            <p data-testid="assignment-aside-rubric-locked" className="text-caption text-fg-muted">
              {t('apage.aside.locked')}
            </p>
          )}
        </>
      ) : (
        <p data-testid="assignment-aside-rubric-none" className="text-sm text-fg-muted">
          {t('apage.aside.rubricNone')}
        </p>
      )}
      {children}
    </section>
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

type Filter = 'all' | 'toGrade' | 'graded' | 'late' | 'missing'
const FILTERS: Filter[] = ['all', 'toGrade', 'graded', 'late', 'missing']
const DAY_MS = 24 * 3600_000

/** The students of the assignment (UX9-T03): filters with counts, the grade, the submission, the status and the row's actions. */
function Submissions({ orgId, classId, a, readOnly, phone }: { orgId: string; classId: string; a: Assignment; readOnly: boolean; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(submissionsQuery(classId, a.id))
  // The grades are the gradebook's (M5-T02b): this column's cells, typed here.
  const book = useQuery(gradebookQuery(classId))
  const col = book.data ? book.data.columns.findIndex((c) => c.id === a.id) : -1
  const cellOf = (memberId: string) => (col < 0 ? undefined : book.data?.students.find((s) => s.member_id === memberId)?.cells[col])
  const [open, setOpen] = useState<string | null>(null)
  const [filter, setFilter] = useState<Filter>('all')
  // The student whose extension (M5-T02c) is being set, in the dialog.
  const [extending, setExtending] = useState<string | null>(null)
  const extendRow = extending === null ? undefined : list.data?.find((s) => s.member_id === extending)
  // Re-rendered when a running extension ends or a reminder's day is over, so a row says so on time.
  const now = useNow(
    useMemo(() => (list.data ?? []).flatMap((s) => [s.extension_until, s.reminded_at ? new Date(Date.parse(s.reminded_at) + DAY_MS).toISOString() : null]), [list.data]),
  )
  const statusOf = (s: SubmissionRow) => {
    const cell = cellOf(s.member_id)
    const submitted = s.submission_id !== null
    const graded = submitted && (cell?.status === 'graded' || cell?.status === 'excused')
    const deadline = Math.max(a.closes_at ? Date.parse(a.closes_at) : 0, s.extension_until ? Date.parse(s.extension_until) : 0)
    const late = submitted && s.submitted_at !== null && deadline > 0 && Date.parse(s.submitted_at) > deadline
    return { submitted, graded, late, expired: !submitted && s.extension_until !== null && !stillRunning(s.extension_until, now, a.closes_at) && !inert(s.extension_until, a.closes_at) }
  }
  const students = list.data ?? []
  const counts = useMemo(() => {
    const st = a.stats
    const rows = students.map((s) => statusOf(s))
    return {
      all: st?.students ?? students.length,
      toGrade: st?.to_grade ?? rows.filter((r) => r.submitted && !r.graded).length,
      graded: st?.graded ?? rows.filter((r) => r.graded).length,
      late: st?.late ?? rows.filter((r) => r.late).length,
      missing: st?.not_submitted ?? rows.filter((r) => !r.submitted).length,
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [a.stats, students, book.data, now])
  const shown = students.filter((s) => {
    const st = statusOf(s)
    switch (filter) {
      case 'all':
        return true
      case 'toGrade':
        return st.submitted && !st.graded
      case 'graded':
        return st.graded
      case 'late':
        return st.late
      case 'missing':
        return !st.submitted
    }
  })
  return (
    <section data-testid="assignment-submissions" aria-labelledby="assignment-submissions-title" className="flex flex-col rounded-2xl border border-border bg-surface shadow-sm max-md:rounded-xl">
      <div data-testid="assignment-submissions-head" className="flex flex-wrap items-center justify-between gap-2 px-4 pt-4 pb-2 md:px-4.5">
        <h2 id="assignment-submissions-title" data-testid="assignment-submissions-title" className="font-semibold">
          {t('assignments.submissions')}
        </h2>
      </div>
      {list.isPending ? (
        <div data-testid="assignment-submissions-loading-slot" className="p-4">
          <SkeletonText testId="assignment-submissions-loading" lines={3} />
        </div>
      ) : list.isError ? (
        <div data-testid="assignment-submissions-error-slot" className="p-4">
          <FormError testId="assignment-submissions-error" message={t(errorMessageKey(list.error))} />
        </div>
      ) : students.length === 0 ? (
        <p data-testid="assignment-submissions-empty" className="p-4 text-sm text-fg-muted">
          {t('assignments.noStudents')}
        </p>
      ) : (
        <>
          <div data-testid="assignment-submissions-bar" className="px-4 pb-3 md:px-4.5">
            <ChipRow testId="assignment-filters" label={t('apage.filter.label')}>
              {FILTERS.filter((f) => !phone || f !== 'late').map((f) => (
                <FilterChip key={f} testId={`assignment-filter-${f}`} pressed={filter === f} count={fmt.number(counts[f])} onClick={() => setFilter(f)}>
                  {t(`apage.filter.${f}`)}
                </FilterChip>
              ))}
            </ChipRow>
          </div>
          {shown.length === 0 ? (
            <div data-testid="assignment-nomatch-slot" className="border-t border-border p-4">
              <EmptyState
                testId="assignment-nomatch"
                icon="search"
                title={t('apage.noMatch')}
                action={
                  <Button testId="assignment-clear" variant="secondary" onClick={() => setFilter('all')}>
                    {t('apage.clear')}
                  </Button>
                }
              />
            </div>
          ) : (
            <>
              <div
                data-testid="assignment-submissions-cols"
                aria-hidden="true"
                className="hidden gap-3 border-t border-border bg-surface-muted px-4.5 py-2 text-caption font-medium text-fg-muted md:grid md:grid-cols-[minmax(0,1.5fr)_8.5rem_minmax(0,1.3fr)_9rem_minmax(0,1.2fr)]"
              >
                <span data-testid="assignment-col-student">{t('apage.col.student')}</span>
                <span data-testid="assignment-col-grade">{t('apage.col.grade')}</span>
                <span data-testid="assignment-col-submitted">{t('apage.col.submitted')}</span>
                <span data-testid="assignment-col-status">{t('apage.col.status')}</span>
                <span data-testid="assignment-col-actions" className="sr-only">
                  {t('apage.col.actions')}
                </span>
              </div>
              <ul data-testid="assignment-submissions-list" aria-label={t('apage.list.label')} className="flex flex-col divide-y divide-border border-t border-border">
                {shown.map((s) => {
                  const id = `assignment-sub-${s.member_id}`
                  const st = statusOf(s)
                  const remindable = !s.submission_id && !readOnly && a.state === 'open' && (a.opens_at === null || Date.parse(a.opens_at) <= now)
                  return (
                    <li key={s.member_id} data-testid={id} className="flex flex-col gap-2 px-4 py-3 md:px-4.5">
                      <div data-testid={`${id}-row`} className="flex flex-wrap items-center gap-x-3 gap-y-2 md:grid md:grid-cols-[minmax(0,1.5fr)_8.5rem_minmax(0,1.3fr)_9rem_minmax(0,1.2fr)]">
                        <span data-testid={`${id}-who`} className="flex min-w-0 flex-1 items-center gap-2.5 max-md:basis-full md:flex-none">
                          <Avatar testId={`${id}-avatar`} name={s.name} toneKey={s.member_id} size={30} />
                          <span data-testid={`${id}-name`} dir="auto" className="min-w-0 break-words text-sm font-medium">
                            {s.name}
                          </span>
                        </span>
                        <span data-testid={`${id}-grade-cell`} className="flex items-center">
                          <GradeField key={s.member_id} id={id} classId={classId} a={a} memberId={s.member_id} name={s.name} cell={cellOf(s.member_id)} readOnly={readOnly} />
                        </span>
                        <span data-testid={`${id}-submitted-cell`} className="min-w-0 text-body-sm">
                          {s.submission_id ? (
                            <Button testId={`${id}-open`} variant="ghost" size="sm" className="h-auto min-w-0 max-w-full shrink whitespace-normal py-1 text-start" aria-expanded={open === s.submission_id} onClick={() => setOpen(open === s.submission_id ? null : s.submission_id)}>
                              {t('assignments.submittedOn', { date: fmt.dateTime(s.submitted_at!, 'short'), rev: s.rev! })}
                            </Button>
                          ) : (
                            <span data-testid={`${id}-none`} className="text-fg-muted">
                              {t('assignments.notSubmitted')}
                            </span>
                          )}
                        </span>
                        <span data-testid={`${id}-status-cell`}>
                          <StatusBadge id={id} st={st} />
                        </span>
                        <span data-testid={`${id}-actions`} className="flex flex-wrap items-center gap-x-3 gap-y-1 md:justify-end">
                          {remindable && <RemindControl id={id} classId={classId} a={a} row={s} now={now} />}
                          <ExtensionControl id={id} row={s} now={now} closesAt={a.closes_at} onExtend={readOnly || a.state !== 'open' ? null : () => setExtending(s.member_id)} />
                          {s.submission_id && (
                            <Link
                              data-testid={`${id}-grade-open`}
                              to="/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade"
                              params={{ orgId, classId, assignmentId: a.id }}
                              search={{ student: s.member_id }}
                              aria-label={t(st.graded ? 'apage.grade.reviewLabel' : 'grader.openOneLabel', { name: s.name })}
                              className="text-sm font-medium text-accent hover:underline"
                            >
                              {t(st.graded ? 'apage.grade.review' : 'grader.openOne')}
                            </Link>
                          )}
                        </span>
                      </div>
                      {s.submission_id && open === s.submission_id && <Revisions classId={classId} assignmentId={a.id} sid={s.submission_id} />}
                    </li>
                  )
                })}
              </ul>
            </>
          )}
        </>
      )}
      {extendRow && <ExtensionDialog key={extendRow.member_id} classId={classId} a={a} row={extendRow} now={now} onClose={() => setExtending(null)} />}
    </section>
  )
}

/** The student's status in the list: graded, to grade, late, not submitted, or an extension that ended. */
function StatusBadge({ id, st }: { id: string; st: { submitted: boolean; graded: boolean; late: boolean; expired: boolean } }) {
  const { t } = useI18n()
  if (st.graded) {
    return (
      <Badge testId={`${id}-status`} tone="success" dot>
        {t('apage.status.graded')}
      </Badge>
    )
  }
  if (st.submitted) {
    return (
      <Badge testId={`${id}-status`} tone={st.late ? 'warning' : 'todo'} dot>
        {t(st.late ? 'apage.status.lateToGrade' : 'apage.status.toGrade')}
      </Badge>
    )
  }
  return (
    <Badge testId={`${id}-status`} tone={st.expired ? 'warning' : 'danger'} dot>
      {t(st.expired ? 'apage.status.expired' : 'apage.status.missing')}
    </Badge>
  )
}

/**
 * "Relancer" (UX9-T01s): one reminder to a student who has not submitted. Once
 * sent, or refused as too soon, the button is off for the rolling day; any
 * other refusal is told in a toast.
 */
function RemindControl({ id, classId, a, row, now }: { id: string; classId: string; a: Assignment; row: SubmissionRow; now: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  // When the server refused as too soon (its Retry-After): off until then.
  const [blockedUntil, setBlockedUntil] = useState(0)
  const remind = useMutation({
    mutationFn: () => remindStudent(qc, classId, a.id, row.member_id),
    onSuccess: () => toast.push({ kind: 'success', message: t('apage.remind.sent', { name: row.name }) }),
    onError: (err) => {
      if (isApiError(err) && err.code === 'reminder_too_soon') setBlockedUntil(Date.now() + (err.retryAfter ?? 86_400) * 1000)
      // Handed in meanwhile: the list says so.
      if (isApiError(err) && err.code === 'already_submitted') void qc.invalidateQueries({ queryKey: submissionsQuery(classId, a.id).queryKey })
      toast.push({ kind: 'error', message: t(errorMessageKey(err, REMINDER_ERRORS)) })
    },
  })
  const remindedAt = row.reminded_at ? Date.parse(row.reminded_at) : 0
  const recent = remindedAt > 0 && remindedAt + DAY_MS > now
  if (recent || blockedUntil > now) {
    return (
      <span data-testid={`${id}-reminded`} className="text-xs text-fg-muted" aria-label={t('apage.remind.label', { name: row.name })}>
        {remindedAt > 0 ? t('apage.remind.sentAt', { date: fmt.dateTime(row.reminded_at!, 'short') }) : t('apage.reminded')}
      </span>
    )
  }
  return (
    <button
      type="button"
      data-testid={`${id}-remind`}
      aria-label={t('apage.remind.label', { name: row.name })}
      disabled={remind.isPending}
      onClick={() => remind.mutate()}
      className="text-sm font-medium text-accent hover:underline disabled:opacity-60"
    >
      {t('apage.remind')}
    </button>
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
