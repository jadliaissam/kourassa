// The class's Supports tab for the professor (M2-T06, UX6-T02; redesigned in
// UX6-T05 after the SupportsV2 artboard; docs/specs/materials.md): what the
// class sees and how it is progressing. One read (the overview) carries the
// sections, chapters and items with their release state and done counts, the
// class progress, the notification switch and the "not finished" count.
// Visibility is set here, per section or chapter, in one click (items follow
// their parent and are listed read-only); the course itself is edited on the
// course page. A "student view" shows only what the whole class sees now.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useState, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Modal } from '../ui/Modal'
import { ProgressBar } from '../ui/ProgressBar'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Skeleton } from '../ui/Skeleton'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { bulkRelease, setNotifyOnRelease, supportsQuery, type SupportsItem, type SupportsNode, type SupportsOverview, type SupportsState } from '../workspace/materials-api'
import { VisibilityControl } from './SupportsRelease'
import { effective, itemEff, nodeRule, pillOf, prerequisitesOf, RELEASE_ERRORS, sectionItems, tally, type Eff } from './supports-release'

const NotFinishedCard = lazy(() => import('./SupportsNotFinished'))

type Filter = 'all' | SupportsState

export function MaterialsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const data = useQuery(supportsQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const overview = data.data
  return (
    <section data-testid="materials" aria-labelledby="materials-title" aria-busy={data.isFetching} className="flex flex-col gap-4">
      {readOnly && (
        <p data-testid="materials-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t(impersonating ? 'materials.readOnly.impersonation' : 'materials.readOnly.archived')}
        </p>
      )}
      {!overview && data.isPending && (
        <>
          <MaterialsHeading />
          <MaterialsSkeleton />
        </>
      )}
      {!overview && data.isError && (
        <>
          <MaterialsHeading />
          <div data-testid="materials-failed" className="flex flex-wrap items-center gap-3">
            <FormError testId="materials-error" message={t(errorMessageKey(data.error))} />
            <Button testId="materials-retry" size="sm" variant="secondary" onClick={() => void data.refetch()}>
              {t('materials.prerequisite.retry')}
            </Button>
          </div>
        </>
      )}
      {overview && data.isError && (
        // The refresh failed: the last read stays on screen.
        <p data-testid="materials-stale" role="status" className="text-caption text-fg-muted">
          {t('materials.stale')}
        </p>
      )}
      {overview && <WithTimeZone testId="materials">{(timeZone) => <SupportsBody classId={classId} orgId={orgId} overview={overview} readOnly={readOnly} timeZone={timeZone} />}</WithTimeZone>}
    </section>
  )
}

/** The title and subtitle, with the controls of the page on their right. */
function MaterialsHeading({ children }: { children?: ReactNode }) {
  const { t } = useI18n()
  return (
    <div data-testid="materials-heading" className="flex flex-wrap items-center justify-between gap-3">
      <div data-testid="materials-heading-text" className="min-w-0">
        <h2 data-testid="materials-title" id="materials-title" className="text-title-root md:text-title-1">
          {t('materials.title')}
        </h2>
        <p data-testid="materials-hint" className="text-body-sm text-fg-muted">
          {t('materials.hint')}
        </p>
      </div>
      {children}
    </div>
  )
}

/** The shape of the screen while the (sometimes slow) overview loads: no layout shift when it lands. */
function MaterialsSkeleton() {
  return (
    <div data-testid="materials-loading" aria-hidden="true" className="flex flex-col gap-4">
      <div data-testid="materials-loading-summary" className="grid gap-4 md:grid-cols-2">
        <Skeleton testId="materials-loading-progress" className="h-32 rounded-2xl" />
        <Skeleton testId="materials-loading-legend" className="h-32 rounded-2xl" />
      </div>
      <Skeleton testId="materials-loading-filters" className="h-10 w-72 max-w-full rounded-xl" />
      {[0, 1, 2].map((i) => (
        <Skeleton key={i} testId={`materials-loading-section-${i}`} className="h-24 rounded-2xl" />
      ))}
    </div>
  )
}

