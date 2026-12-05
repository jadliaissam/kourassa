// The class's "Devoirs" tab (M5-T02a, redesigned in UX9-T02; docs/specs/assignments.md):
// the class's assignments by due date with the list read's figures (UX9-T01s:
// per-assignment stats and the filters' counts). The chips narrow the loaded
// list in the browser; a new assignment is created by its title, points and
// due date in the quick-create box (a gradebook column too) and opens in its
// editor. A phone draws cards, and the box opens from a floating button.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useMemo, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { formatNumber } from '../i18n/format'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { StackedProgressBar } from '../ui/ProgressBar'
import { Skeleton } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { useNow } from '../ui/useNow'
import { ASSIGNMENT_ERRORS, ASSIGNMENT_TITLE_MAX, assignmentsQuery, createAssignment, type AssignmentSummary } from '../workspace/assignments-api'
import { gradingQuery } from '../workspace/grading-api'
import { numberOf } from '../workspace/questions-api'

type Filter = 'all' | 'toGrade' | 'open' | 'pastDue' | 'published'
const FILTERS: Filter[] = ['all', 'toGrade', 'open', 'pastDue', 'published']
const ASSIGNMENT_ROUTE = '/workspace/$orgId/classes/$classId/assignments/$assignmentId'

/** An open assignment past its due date at `now`. */
const isPastDue = (a: AssignmentSummary, now: number) => a.state === 'open' && a.closes_at !== null && Date.parse(a.closes_at) <= now

function matches(a: AssignmentSummary, f: Filter, now: number): boolean {
  switch (f) {
    case 'all':
      return true
    case 'toGrade':
      return (a.stats?.to_grade ?? 0) > 0
    case 'open':
      return a.state === 'open' && !isPastDue(a, now)
    case 'pastDue':
      return isPastDue(a, now)
    case 'published':
      return a.published_at !== null
  }
}

