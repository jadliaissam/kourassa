// The class's Supports tab for the professor (M2-T06, redesigned in UX6-T02;
// docs/specs/materials.md): what the class sees and how it is progressing.
// One read (the overview) carries the sections, chapters and items with their
// release state and done counts, the class progress, the notification switch and
// the "not finished" count. Releases are set per section or chapter, or in bulk
// (show all, hide all). A phone gets the same data as stacked cards, with the
// release actions in a bottom sheet (lazy, like the not-finished list).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useState } from 'react'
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
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Modal } from '../ui/Modal'
import { ProgressBar } from '../ui/ProgressBar'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Skeleton } from '../ui/Skeleton'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { bulkRelease, setNotifyOnRelease, supportsQuery, type SupportsNode, type SupportsOverview, type SupportsState } from '../workspace/materials-api'
import { ItemsList, NodePanel } from './SupportsRelease'
import { nodeRule, nodeStatus, prerequisitesOf, RELEASE_ERRORS } from './supports-release'

const NotFinishedCard = lazy(() => import('./SupportsNotFinished'))
const SupportsSheet = lazy(() => import('./SupportsSheet'))

type Filter = 'all' | SupportsState
interface BulkTarget {
  mode: 'visible' | 'hidden'
  /** The section or chapter, or null for the whole class. */
  node: SupportsNode | null
}

export function MaterialsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const data = useQuery(supportsQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const overview = data.data
  return (
    <section data-testid="materials" aria-labelledby="materials-title" aria-busy={data.isFetching} className="flex flex-col gap-4">
      <div data-testid="materials-heading" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="materials-heading-text" className="min-w-0">
          <h2 data-testid="materials-title" id="materials-title" className="text-title-root md:text-title-1">
            {t('materials.title')}
          </h2>
          <p data-testid="materials-hint" className="text-body-sm text-fg-muted">
            {t('materials.hint')}
          </p>
        </div>
        {overview && (
          <Link data-testid="materials-edit-course" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId: overview.course_id }} className={buttonClasses('secondary', 'sm')}>
            {t('materials.editCourse')}
          </Link>
        )}
      </div>
      {readOnly && (
        <p data-testid="materials-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t(impersonating ? 'materials.readOnly.impersonation' : 'materials.readOnly.archived')}
        </p>
      )}
      {!overview && data.isPending && <MaterialsSkeleton />}
      {!overview && data.isError && (
        <div data-testid="materials-failed" className="flex flex-wrap items-center gap-3">
          <FormError testId="materials-error" message={t(errorMessageKey(data.error))} />
          <Button testId="materials-retry" size="sm" variant="secondary" onClick={() => void data.refetch()}>
            {t('materials.prerequisite.retry')}
          </Button>
        </div>
      )}
      {overview && data.isError && (
        // The refresh failed: the last read stays on screen.
        <p data-testid="materials-stale" role="status" className="text-caption text-fg-muted">
          {t('materials.stale')}
        </p>
      )}
      {overview && (
        <WithTimeZone testId="materials">{(timeZone) => <SupportsBody classId={classId} overview={overview} readOnly={readOnly} timeZone={timeZone} />}</WithTimeZone>
      )}
    </section>
  )
}

/** The shape of the screen while the (sometimes slow) overview loads: no layout shift when it lands. */
function MaterialsSkeleton() {
  return (
    <div data-testid="materials-loading" aria-hidden="true" className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_20rem]">
      <Skeleton testId="materials-loading-progress" className="h-40 rounded-2xl xl:col-start-2 xl:row-start-1" />
      <div data-testid="materials-loading-list" className="flex flex-col gap-3 xl:col-start-1 xl:row-span-3 xl:row-start-1">
        <Skeleton testId="materials-loading-filters" className="h-10 w-72 max-w-full rounded-xl" />
        {[0, 1, 2].map((i) => (
          <Skeleton key={i} testId={`materials-loading-section-${i}`} className="h-44 rounded-2xl" />
        ))}
      </div>
    </div>
  )
}

interface Ctx {
  classId: string
  students: number
  readOnly: boolean
  timeZone: string
  phone: boolean
  prerequisitesFor: ReturnType<typeof prerequisitesOf>
  panelOpen: Set<string>
  itemsOpen: Set<string>
  toggle: (set: 'panel' | 'items', id: string) => void
  openSheet: (id: string) => void
  askBulk: (target: BulkTarget) => void
}