interface Ctx {
  classId: string
  orgId: string
  courseId: string
  students: number
  readOnly: boolean
  timeZone: string
  preview: boolean
  prerequisitesFor: ReturnType<typeof prerequisitesOf>
  collapsed: Set<string>
  toggle: (id: string) => void
}

const matches = (e: Eff, filter: Filter) => filter === 'all' || e.state === filter

function SupportsBody({ classId, orgId, overview, readOnly, timeZone }: { classId: string; orgId: string; overview: SupportsOverview; readOnly: boolean; timeZone: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const phone = useIsPhone()
  const { sections, students } = overview
  const [filter, setFilter] = useState<Filter>('all')
  const [preview, setPreview] = useState(false)
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [confirm, setConfirm] = useState<'visible' | 'hidden' | null>(null)
  const prerequisitesFor = useMemo(() => prerequisitesOf(sections), [sections])
  const counts = useMemo(() => tally(sections), [sections])
  const bulk = useMutation({
    mutationFn: (mode: 'visible' | 'hidden') => bulkRelease(qc, classId, mode),
    onSuccess: (out, mode) => {
      setConfirm(null)
      toast.push(
        out.changed === 0
          ? { kind: 'info', message: t('materials.bulk.unchanged') }
          : { kind: 'success', message: t(mode === 'visible' ? 'materials.bulk.shown' : 'materials.bulk.hidden', { count: out.changed }) },
      )
    },
  })
  const notify = useMutation({
    mutationFn: (on: boolean) => setNotifyOnRelease(qc, classId, on),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, RELEASE_ERRORS)) }),
  })
  const ctx: Ctx = {
    classId,
    orgId,
    courseId: overview.course_id,
    students,
    readOnly,
    timeZone,
    preview,
    prerequisitesFor,
    collapsed,
    toggle: (id) =>
      setCollapsed((c) => {
        const next = new Set(c)
        if (!next.delete(id)) next.add(id)
        return next
      }),
  }
  const count = (n: number) => ({ text: String(n), label: t('materials.filter.count', { count: n }) })
  const filters = [
    { value: 'all', label: t('materials.filter.all'), count: count(counts.all) },
    { value: 'visible', label: t('materials.filter.visible'), count: count(counts.visible) },
    { value: 'scheduled', label: t('materials.filter.scheduled'), count: count(counts.scheduled) },
    ...(counts.after_item > 0 ? [{ value: 'after_item', label: t('materials.filter.afterItem'), count: count(counts.after_item) }] : []),
    { value: 'hidden', label: t('materials.filter.hidden'), count: count(counts.hidden) },
  ]
  // What shows: in the student view only what the whole class sees; else the filter.
  const shown = sections
    .map((s, index) => {
      const se = effective(s, null)
      const own = preview ? se.state === 'visible' : matches(se, filter)
      const chapters = (s.chapters ?? [])
        .map((c) => ({ c, ce: effective(c, se) }))
        .filter(({ ce }) => (preview ? ce.state === 'visible' : own || matches(ce, filter)))
      return { s, se, index, chapters, show: preview ? own : own || chapters.length > 0 }
    })
    .filter((x) => x.show)
  const anyOpen = sections.some((s) => !collapsed.has(s.id) || (s.chapters ?? []).some((c) => !collapsed.has(c.id)))
  const allIds = sections.flatMap((s) => [s.id, ...(s.chapters ?? []).map((c) => c.id)])
  const showNotFinished = counts.visible > 0 && overview.not_finished.count > 0
  const ask = (mode: 'visible' | 'hidden') => {
    bulk.reset()
    setConfirm(mode)
  }
  const bulkButtons = (
    <>
      <Button testId="materials-show-all" size={phone ? 'lg' : 'sm'} variant="secondary" disabled={readOnly || sections.length === 0} onClick={() => ask('visible')} className="flex-1">
        <Icon testId="materials-show-all-icon" name="eye" size={16} />
        {t('materials.bulk.showAll')}
      </Button>
      <Button testId="materials-hide-all" size={phone ? 'lg' : 'sm'} variant="secondary" disabled={readOnly || sections.length === 0} onClick={() => ask('hidden')} className="flex-1">
        <Icon testId="materials-hide-all-icon" name="eyeOff" size={16} />
        {t('materials.bulk.hideAll')}
      </Button>
    </>
  )
  return (
    <>
      <MaterialsHeading>
        <div data-testid="materials-actions" className="flex flex-wrap items-center gap-3">
          <div data-testid="materials-preview-wrap" className="rounded-xl border border-border bg-surface px-3" title={t('materials.preview.tip')}>
            <Switch testId="materials-preview" label={t('materials.preview.label')} checked={preview} onChange={(e) => setPreview(e.target.checked)} />
          </div>
          <Link data-testid="materials-edit-course" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId: overview.course_id }} className={buttonClasses('secondary', 'md')}>
            <Icon testId="materials-edit-course-icon" name="pencil" size={16} />
            {t('materials.editCourse')}
          </Link>
        </div>
      </MaterialsHeading>
      <div data-testid="materials-summary" className="grid gap-4 md:grid-cols-2">
        <ProgressCard overview={overview} />
        <LegendCard />
      </div>
      <Card testId="materials-publication" as="section" aria-labelledby="materials-publication-title" className="flex flex-col gap-3">
        <CardHeader testId="materials-publication-head" titleId="materials-publication-title" title={t('materials.publication.title')} />
        <div data-testid="materials-publication-row" className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-6">
          <div data-testid="materials-notify-wrap" className="min-w-0 flex-1">
            <Switch
              testId="materials-notify"
              label={t('materials.notify.label')}
              hint={t('materials.notify.hint')}
              checked={notify.isPending ? notify.variables : overview.notify_on_release}
              disabled={readOnly || notify.isPending}
              onChange={(e) => notify.mutate(e.target.checked)}
            />
          </div>
          {!phone && (
            <div data-testid="materials-bulk" className="flex shrink-0 gap-2">
              {bulkButtons}
            </div>
          )}
        </div>
      </Card>
      {showNotFinished && (
        <div data-testid="materials-not-finished-slot" className="min-h-40">
          <Suspense fallback={<Skeleton testId="materials-not-finished-loading-card" className="h-40 rounded-2xl" />}>
            <NotFinishedCard classId={classId} count={overview.not_finished.count} />
          </Suspense>
        </div>
      )}
      {preview && (
        <div data-testid="materials-preview-banner" role="status" className="flex flex-wrap items-center gap-3 rounded-2xl border border-accent-soft-strong bg-accent-subtle px-4 py-3.5 text-accent-fg-strong">
          <Icon testId="materials-preview-banner-icon" name="eye" size={20} />
          <p data-testid="materials-preview-note" className="min-w-0 flex-1 basis-72 text-body-sm">
            <strong data-testid="materials-preview-note-title">{t('materials.preview.label')}.</strong> {t('materials.preview.note', { count: counts.all - counts.visible })}
          </p>
          <Button testId="materials-preview-exit" size="sm" variant="secondary" onClick={() => setPreview(false)}>
            {t('materials.preview.exit')}
          </Button>
        </div>
      )}
      {sections.length === 0 ? (
        <EmptyState
          testId="materials-empty"
          icon="folder"
          title={t('materials.empty')}
          action={
            <Link data-testid="materials-empty-edit" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId: overview.course_id }} className={buttonClasses('secondary', 'md')}>
              {t('materials.editCourse')}
            </Link>
          }
        />
      ) : (
        <>
          {!preview && (
            <div data-testid="materials-toolbar" className="flex flex-wrap items-center justify-between gap-2">
              <div data-testid="materials-filters-scroll" className="max-w-full overflow-x-auto">
                <SegmentedControl testId="materials-filters" label={t('materials.filter.label')} options={filters} value={filter} onChange={(v) => setFilter(v as Filter)} />
              </div>
              <Button testId="materials-toggle-all" size="sm" variant="secondary" onClick={() => setCollapsed(anyOpen ? new Set(allIds) : new Set())}>
                <Icon testId="materials-toggle-all-icon" name={anyOpen ? 'chevronUp' : 'chevronDown'} size={14} />
                {t(anyOpen ? 'materials.collapseAll' : 'materials.expandAll')}
              </Button>
            </div>
          )}
          {shown.length === 0 ? (
            <EmptyState testId="materials-filter-empty" icon="folder" title={t('materials.filter.empty')} />
          ) : (
            <ol data-testid="materials-sections" className="flex flex-col gap-4">
              {shown.map(({ s, se, index, chapters }) => (
                <li key={s.id} data-testid={`materials-section-${s.id}`}>
                  <SectionCard ctx={ctx} section={s} eff={se} index={index + 1} chapters={chapters} />
                </li>
              ))}
            </ol>
          )}
        </>
      )}
      {phone && sections.length > 0 && (
        <StickyActionBar testId="materials-bulk" label={t('materials.publication.title')} className="-mx-4 -mb-4">
          {bulkButtons}
        </StickyActionBar>
      )}
      <BulkConfirm
        mode={confirm}
        students={students}
        notify={overview.notify_on_release}
        pending={bulk.isPending}
        error={bulk.isError ? t(errorMessageKey(bulk.error, RELEASE_ERRORS)) : undefined}
        onConfirm={() => confirm && bulk.mutate(confirm)}
        onClose={() => {
          setConfirm(null)
          bulk.reset()
        }}
      />
    </>
  )
}