export function AssignmentsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // The due date is the org's wall clock: no form until its zone is known (M7-T09).
  const tz = useTimeZone()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const qc = useQueryClient()
  const navigate = useNavigate()
  const phone = useIsPhone()
  const list = useQuery(assignmentsQuery(classId))
  // The categories' names for the rows; a failed read only leaves the points.
  const grading = useQuery(gradingQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const assignments = list.data?.assignments
  const now = useNow((assignments ?? []).map((a) => a.closes_at))
  const [filter, setFilter] = useState<Filter>('all')
  const [title, setTitle] = useState('')
  const [points, setPoints] = useState('20')
  const [due, setDue] = useState('')
  const [formOpen, setFormOpen] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const create = useMutation({
    mutationFn: () => createAssignment(qc, classId, { title, max_points: numberOf(points) ?? 0, category_id: null, opens_at: '', closes_at: due, body_md: '' }),
    onSuccess: (a) => void navigate({ to: ASSIGNMENT_ROUTE, params: { orgId, classId, assignmentId: a.id } }),
  })
  const ready = tz !== null && title.trim() !== '' && due !== '' && (numberOf(points) ?? 0) > 0
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !create.isPending) create.mutate()
  }
  const showForm = !readOnly && (!phone || formOpen)
  const openForm = () => {
    setFormOpen(true)
    // The form mounts on a phone: focus once it is there.
    setTimeout(() => {
      formRef.current?.scrollIntoView?.({ block: 'center' })
      formRef.current?.querySelector('input')?.focus()
    }, 0)
  }
  const categories = useMemo(() => new Map((grading.data?.categories ?? []).map((c) => [c.id, c.name])), [grading.data])
  const counts = list.data?.counts
  const chipCount = (f: Filter): number => {
    if (!counts) return 0
    return { all: counts.all, toGrade: counts.to_grade, open: counts.open, pastDue: counts.past_due, published: counts.published }[f]
  }
  const shown = useMemo(() => (assignments ?? []).filter((a) => matches(a, filter, now)), [assignments, filter, now])
  const totals = useMemo(() => {
    let submitted = 0
    let toGrade = 0
    for (const a of assignments ?? []) {
      submitted += a.stats?.submitted ?? a.submissions
      toGrade += a.stats?.to_grade ?? 0
    }
    return { submitted, toGrade }
  }, [assignments])
  return (
    <section data-testid="assignments" aria-label={t('class.tab.assignments')} aria-busy={list.isFetching} className={cn('flex flex-col gap-4', !readOnly && 'max-md:pb-20')}>
      <div data-testid="assignments-heading" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="assignments-heading-text" className="min-w-0">
          <h2 data-testid="assignments-title" className="text-title-root md:text-title-1">
            {t('class.tab.assignments')}
          </h2>
          {assignments && assignments.length > 0 && (
            <p data-testid="assignments-summary" className="text-body-sm text-fg-muted md:text-body">
              {[
                t('alist.summary', { count: counts?.all ?? assignments.length }),
                t('alist.submissionsTotal', { count: totals.submitted }),
                totals.toGrade > 0 ? t('alist.toGradeTotal', { count: totals.toGrade }) : '',
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
          )}
        </div>
        <div data-testid="assignments-actions" className="flex flex-wrap gap-2">
          <Link data-testid="assignments-rubrics" to="/workspace/$orgId/rubrics" params={{ orgId }} className={buttonClasses('secondary', 'md', 'max-md:hidden')}>
            <Icon testId="assignments-rubrics-icon" name="rubric" className="size-4" />
            {t('alist.rubrics')}
          </Link>
          {!readOnly && (
            <Button testId="assignments-new-open" className="max-md:hidden" onClick={openForm}>
              <Icon testId="assignments-new-open-icon" name="plus" className="size-4" />
              {t('assignments.newTitle')}
            </Button>
          )}
        </div>
      </div>
      {phone && (
        <Link data-testid="assignments-rubrics-phone" to="/workspace/$orgId/rubrics" params={{ orgId }} className="inline-flex items-center gap-2 text-body-sm font-medium text-accent">
          <Icon testId="assignments-rubrics-phone-icon" name="rubric" className="size-4" />
          {t('alist.rubrics')}
        </Link>
      )}
      {readOnly && (
        <p data-testid="assignments-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('alist.readOnly')}
        </p>
      )}
      {!readOnly && showForm && tz === null && <Skeleton testId="assignments-new-zone-loading" className="h-20 rounded-2xl" />}
      {showForm && tz !== null && (
        <form
          ref={formRef}
          data-testid="assignments-new"
          aria-label={t('alist.quickTitle')}
          noValidate
          onSubmit={submit}
          className="flex flex-wrap items-end gap-3 rounded-2xl border border-dashed border-border-strong bg-surface p-4"
        >
          <div data-testid="assignments-new-field" className="min-w-0 flex-1 basis-64">
            <Input testId="assignments-new-title" label={t('assignments.newTitle')} placeholder={t('assignments.newPlaceholder')} dir="auto" value={title} maxLength={ASSIGNMENT_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div data-testid="assignments-new-points-wrap" className="w-28">
            <Input testId="assignments-new-points" label={t('assignments.points')} inputMode="decimal" dir="ltr" value={points} maxLength={7} onChange={(e) => setPoints(e.target.value)} />
          </div>
          <Input testId="assignments-new-due" type="datetime-local" label={t('assignments.due', { zone: tz })} value={due} onChange={(e) => setDue(e.target.value)} />
          <Button testId="assignments-new-submit" type="submit" disabled={!ready} loading={create.isPending}>
            <Icon testId="assignments-new-icon" name="plus" className="size-4" />
            {t('assignments.new')}
          </Button>
          {create.isError && (
            <div data-testid="assignments-new-failed" className="basis-full">
              <FormError testId="assignments-new-error" message={t(errorMessageKey(create.error, ASSIGNMENT_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {list.isPending ? (
        <div data-testid="assignments-loading" aria-hidden="true" className="flex flex-col gap-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} testId={`assignments-loading-row-${i}`} className="h-20 rounded-2xl" />
          ))}
        </div>
      ) : list.isError ? (
        <div data-testid="assignments-failed" className="flex flex-wrap items-center gap-3">
          <FormError testId="assignments-error" message={t(errorMessageKey(list.error, ASSIGNMENT_ERRORS))} />
          <Button testId="assignments-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
            {t('alist.retry')}
          </Button>
        </div>
      ) : assignments!.length === 0 ? (
        <EmptyState testId="assignments-empty" icon="inbox" title={t('assignments.empty')} description={t('assignments.emptyHint')} />
      ) : (
        <div data-testid="assignments-panel" className="flex min-w-0 flex-col rounded-2xl border border-border bg-surface shadow-sm max-md:rounded-xl">
          <div data-testid="assignments-bar" className="md:px-4.5 md:py-3.5">
            <ChipRow testId="assignments-filters" label={t('alist.filter.label')}>
              {FILTERS.map((f) => (
                <FilterChip key={f} testId={`assignments-filter-${f}`} pressed={filter === f} count={fmt.number(chipCount(f))} onClick={() => setFilter(f)}>
                  {t(`alist.filter.${f}`)}
                </FilterChip>
              ))}
            </ChipRow>
          </div>
          {shown.length === 0 ? (
            <div data-testid="assignments-nomatch-slot" className="border-t border-border p-4">
              <EmptyState
                testId="assignments-nomatch"
                icon="search"
                title={t('alist.noMatch')}
                action={
                  <Button testId="assignments-clear" variant="secondary" onClick={() => setFilter('all')}>
                    {t('alist.clear')}
                  </Button>
                }
              />
            </div>
          ) : (
            <ul data-testid="assignments-list" aria-label={t('alist.listLabel')} className="flex flex-col divide-y divide-border border-t border-border">
              {shown.map((a) => (
                <AssignmentRow key={a.id} a={a} orgId={orgId} classId={classId} category={a.category_id ? (categories.get(a.category_id) ?? null) : null} now={now} phone={phone} />
              ))}
            </ul>
          )}
        </div>
      )}
      {!readOnly && phone && !formOpen && (
        <button
          type="button"
          data-testid="assignments-new-floating"
          onClick={openForm}
          className={buttonClasses('primary', 'lg', 'fixed end-4 bottom-[calc(var(--bottom-bar-height,0px)+1rem)] z-20 rounded-pill shadow-lg md:hidden')}
        >
          <Icon testId="assignments-new-floating-icon" name="plus" className="size-4" />
          {t('alist.newFloating')}
        </button>
      )}
    </section>
  )
}

function AssignmentRow({ a, orgId, classId, category, now, phone }: { a: AssignmentSummary; orgId: string; classId: string; category: string | null; now: number; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `assignments-a-${a.id}`
  const s = a.stats
  const pastDue = isPastDue(a, now)
  const live = a.state === 'open'
  // Closed by hand (owner 2026-12-05): past due too, said as closed.
  const closed = live && Boolean(a.closed_at)
  const points = formatNumber(fmt, a.max_points, 2)
  const pointsLine = category ? t('alist.pointsCategory', { points, category }) : t('alist.pointsLine', { points })
  const due = a.closes_at ? t('assignments.dueOn', { date: fmt.dateTime(a.closes_at, 'short') }) : ''
  const stateBadge = (
    <Badge testId={`${id}-state`} tone={!live || closed ? 'neutral' : pastDue ? 'warning' : 'success'}>
      {t(closed ? 'alist.state.closed' : pastDue ? 'alist.state.pastDue' : `assignments.state.${a.state}`)}
    </Badge>
  )
  const showStats = live && s !== undefined && s.students > 0
  const pct = (n: number) => (s && s.students > 0 ? (n / s.students) * 100 : 0)
  return (
    <li data-testid={id} className="relative flex flex-wrap items-center gap-x-5 gap-y-3 px-4 py-4 md:px-4.5">
      <div data-testid={`${id}-main`} className="min-w-0 flex-[1_1_22rem]">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <Link
            data-testid={`${id}-open`}
            to={ASSIGNMENT_ROUTE}
            params={{ orgId, classId, assignmentId: a.id }}
            dir="auto"
            className="min-w-0 break-words text-body font-semibold hover:text-accent max-md:text-body-sm max-md:after:absolute max-md:after:inset-0"
          >
            {a.title}
          </Link>
          {stateBadge}
          {a.published_at !== null && (
            <Badge testId={`${id}-published`} tone="success" className="max-md:hidden">
              {t('alist.published')}
            </Badge>
          )}
        </div>
        <div data-testid={`${id}-meta`} className="mt-1 flex flex-wrap gap-x-3.5 gap-y-1 text-caption text-fg-muted">
          {phone ? (
            <span data-testid={`${id}-phone-line`} className="tabular-nums">
              {[due, pointsLine].filter(Boolean).join(' · ')}
            </span>
          ) : (
            <>
              <span data-testid={`${id}-points`} dir="auto">
                {pointsLine}
              </span>
              {due && (
                <span data-testid={`${id}-due`} className="inline-flex items-center gap-1.5 tabular-nums">
                  <Icon testId={`${id}-due-icon`} name="calendar" size={13} />
                  {due}
                </span>
              )}
              {live && a.opens_at && (
                <span data-testid={`${id}-visible`} className="tabular-nums">
                  {t('alist.visibleSince', { date: fmt.dateTime(a.opens_at, 'short') })}
                </span>
              )}
            </>
          )}
        </div>
      </div>
      {showStats && s && (
        <div data-testid={`${id}-stats`} className={cn('flex min-w-0 flex-wrap items-center gap-x-4.5 gap-y-1.5 text-body-sm', phone ? 'basis-full gap-x-1.5' : 'flex-[1_1_22rem]')}>
          {phone ? (
            <>
              <Badge testId={`${id}-submitted`}>{t('alist.phone.submitted', { submitted: fmt.number(s.submitted), total: fmt.number(s.students) })}</Badge>
              {s.to_grade > 0 && (
                <Badge testId={`${id}-to-grade`} tone="todo">
                  {t('alist.toGrade', { count: s.to_grade })}
                </Badge>
              )}
              {s.average !== null && <Badge testId={`${id}-average`}>{t('alist.averageShort', { value: formatNumber(fmt, s.average, 1) })}</Badge>}
              {s.late > 0 && (
                <Badge testId={`${id}-late`} tone="warning">
                  {t('alist.late', { count: s.late })}
                </Badge>
              )}
            </>
          ) : (
            <>
              <span data-testid={`${id}-submitted`} className="inline-flex items-center gap-2">
                <StackedProgressBar
                  testId={`${id}-progress`}
                  className="w-20"
                  label={t('alist.progressLabel')}
                  valueText={t('alist.progressValue', { submitted: s.submitted, total: s.students, graded: s.graded })}
                  segments={[
                    { value: pct(s.graded), tone: 'success' },
                    { value: pct(s.to_grade), tone: 'accent' },
                  ]}
                />
                <strong data-testid={`${id}-submitted-count`} className="tabular-nums">
                  {fmt.number(s.submitted)}
                </strong>
                <span data-testid={`${id}-submitted-of`} className="text-fg-muted">
                  {t('alist.submittedOf', { total: fmt.number(s.students) })}
                </span>
              </span>
              {s.to_grade > 0 && (
                <Badge testId={`${id}-to-grade`} tone="todo">
                  {t('alist.toGrade', { count: s.to_grade })}
                </Badge>
              )}
              {s.average !== null ? (
                <span data-testid={`${id}-average`} className="tabular-nums">
                  <span data-testid={`${id}-average-label`} className="text-fg-muted">
                    {t('alist.average')}
                  </span>{' '}
                  <strong data-testid={`${id}-average-value`}>{formatNumber(fmt, s.average, 1)}</strong>
                  <span data-testid={`${id}-average-max`} className="text-fg-muted">
                    /{formatNumber(fmt, a.max_points, 2)}
                  </span>
                </span>
              ) : (
                s.submitted > 0 && (
                  <span data-testid={`${id}-no-grade`} className="text-fg-muted">
                    {t('alist.noGrade')}
                  </span>
                )
              )}
              {s.late > 0 && (
                <Badge testId={`${id}-late`} tone="warning">
                  {t('alist.late', { count: s.late })}
                </Badge>
              )}
            </>
          )}
        </div>
      )}
      {!phone && !showStats && (
        <span data-testid={`${id}-count`} className="text-body-sm text-fg-muted tabular-nums">
          {t('assignments.submissionsCount', { count: a.submissions })}
        </span>
      )}
      {!phone && <Icon testId={`${id}-chevron`} name="chevronRight" className="size-4 text-fg-muted rtl:-scale-x-100" />}
    </li>
  )
}