const matches = (n: SupportsNode, filter: Filter) => filter === 'all' || n.state === filter

function SupportsBody({ classId, overview, readOnly, timeZone }: { classId: string; overview: SupportsOverview; readOnly: boolean; timeZone: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const phone = useIsPhone()
  const { sections, counts, students } = overview
  const [filter, setFilter] = useState<Filter>('all')
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [panelOpen, setPanelOpen] = useState<Set<string>>(new Set())
  const [itemsOpen, setItemsOpen] = useState<Set<string>>(new Set())
  const [sheetId, setSheetId] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<BulkTarget | null>(null)
  const prerequisitesFor = useMemo(() => prerequisitesOf(sections), [sections])
  const flip = (set: Set<string>, id: string) => {
    const next = new Set(set)
    if (!next.delete(id)) next.add(id)
    return next
  }
  const bulk = useMutation({
    mutationFn: (target: BulkTarget) => bulkRelease(qc, classId, target.mode, target.node?.id),
    onSuccess: (out, target) => {
      setConfirm(null)
      setSheetId(null)
      toast.push(
        out.changed === 0
          ? { kind: 'info', message: t('materials.bulk.unchanged') }
          : { kind: 'success', message: t(target.mode === 'visible' ? 'materials.bulk.shown' : 'materials.bulk.hidden', { count: out.changed }) },
      )
    },
  })
  const notify = useMutation({
    mutationFn: (on: boolean) => setNotifyOnRelease(qc, classId, on),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, RELEASE_ERRORS)) }),
  })
  const ctx: Ctx = {
    classId,
    students,
    readOnly,
    timeZone,
    phone,
    prerequisitesFor,
    panelOpen,
    itemsOpen,
    toggle: (set, id) => (set === 'panel' ? setPanelOpen((s) => flip(s, id)) : setItemsOpen((s) => flip(s, id))),
    openSheet: setSheetId,
    askBulk: (target) => {
      bulk.reset()
      setConfirm(target)
    },
  }
  const total = counts.visible + counts.scheduled + counts.hidden + counts.after_item
  const filters = [
    { value: 'all', label: t('materials.filter.all') },
    { value: 'visible', label: t('materials.filter.visible'), count: { text: String(counts.visible), label: t('materials.filter.count', { count: counts.visible }) } },
    { value: 'scheduled', label: t('materials.filter.scheduled'), count: { text: String(counts.scheduled), label: t('materials.filter.count', { count: counts.scheduled }) } },
    ...(counts.after_item > 0 ? [{ value: 'after_item', label: t('materials.filter.afterItem'), count: { text: String(counts.after_item), label: t('materials.filter.count', { count: counts.after_item }) } }] : []),
    { value: 'hidden', label: t('materials.filter.hidden'), count: { text: String(counts.hidden), label: t('materials.filter.count', { count: counts.hidden }) } },
  ]
  const visibleSections = sections
    .map((s, index) => ({ s, index, chapters: (s.chapters ?? []).filter((c) => matches(c, filter)) }))
    .filter((x) => matches(x.s, filter) || x.chapters.length > 0)
  const sheetNode = sheetId ? findNode(sections, sheetId) : null
  const showNotFinished = counts.visible > 0 && overview.not_finished.count > 0
  const bulkButtons = (
    <>
      <Button testId="materials-show-all" size={phone ? 'lg' : 'sm'} variant="secondary" disabled={readOnly || sections.length === 0} onClick={() => ctx.askBulk({ mode: 'visible', node: null })} className="flex-1">
        <Icon testId="materials-show-all-icon" name="eye" size={16} />
        {t('materials.bulk.showAll')}
      </Button>
      <Button testId="materials-hide-all" size={phone ? 'lg' : 'sm'} variant="secondary" disabled={readOnly || sections.length === 0} onClick={() => ctx.askBulk({ mode: 'hidden', node: null })} className="flex-1">
        <Icon testId="materials-hide-all-icon" name="eyeOff" size={16} />
        {t('materials.bulk.hideAll')}
      </Button>
    </>
  )
  return (
    <>
      <div data-testid="materials-layout" className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_20rem] xl:grid-rows-[auto_1fr]">
        <ProgressCard overview={overview} className="xl:col-start-2 xl:row-start-1" />
        <div data-testid="materials-main" className="flex min-w-0 flex-col gap-3 xl:col-start-1 xl:row-span-2 xl:row-start-1">
          {sections.length === 0 ? (
            <EmptyState testId="materials-empty" icon="folder" title={t('materials.empty')} />
          ) : (
            <>
              <div data-testid="materials-toolbar" className="flex flex-wrap items-center justify-between gap-2">
                <div data-testid="materials-filters-scroll" className="max-w-full overflow-x-auto">
                  <SegmentedControl testId="materials-filters" label={t('materials.filter.label')} options={filters} value={filter} onChange={(v) => setFilter(v as Filter)} />
                </div>
                {!phone && (
                  <Button
                    testId="materials-toggle-all"
                    size="sm"
                    variant="ghost"
                    onClick={() => setCollapsed(collapsed.size === 0 ? new Set(sections.map((s) => s.id)) : new Set())}
                  >
                    {t(collapsed.size === 0 ? 'materials.collapseAll' : 'materials.expandAll')}
                  </Button>
                )}
              </div>
              {visibleSections.length === 0 ? (
                <EmptyState testId="materials-filter-empty" icon="folder" title={t('materials.filter.empty')} />
              ) : (
                <ol data-testid="materials-sections" className="flex flex-col gap-3">
                  {visibleSections.map(({ s, index, chapters }) => (
                    <li key={s.id} data-testid={`materials-section-${s.id}`}>
                      <Card testId={`materials-section-${s.id}-card`} variant="section" padding="none" className="overflow-hidden">
                        <NodeRow ctx={ctx} node={s} parent={null} index={index + 1} expanded={!collapsed.has(s.id)} onExpand={() => setCollapsed((c) => flip(c, s.id))} />
                        {(phone || !collapsed.has(s.id)) && chapters.length > 0 && (
                          <ol data-testid={`materials-chapters-${s.id}`} className="flex flex-col divide-y divide-border border-t border-border">
                            {chapters.map((c) => (
                              <li key={c.id} data-testid={`materials-chapter-${c.id}`} className={cn(!c.visible && 'bg-surface-subtle/40')}>
                                <NodeRow ctx={ctx} node={c} parent={s} />
                              </li>
                            ))}
                          </ol>
                        )}
                      </Card>
                    </li>
                  ))}
                </ol>
              )}
              {total > 0 && <p data-testid="materials-legend" className="text-caption text-fg-muted">{t('materials.legend')}</p>}
            </>
          )}
        </div>
        <div data-testid="materials-aside" className="flex flex-col gap-4 xl:col-start-2 xl:row-start-2">
        <Card testId="materials-publication" as="section" aria-labelledby="materials-publication-title" className="flex flex-col gap-3">
          <CardHeader testId="materials-publication-head" titleId="materials-publication-title" title={t('materials.publication.title')} />
          <Switch
            testId="materials-notify"
            label={t('materials.notify.label')}
            hint={t('materials.notify.hint')}
            checked={notify.isPending ? notify.variables : overview.notify_on_release}
            disabled={readOnly || notify.isPending}
            onChange={(e) => notify.mutate(e.target.checked)}
          />
          {!phone && (
            <div data-testid="materials-bulk" className="flex gap-2">
              {bulkButtons}
            </div>
          )}
        </Card>
        {showNotFinished && (
          <div data-testid="materials-not-finished-slot" className="min-h-40">
            <Suspense fallback={<Skeleton testId="materials-not-finished-loading-card" className="h-40 rounded-2xl" />}>
              <NotFinishedCard classId={classId} count={overview.not_finished.count} />
            </Suspense>
          </div>
        )}
        </div>
      </div>
      {phone && sections.length > 0 && (
        <StickyActionBar testId="materials-bulk" label={t('materials.publication.title')} className="-mx-4 -mb-4">
          {bulkButtons}
        </StickyActionBar>
      )}
      {sheetNode && (
        <Suspense fallback={null}>
          <SupportsSheet
            classId={classId}
            node={sheetNode.node}
            parent={sheetNode.parent}
            students={students}
            timeZone={timeZone}
            readOnly={readOnly}
            prerequisites={prerequisitesFor(sheetNode.node.id)}
            onBulk={(mode) => ctx.askBulk({ mode, node: sheetNode.node })}
            onClose={() => setSheetId(null)}
          />
        </Suspense>
      )}
      <BulkConfirm
        target={confirm}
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