/** A progress ring (the artboard's 36-unit circle): `pct` 0 to 100. */
function Ring({ testId, pct, size, stroke, className }: { testId: string; pct: number; size: number; stroke: number; className: string }) {
  const full = 94.25
  return (
    <svg data-testid={testId} width={size} height={size} viewBox="0 0 36 36" aria-hidden="true" className="shrink-0 -rotate-90">
      <circle data-testid={`${testId}-track`} cx="18" cy="18" r="15" fill="none" strokeWidth={stroke} className="stroke-border" />
      <circle data-testid={`${testId}-value`} cx="18" cy="18" r="15" fill="none" strokeWidth={stroke} strokeLinecap="round" strokeDasharray={`${((Math.min(100, Math.max(0, pct)) / 100) * full).toFixed(1)} ${full}`} className={className} />
    </svg>
  )
}

function ProgressCard({ overview }: { overview: SupportsOverview }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { progress, students } = overview
  return (
    <Card testId="materials-progress" as="section" aria-labelledby="materials-progress-title" className="flex items-center gap-5">
      <div data-testid="materials-progress-ring" className="relative size-18 shrink-0">
        <Ring testId="materials-progress-ring-svg" pct={progress.percent ?? 0} size={72} stroke={3.5} className="stroke-accent" />
        {progress.percent !== null && (
          <p data-testid="materials-progress-percent" className="absolute inset-0 flex items-center justify-center font-display text-heading tabular-nums">
            {fmt.number(progress.percent)}
            <span data-testid="materials-progress-percent-sign" className="ms-px text-caption text-fg-muted">
              %
            </span>
          </p>
        )}
      </div>
      <div data-testid="materials-progress-text" className="flex min-w-0 flex-col gap-1.5">
        <CardHeader testId="materials-progress-head" titleId="materials-progress-title" title={t('materials.progressCard.title')} />
        {progress.percent === null ? (
          <p data-testid="materials-progress-none" className="text-body-sm text-fg-muted">
            {t(progress.visible_items === 0 ? 'materials.progressCard.nothingVisible' : 'materials.progressCard.noStudents')}
          </p>
        ) : (
          <p data-testid="materials-progress-detail" className="text-body-sm text-fg-secondary">
            {[
              t('materials.progressCard.done', { done: progress.done, possible: progress.possible }),
              t('materials.progressCard.visibleItems', { count: progress.visible_items }),
              t('materials.progressCard.students', { count: students }),
            ].join(' · ')}
          </p>
        )}
        {progress.last_activity_at && (
          <p data-testid="materials-progress-last" className="text-caption text-fg-muted">
            {t('materials.progressCard.last', { when: fmt.relative(progress.last_activity_at) })}
          </p>
        )}
        <p data-testid="materials-progress-hint" className="text-caption text-fg-muted">
          {t('materials.progress.hint')}
        </p>
      </div>
    </Card>
  )
}

const LEGEND: { state: 'visible' | 'scheduled' | 'hidden'; icon: IconName; tile: string }[] = [
  { state: 'visible', icon: 'eye', tile: 'bg-success-subtle text-success-fg' },
  { state: 'scheduled', icon: 'clock', tile: 'bg-warning-subtle text-warning-fg' },
  { state: 'hidden', icon: 'eyeOff', tile: 'bg-neutral-subtle text-fg-secondary' },
]

function LegendCard() {
  const { t } = useI18n()
  return (
    <Card testId="materials-legend-card" as="section" aria-labelledby="materials-legend-title" className="flex flex-col gap-3">
      <CardHeader testId="materials-legend-head" titleId="materials-legend-title" title={t('materials.legend.title')} />
      <ul data-testid="materials-legend" className="flex flex-wrap gap-x-4 gap-y-2 text-body-sm text-fg-secondary">
        {LEGEND.map((l) => (
          <li key={l.state} data-testid={`materials-legend-${l.state}`} className="inline-flex items-center gap-2">
            <span data-testid={`materials-legend-${l.state}-tile`} className={cn('flex h-6 w-6.5 items-center justify-center rounded-md', l.tile)}>
              <Icon testId={`materials-legend-${l.state}-icon`} name={l.icon} size={15} />
            </span>
            {t(`materials.legend.${l.state}` as 'materials.legend.visible')}
          </li>
        ))}
      </ul>
      <p data-testid="materials-legend-note" className="flex items-start gap-2 text-caption text-fg-secondary">
        <Icon testId="materials-legend-note-icon" name="lock" size={15} className="mt-0.5 shrink-0" />
        {t('materials.legend.note')}
      </p>
    </Card>
  )
}