function findNode(sections: SupportsNode[], id: string): { node: SupportsNode; parent: SupportsNode | null } | null {
  for (const s of sections) {
    if (s.id === id) return { node: s, parent: null }
    const c = s.chapters?.find((x) => x.id === id)
    if (c) return { node: c, parent: s }
  }
  return null
}

function ProgressCard({ overview, className }: { overview: SupportsOverview; className?: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { progress, students } = overview
  return (
    <Card testId="materials-progress" as="section" aria-labelledby="materials-progress-title" className={cn('flex flex-col gap-2', className)}>
      <CardHeader testId="materials-progress-head" titleId="materials-progress-title" title={t('materials.progressCard.title')} />
      {progress.percent === null ? (
        <p data-testid="materials-progress-none" className="text-body-sm text-fg-muted">
          {t(progress.visible_items === 0 ? 'materials.progressCard.nothingVisible' : 'materials.progressCard.noStudents')}
        </p>
      ) : (
        <>
          <p data-testid="materials-progress-percent" className="font-display text-title-1-m tabular-nums md:text-display">
            {fmt.number(progress.percent)}
            <span data-testid="materials-progress-percent-sign" className="ms-1 text-body text-fg-muted md:text-title-3">%</span>
          </p>
          <ProgressBar testId="materials-progress-bar" value={progress.percent} label={t('materials.progressCard.title')} valueText={`${fmt.number(progress.percent)} %`} />
          <p data-testid="materials-progress-detail" className="text-body-sm text-fg-secondary">
            {t('materials.progressCard.detail', { done: progress.done, possible: progress.possible, items: progress.visible_items, students })}
          </p>
        </>
      )}
      {progress.last_activity_at && (
        <p data-testid="materials-progress-last" className="text-caption text-fg-muted">
          {t('materials.progressCard.last', { when: fmt.relative(progress.last_activity_at) })}
        </p>
      )}
      <p data-testid="materials-progress-hint" className="text-caption text-fg-muted">
        {t('materials.progress.hint')}
      </p>
    </Card>
  )
}

/** One section header or chapter row: its state, completion, and release actions. */
function NodeRow({ ctx, node, parent, index, expanded, onExpand }: { ctx: Ctx; node: SupportsNode; parent: SupportsNode | null; index?: number; expanded?: boolean; onExpand?: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `materials-node-${node.id}`
  const isSection = parent === null
  const status = nodeStatus(node, parent, t, fmt)
  const rule = nodeRule(node, t, fmt)
  const completed = isSection ? (node.subtree_completed_students ?? node.completed_students) : node.completed_students
  const showPanel = ctx.panelOpen.has(node.id)
  const showItems = ctx.itemsOpen.has(node.id)
  const kinds = kindCounts(node)
  return (
    <div data-testid={id} className={cn('flex flex-col gap-2 px-4 py-3', isSection && 'bg-surface-subtle/50 md:px-5', !isSection && 'md:ps-14')}>
      <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {isSection && (
          <span data-testid={`${id}-index`} aria-hidden="true" className="flex size-7 shrink-0 items-center justify-center rounded-lg bg-inverse font-display text-caption text-inverse-fg">
            {index}
          </span>
        )}
        <div data-testid={`${id}-main`} className="flex min-w-[9rem] flex-1 flex-col">
          <span data-testid={`${id}-title`} dir="auto" className={cn('min-w-0 break-words font-semibold', isSection ? 'text-heading' : 'text-body')}>
            {node.title}
          </span>
          <span data-testid={`${id}-items`} className="text-caption text-fg-muted">
            {isSection
              ? [t('materials.meta.chapters', { count: node.chapters?.length ?? 0 }), t('materials.meta.items', { count: node.items.length })].join(' · ')
              : t('materials.meta.items', { count: node.items.length })}
            {completed !== null && (
              <span data-testid={`${id}-completed-phone`} className="md:hidden">
                {' · '}
                {t('materials.progress.done', { done: completed, total: ctx.students })}
              </span>
            )}
          </span>
        </div>
        {!ctx.phone && kinds.length > 0 && (
          <span data-testid={`${id}-kinds`} className="flex items-center gap-2 text-caption text-fg-muted">
            {kinds.map(([kind, n]) => (
              <span key={kind} data-testid={`${id}-kind-${kind}`} className="inline-flex items-center gap-1 tabular-nums">
                <Icon testId={`${id}-kind-${kind}-icon`} name={KIND_ICON[kind] ?? 'file'} size={13} />
                {n}
              </span>
            ))}
          </span>
        )}
        <Badge testId={`${id}-status`} tone={status.tone}>
          {status.text}
        </Badge>
        {!ctx.phone && node.done_pct !== null && completed !== null && (
          <span data-testid={`${id}-completion`} className="flex w-44 shrink-0 items-center gap-2">
            <ProgressBar testId={`${id}-bar`} value={node.done_pct} label={t('materials.progressCard.title')} valueText={`${fmt.number(node.done_pct)} %`} tone={node.visible ? 'success' : 'accent-muted'} />
            <span data-testid={`${id}-completed`} className="shrink-0 text-caption text-fg-muted tabular-nums">
              {t('materials.progress.done', { done: completed, total: ctx.students })}
            </span>
          </span>
        )}
        {ctx.phone ? (
          <IconButton testId={`${id}-more`} icon="more" size="lg" label={t('materials.actions', { title: node.title })} onClick={() => ctx.openSheet(node.id)} />
        ) : (
          <span data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-1">
            {node.items.length > 0 && (
              <Button testId={`${id}-items-toggle`} size="sm" variant="ghost" aria-expanded={showItems} aria-controls={`${id}-progress`} onClick={() => ctx.toggle('items', node.id)}>
                {t('items.toggle', { count: node.items.length })}
                <Icon testId={`${id}-items-toggle-icon`} name={showItems ? 'chevronUp' : 'chevronDown'} size={14} />
              </Button>
            )}
            <Button testId={`${id}-edit`} size="sm" variant="secondary" aria-expanded={showPanel} aria-controls={`${id}-panel`} onClick={() => ctx.toggle('panel', node.id)}>
              {t('materials.edit')}
            </Button>
            {isSection && onExpand && (
              <IconButton testId={`${id}-toggle`} icon={expanded ? 'chevronUp' : 'chevronDown'} label={t(expanded ? 'materials.collapse' : 'materials.expand', { title: node.title })} aria-expanded={expanded} onClick={onExpand} />
            )}
          </span>
        )}
      </div>
      {node.held_by_section && (
        <p data-testid={`${id}-held`} className="text-caption text-warning-fg">
          {t('materials.heldBySection')}
        </p>
      )}
      {rule && (
        <p data-testid={`${id}-rule`} dir="auto" className="text-body-sm text-fg-muted">
          {rule}
        </p>
      )}
      {!ctx.phone && showPanel && (
        <NodePanel
          classId={ctx.classId}
          node={node}
          timeZone={ctx.timeZone}
          readOnly={ctx.readOnly}
          prerequisites={ctx.prerequisitesFor(node.id)}
          isSection={isSection}
          onBulk={(mode) => ctx.askBulk({ mode, node })}
        />
      )}
      {!ctx.phone && showItems && <ItemsList node={node} students={ctx.students} />}
    </div>
  )
}

const KIND_ICON: Record<string, 'file' | 'paperclip' | 'video' | 'link'> = { page: 'file', file: 'paperclip', video: 'video', link: 'link' }

function kindCounts(node: SupportsNode): [string, number][] {
  const m = new Map<string, number>()
  for (const it of node.items) m.set(it.kind, (m.get(it.kind) ?? 0) + 1)
  return [...m.entries()]
}

/** Show all / hide all, with what it does: whole class or one section (or chapter). */
function BulkConfirm({ target, students, notify, pending, error, onConfirm, onClose }: { target: BulkTarget | null; students: number; notify: boolean; pending: boolean; error?: string; onConfirm: () => void; onClose: () => void }) {
  const { t } = useI18n()
  // The last target stays while the dialog closes, so its text does not flicker.
  const [last, setLast] = useState<BulkTarget | null>(null)
  if (target && target !== last) setLast(target)
  const shown = target ?? last
  const show = shown?.mode === 'visible'
  const title = shown ? (shown.node ? t(show ? 'materials.bulk.title.showNode' : 'materials.bulk.title.hideNode', { title: shown.node.title }) : t(show ? 'materials.bulk.showAll' : 'materials.bulk.hideAll')) : ''
  const body = shown ? (shown.node ? t(show ? 'materials.bulk.body.showNode' : 'materials.bulk.body.hideNode', { title: shown.node.title, students }) : t(show ? 'materials.bulk.body.showAll' : 'materials.bulk.body.hideAll', { students })) : ''
  return (
    <Modal
      testId="materials-bulk-confirm"
      open={target !== null}
      onClose={onClose}
      busy={pending}
      title={title}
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
        <p data-testid="materials-bulk-confirm-message">{body}</p>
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