/** The status pill of a section, chapter or item, with its tooltip (also read by assistive tech). */
function StatusPill({ id, eff }: { id: string; eff: Eff }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const pill = pillOf(eff, t, fmt)
  return (
    <span data-testid={`${id}-status-wrap`} title={pill.tip} className="inline-flex shrink-0">
      <Badge testId={`${id}-status`} tone={pill.tone} icon={pill.icon}>
        {pill.text}
      </Badge>
      <span data-testid={`${id}-status-tip`} className="sr-only">
        {pill.tip}
      </span>
    </span>
  )
}

/** How many students finished a node: a ring for a section, a bar for a chapter. */
function Completion({ id, node, completed, ring, ctx, dim }: { id: string; node: SupportsNode; completed: number | null; ring: boolean; ctx: Ctx; dim: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (node.done_pct === null || completed === null) {
    return (
      <span data-testid={`${id}-completion`} title={t('materials.progress.none')} className="text-caption text-fg-muted">
        —
      </span>
    )
  }
  const tip = t('materials.progress.tip', { count: completed, total: ctx.students, pct: fmt.number(node.done_pct) })
  return (
    <span data-testid={`${id}-completion`} title={tip} className={cn('flex shrink-0 items-center gap-2', !ring && 'md:w-40')}>
      {ring ? (
        <Ring testId={`${id}-ring`} pct={node.done_pct} size={26} stroke={5} className="stroke-success" />
      ) : (
        <ProgressBar testId={`${id}-bar`} value={node.done_pct} label={t('materials.progressCard.title')} valueText={`${fmt.number(node.done_pct)} %`} tone={dim ? 'accent-muted' : 'success'} className="max-md:hidden" />
      )}
      <span data-testid={`${id}-completed`} className="shrink-0 text-caption text-fg-secondary tabular-nums">
        {t('materials.progress.done', { done: completed, total: ctx.students })}
      </span>
    </span>
  )
}

function CourseLink({ ctx, id, text }: { ctx: Ctx; id: string; text: string }) {
  return (
    <Link data-testid={id} to="/workspace/$orgId/courses/$courseId" params={{ orgId: ctx.orgId, courseId: ctx.courseId }} className="font-medium text-accent-fg-strong underline underline-offset-2">
      {text}
    </Link>
  )
}

interface ChapterEntry {
  c: SupportsNode
  ce: Eff
}

function SectionCard({ ctx, section: s, eff, index, chapters }: { ctx: Ctx; section: SupportsNode; eff: Eff; index: number; chapters: ChapterEntry[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `materials-node-${s.id}`
  const open = !ctx.collapsed.has(s.id)
  const all = sectionItems(s)
  const completed = s.subtree_completed_students ?? s.completed_students
  const rule = nodeRule(s, t, fmt)
  const hasKids = s.items.length + (s.chapters?.length ?? 0) > 0
  const note = !hasKids || ctx.preview ? null : eff.state === 'hidden' ? 'materials.note.hidden' : eff.state === 'scheduled' ? 'materials.note.scheduled' : null
  return (
    <Card testId={`${id}-card`} variant="section" padding="none" as="article" className="relative">
      <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3.5 md:px-4.5">
        <IconButton testId={`${id}-toggle`} icon={open ? 'chevronUp' : 'chevronDown'} label={t(open ? 'materials.collapse' : 'materials.expand', { title: s.title })} aria-expanded={open} onClick={() => ctx.toggle(s.id)} />
        <span data-testid={`${id}-index`} aria-hidden="true" className="flex size-8.5 shrink-0 items-center justify-center rounded-lg bg-inverse font-display text-caption text-inverse-fg">
          {index}
        </span>
        <div data-testid={`${id}-main`} className={cn('flex min-w-[10rem] flex-1 basis-56 flex-col', eff.state !== 'visible' && 'opacity-70')}>
          <h3 data-testid={`${id}-title`} dir="auto" className="min-w-0 break-words text-heading">
            {s.title}
          </h3>
          <span data-testid={`${id}-items`} className="text-caption text-fg-muted">
            {[t('materials.meta.chapters', { count: s.chapters?.length ?? 0 }), t('materials.meta.items', { count: all.length })].join(' · ')}
          </span>
        </div>
        <Completion id={id} node={s} completed={completed} ring ctx={ctx} dim={eff.state !== 'visible'} />
        <StatusPill id={id} eff={eff} />
        {!ctx.preview && <VisibilityControl classId={ctx.classId} node={s} isSection timeZone={ctx.timeZone} readOnly={ctx.readOnly} prerequisites={ctx.prerequisitesFor(s.id)} />}
      </div>
      {open && (
        <div data-testid={`${id}-body`} className="flex flex-col gap-2.5 border-t border-border px-4 pb-4 pt-2 md:px-4.5">
          {note && (
            <p
              data-testid={`${id}-note`}
              className={cn('mt-2 flex items-center gap-2.5 rounded-lg px-3 py-2.5 text-body-sm', eff.state === 'scheduled' ? 'bg-warning-subtle text-warning-fg' : 'bg-neutral-subtle text-fg-secondary')}
            >
              <Icon testId={`${id}-note-icon`} name="lock" size={16} className="shrink-0" />
              {t(note as 'materials.note.hidden', { date: eff.opensAt ? fmt.dateTime(eff.opensAt) : '' })}
            </p>
          )}
          {rule && (
            <p data-testid={`${id}-rule`} dir="auto" className="mt-2 text-body-sm text-fg-muted">
              {rule}
            </p>
          )}
          {s.items.length > 0 && <ItemsBlock id={id} ctx={ctx} items={s.items} parent={eff} title={t('materials.items.section')} />}
          {chapters.length > 0 && (
            <ol data-testid={`materials-chapters-${s.id}`} className="flex flex-col gap-2.5">
              {chapters.map(({ c, ce }) => (
                <li key={c.id} data-testid={`materials-chapter-${c.id}`}>
                  <ChapterBlock ctx={ctx} chapter={c} eff={ce} />
                </li>
              ))}
            </ol>
          )}
          {!hasKids && (
            <p data-testid={`${id}-empty`} className="mt-2 rounded-xl border border-dashed border-border-strong px-4 py-4 text-center text-body-sm text-fg-secondary">
              {t('materials.empty.section')} <CourseLink ctx={ctx} id={`${id}-empty-edit`} text={t('materials.editCourse')} />
            </p>
          )}
        </div>
      )}
    </Card>
  )
}

function ChapterBlock({ ctx, chapter: c, eff }: { ctx: Ctx; chapter: SupportsNode; eff: Eff }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `materials-node-${c.id}`
  const open = !ctx.collapsed.has(c.id)
  const rule = nodeRule(c, t, fmt)
  return (
    <div data-testid={id} className="rounded-xl border border-border bg-surface">
      <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-3">
        <IconButton testId={`${id}-toggle`} icon={open ? 'chevronUp' : 'chevronDown'} size="sm" label={t(open ? 'materials.collapse' : 'materials.expand', { title: c.title })} aria-expanded={open} onClick={() => ctx.toggle(c.id)} />
        <span data-testid={`${id}-icon`} aria-hidden="true" className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-surface-muted text-fg-secondary">
          <Icon testId={`${id}-icon-svg`} name="folder" size={17} />
        </span>
        <div data-testid={`${id}-main`} className={cn('flex min-w-[9rem] flex-1 basis-48 flex-col', eff.state !== 'visible' && 'opacity-70')}>
          <h4 data-testid={`${id}-title`} dir="auto" className="min-w-0 break-words text-body font-semibold">
            {c.title}
          </h4>
          <span data-testid={`${id}-items`} className="text-caption text-fg-muted">
            {c.items.length > 0 ? t('materials.meta.items', { count: c.items.length }) : t('materials.meta.none')}
          </span>
        </div>
        <Completion id={id} node={c} completed={c.completed_students} ring={false} ctx={ctx} dim={eff.state !== 'visible'} />
        <StatusPill id={id} eff={eff} />
        {!ctx.preview && <VisibilityControl classId={ctx.classId} node={c} isSection={false} timeZone={ctx.timeZone} readOnly={ctx.readOnly} prerequisites={ctx.prerequisitesFor(c.id)} />}
      </div>
      {open && (rule || c.items.length > 0 || !ctx.preview) && (
        <div data-testid={`${id}-body`} className="flex flex-col gap-2 border-t border-border px-3 pb-3 pt-2 md:ps-14">
          {rule && (
            <p data-testid={`${id}-rule`} dir="auto" className="text-body-sm text-fg-muted">
              {rule}
            </p>
          )}
          {c.items.length > 0 ? (
            <ItemsBlock id={id} ctx={ctx} items={c.items} parent={eff} />
          ) : (
            !ctx.preview && (
              <p data-testid={`${id}-empty`} className="rounded-xl border border-dashed border-border-strong px-4 py-3 text-center text-body-sm text-fg-secondary">
                {t('materials.empty.chapter')} <CourseLink ctx={ctx} id={`${id}-empty-edit`} text={t('materials.editCourse')} />
              </p>
            )
          )}
        </div>
      )}
    </div>
  )
}

const KIND_ICON: Record<string, IconName> = { page: 'textShort', file: 'file', video: 'video', link: 'link' }
const KIND_TILE: Record<string, string> = {
  page: 'bg-surface-muted text-fg-secondary',
  file: 'bg-accent-subtle text-accent-fg-strong',
  video: 'bg-avatar-pink text-avatar-pink-fg',
  link: 'bg-cyan-subtle text-cyan-fg',
}

/** The items of a section or chapter, read-only: their kind, how many students finished them, and their parent's state. */
function ItemsBlock({ id, ctx, items, parent, title }: { id: string; ctx: Ctx; items: SupportsItem[]; parent: Eff; title?: string }) {
  const eff = itemEff(parent)
  return (
    <div data-testid={`${id}-progress`} className="flex flex-col rounded-xl border border-border">
      {title && (
        <h4 data-testid={`${id}-progress-title`} className="px-3.5 pb-1 pt-2.5 text-caption font-semibold uppercase tracking-wide text-fg-muted">
          {title}
        </h4>
      )}
      <ul data-testid={`${id}-items-list`} className="flex flex-col divide-y divide-border">
        {items.map((it) => (
          <ItemRow key={it.id} ctx={ctx} item={it} eff={eff} />
        ))}
      </ul>
    </div>
  )
}

function ItemRow({ ctx, item: it, eff }: { ctx: Ctx; item: SupportsItem; eff: Eff }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `materials-item-${it.id}`
  const kind = KIND_ICON[it.kind] ? it.kind : 'page'
  return (
    <li data-testid={id} className="flex min-h-14 flex-wrap items-center gap-x-3 gap-y-1.5 px-3.5 py-2.5">
      <span data-testid={`${id}-tile`} aria-hidden="true" className={cn('flex size-8.5 shrink-0 items-center justify-center rounded-lg', KIND_TILE[kind])}>
        <Icon testId={`${id}-kind`} name={KIND_ICON[kind]!} size={17} />
      </span>
      <div data-testid={`${id}-main`} className={cn('flex min-w-[8rem] flex-1 basis-40 flex-col', eff.state !== 'visible' && 'opacity-70')}>
        <span data-testid={`${id}-title`} dir="auto" className="min-w-0 break-words text-body font-medium">
          {it.title}
        </span>
        <span data-testid={`${id}-sub`} className="flex flex-wrap gap-x-1.5 text-caption text-fg-muted">
          <span data-testid={`${id}-kind-label`}>{t(`materials.kind.${kind}` as 'materials.kind.page')}</span>
          <span data-testid={`${id}-sep-done`} aria-hidden="true">·</span>
          <span data-testid={`${id}-done`}>{t('materials.progress.done', { done: it.done, total: ctx.students })}</span>
          {it.last_done_at && (
            <>
              <span data-testid={`${id}-sep-last`} aria-hidden="true">·</span>
              <span data-testid={`${id}-last`}>{t('materials.lastDone', { when: fmt.relative(it.last_done_at) })}</span>
            </>
          )}
        </span>
      </div>
      {it.done_pct !== null && (
        <span data-testid={`${id}-completion`} className="flex shrink-0 items-center gap-2 md:w-36">
          <ProgressBar testId={`${id}-bar`} value={it.done_pct} label={it.title} valueText={`${fmt.number(it.done_pct)} %`} tone="success" className="max-md:hidden" />
          <span data-testid={`${id}-pct`} className="w-10 shrink-0 text-end text-caption font-medium tabular-nums">
            {fmt.number(it.done_pct)} %
          </span>
        </span>
      )}
      <StatusPill id={id} eff={eff} />
    </li>
  )
}

/** Show all / hide all, with what it does to the whole class. */
function BulkConfirm({ mode, students, notify, pending, error, onConfirm, onClose }: { mode: 'visible' | 'hidden' | null; students: number; notify: boolean; pending: boolean; error?: string; onConfirm: () => void; onClose: () => void }) {
  const { t } = useI18n()
  // The last mode stays while the dialog closes, so its text does not flicker.
  const [last, setLast] = useState<'visible' | 'hidden' | null>(null)
  if (mode && mode !== last) setLast(mode)
  const shown = mode ?? last
  const show = shown === 'visible'
  return (
    <Modal
      testId="materials-bulk-confirm"
      open={mode !== null}
      onClose={onClose}
      busy={pending}
      title={shown ? t(show ? 'materials.bulk.showAll' : 'materials.bulk.hideAll') : ''}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="materials-bulk-confirm-cancel" variant="ghost" disabled={pending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="materials-bulk-confirm-submit" variant={show ? 'primary' : 'danger'} loading={pending} onClick={onConfirm}>
            {t(show ? 'materials.bulk.confirm.show' : 'materials.bulk.confirm.hide')}
          </Button>
        </>
      }
    >
      <div data-testid="materials-bulk-confirm-content" className="flex flex-col gap-2 text-body-sm text-fg-secondary">
        <p data-testid="materials-bulk-confirm-message">{shown ? t(show ? 'materials.bulk.body.showAll' : 'materials.bulk.body.hideAll', { students }) : ''}</p>
        {show && (
          <p data-testid="materials-bulk-confirm-notify" className="text-fg-muted">
            {t(notify ? 'materials.bulk.notifyOn' : 'materials.bulk.notifyOff')}
          </p>
        )}
        {error && <FormError testId="materials-bulk-confirm-error" message={error} />}
      </div>
    </Modal>
  )
}
