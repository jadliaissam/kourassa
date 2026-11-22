import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type DragEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { classChatQuery } from '../app/chat-api'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { formatNumber, formatPercent, gradeParts, PLACEHOLDER } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { cn } from '../ui/cn'
import { Avatar } from '../ui/Avatar'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { FilterChip } from '../ui/FilterChip'
import { MenuItem, MenuSeparator } from '../ui/Menu'
import { Pagination } from '../ui/Pagination'
import { ProgressBar, type ProgressTone } from '../ui/ProgressBar'
import { SearchField } from '../ui/SearchField'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Select } from '../ui/Select'
import { SelectionBar } from '../ui/SelectionBar'
import { SkeletonText } from '../ui/Skeleton'
import { Table, type TableColumn } from '../ui/Table'
import { useToast } from '../ui/toast-context'
import { groupsQuery, pendingQuery, type BulkMessageResult, type ClassGroup, type GroupKind } from '../workspace/class-members-api'
import { classPointsQuery, engagementQuery } from '../workspace/engagement-api'
import { riskQuery, type RiskRule } from '../workspace/risk-api'
import { matchesQuery, reviewsQuery } from '../workspace/roster-api'
import {
  awardPoints,
  BULK_MAX,
  BULK_MESSAGE_MAX,
  DRAG_TYPE,
  messageStudents,
  moveStudents,
  muteStudents,
  NO_FILTERS,
  removeStudents,
  STUDENTS_PAGE_SIZE,
  useStudentsList,
  type StudentRow,
  type StudentsFilters,
  type StudentsSort,
} from '../workspace/students-api'
import { JoinQueue } from './JoinQueue'

import { RosterImportModal, RosterList } from './RosterImport'
import { RosterMatches } from './RosterMatches'
import { SnoozeDialog } from './RiskFlags'
import { useLiftSnooze, useRiskWritable } from './risk-hooks'
import { GroupModal, RiskCell, StatusIcon } from './StudentsShared'
import { MessageDialog, MoveDialog, PointsDialog, StudentsSidebar } from './StudentsParts'

// The class's Students tab from 768 px (UX4-T02; artboard Students): the
// groups sidebar, the four views (Inscrits, Demandes, Liste officielle,
// Correspondances), the search and filter chips, the table with its
// selection bar, row menu and pagination. The data comes from
// workspace/students-api.ts. The phone keeps the earlier list (UX4-T07).

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

type View = 'members' | 'requests' | 'roster' | 'matches'
/** An open dialog; `key` is the idempotency key of its action, made once when it opens (a retry or a double click reuses it). */
type Dialog = { kind: 'move' | 'points' | 'message' | 'remove' | 'mute'; ids: string[]; key: string; fromBar: boolean } | null
const openDialog = (kind: NonNullable<Dialog>['kind'], ids: string[], fromBar = false): Dialog => ({ kind, ids, key: crypto.randomUUID(), fromBar })

/** The refusals of the bulk requests, in words of this screen. */
const BULK_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_members: 'students.error.invalidMembers',
  no_recipients: 'students.error.noRecipients',
  class_read_only: 'students.error.readOnly',
  invalid_group: 'students.error.invalidGroup',
  chat_disabled: 'students.error.dmDisabled',
  invalid_note: 'students.error.note',
  invalid_tag: 'students.error.points',
  invalid_value: 'students.error.points',
}

function bulkErrorText(t: TranslateFn, err: unknown): string {
  if (isApiError(err) && err.code === 'rate_limited') return t('chat.error.rateLimited', { seconds: err.retryAfter ?? 10 })
  return t(errorMessageKey(err, BULK_ERRORS))
}

const AVERAGE_KEY = 'kourassa.students.average'

/** Whether the list shows its average column: a per-browser choice, off until turned on (storage may be blocked). */
function readAverage(): boolean {
  try {
    return localStorage.getItem(AVERAGE_KEY) === '1'
  } catch {
    return false
  }
}

const KIND_TONE: Record<GroupKind, BadgeTone> = { cours: 'accent', td: 'success', tp: 'todo' }

const ATTENDANCE_LOW = 70
const attendanceTone = (pct: number): ProgressTone => (pct < ATTENDANCE_LOW ? 'danger' : pct < 80 ? 'warning' : 'success')

export function StudentsDesktop({ classId }: { classId: string }) {
  const { orgId } = classRoute.useParams()
  const { t } = useI18n()
  const fmt = useFormat()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [view, setView] = useState<View>('members')
  const [filters, setFilters] = useState<StudentsFilters>(NO_FILTERS)
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<StudentsSort>({ key: 'name', direction: 'asc' })
  const [showAverage, setShowAverage] = useState(readAverage)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [dialog, setDialog] = useState<Dialog>(null)
  // The row menu's "Mettre en pause" opens the snooze dialog for one flag; "Réactiver" lifts a live snooze.
  const [snoozeFor, setSnoozeFor] = useState<{ id: string; rule: RiskRule } | null>(null)
  const lift = useLiftSnooze(classId)
  const [importing, setImporting] = useState(false)
  const [editing, setEditing] = useState<ClassGroup | 'new' | null>(null)
  const [live, setLive] = useState('')
  const listRef = useRef<HTMLElement>(null)
  // Every student name seen so far, by id: the selection may hold students that are not on the page, and a result names them.
  const seen = useRef(new Map<string, string>())

  // The search applies a moment after typing (the server read of UX4-T01s is per request).
  useEffect(() => {
    const id = setTimeout(() => setFilters((f) => (f.q === search ? f : { ...f, q: search })), 200)
    return () => clearTimeout(id)
  }, [search])

  // Writes are off on an archived class and under impersonation; the mute also needs the class channel writable.
  const writable = useRiskWritable(classId)
  const chat = useQuery(classChatQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const canMute = writable && chat.data?.read_only === ''
  const canWrite = writable

  const groups = useQuery(groupsQuery(classId))
  const engagement = useQuery(engagementQuery(classId))
  const pointsOn = engagement.data?.enabled === true
  const points = useQuery(classPointsQuery(classId, pointsOn))
  const totals = new Map((points.data ?? []).map((p) => [p.member_id, p.total]))
  const risk = useQuery(riskQuery(classId))
  const riskById = new Map((risk.data?.members ?? []).map((r) => [r.member_id, r]))
  const matches = useQuery(matchesQuery(classId))
  const reviews = useQuery(reviewsQuery(classId))
  const matchesToCheck = (matches.data?.matches.length ?? 0) + (reviews.data?.length ?? 0)
  const pending = useQuery(pendingQuery(classId))

  const list = useStudentsList(classId, { filters, sort })
  const counts = list.counts
  const requests = counts?.pending ?? pending.data?.members.length ?? 0
  const riskOn = list.riskEnabled
  const groupList = groups.data ?? []
  const [messageResult, setMessageResult] = useState<(BulkMessageResult & { names: Map<string, string> }) | null>(null)
  useEffect(() => {
    for (const r of list.rows) seen.current.set(r.id, r.display_name)
  }, [list.rows])

  const toggleAverage = () => {
    const next = !showAverage
    setShowAverage(next)
    try {
      localStorage.setItem(AVERAGE_KEY, next ? '1' : '0')
    } catch {
      // storage blocked: the choice lasts for this visit
    }
    // The column is gone, so it cannot stay the sort.
    if (!next && sort.key === 'average') setSort({ key: 'name', direction: 'asc' })
  }
  const narrow = (change: Partial<StudentsFilters>) => {
    setFilters((f) => ({ ...f, ...change }))
  }
  const reset = () => {
    setSearch('')
    narrow({ ...NO_FILTERS })
  }
  const filtered = filters.group !== 'all' || filters.q !== '' || filters.attendanceLow || filters.averageLow || filters.muted || filters.unmatched || filters.atRisk

  const picked = [...selected]
  const tooMany = picked.length > BULK_MAX
  const tooManyForMessage = picked.length > BULK_MESSAGE_MAX

  const announce = (kind: 'success' | 'error', message: string) => {
    toast.push({ kind, message })
    setLive(message)
  }
  /** The students an action reached leave the selection: the whole selection after a bar action, only the row's own id after a removal. */
  const settle = (ids: string[]) =>
    setSelected((cur) => {
      const next = new Set(cur)
      for (const id of ids) next.delete(id)
      return next
    })
  /**
   * Runs one bulk action and settles on the bulk response (the lists read again in the background). A refusal says why
   * and leaves the dialog open (its key is kept: a resend is the same action).
   */
  const run = useMutation({
    mutationFn: ({ job }: { job: () => Promise<unknown>; ok: (r: never) => string }) => job(),
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  const exec = <R,>(job: () => Promise<R>, ok: (r: R) => string, scope: { ids: string[]; clear: boolean; removal?: boolean }) =>
    run.mutate(
      { job, ok: ok as (r: never) => string },
      {
        onSuccess: (r) => {
          announce('success', ok(r as R))
          if (scope.clear) settle(scope.ids)
          setDialog(null)
          // A removed row had the focus: it goes to the list.
          if (scope.removal) setTimeout(() => listRef.current?.focus(), 0)
        },
      },
    )
  const inDialog = (d: NonNullable<Dialog>) => ({ ids: d.ids, clear: d.fromBar || d.kind === 'remove', removal: d.kind === 'remove' })

  const move = (ids: string[], to: { group: ClassGroup } | { leave: GroupKind }, scope: { ids: string[]; clear: boolean }) =>
    exec(
      () => moveStudents(queryClient, classId, ids, to),
      (n) => t('students.moved', { count: n }),
      scope,
    )
  const muteOne = useMutation({
    mutationFn: ({ row, muted }: { row: StudentRow; muted: boolean }) => muteStudents(queryClient, classId, [row.id], muted),
    onSuccess: (_n, { row, muted }) => announce('success', t(muted ? 'chat.mute.done' : 'chat.mute.undone', { name: row.display_name })),
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  const send = useMutation({
    mutationFn: ({ ids, body, key }: { ids: string[]; body: string; key: string }) => messageStudents(queryClient, classId, ids, body, key),
    onSuccess: (r, { ids }) => {
      if (dialog?.fromBar) settle(ids)
      if (r.skipped.length === 0) {
        announce('success', t('students.bulk.messaged', { count: r.sent + r.already }))
        setDialog(null)
      } else {
        setMessageResult({ ...r, names: new Map(seen.current) })
        setLive(t('students.bulk.messageResult', { sent: t('students.bulk.sent', { count: r.sent + r.already }), skipped: t('students.bulk.skipped', { count: r.skipped.length }) }))
      }
    },
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })

  const dmOff = chat.data
    ? !chat.data.dm_enabled
      ? t('chat.dm.offNotice')
      : chat.data.read_only === 'class_archived'
        ? t('chat.readOnly.archived')
        : chat.data.read_only !== ''
          ? t('chat.readOnly.class')
          : impersonating
            ? t('chat.readOnly.impersonation')
            : null
    : null

  const onDragStart = (e: DragEvent, id: string) => {
    const ids = selected.has(id) ? [...selected] : [id]
    e.dataTransfer.setData(DRAG_TYPE, JSON.stringify(ids))
    e.dataTransfer.effectAllowed = 'move'
  }

  const columns = tableColumns({ showAverage, t, fmt, orgId, classId, pointsOn, totals, writable: canWrite, riskById, onDragStart, groups: groupList })
  const dialogIds = dialog?.ids ?? []
  const summary = [
    t('students.summary.enrolled', { count: counts?.all ?? 0 }),
    requests > 0 ? t('students.summary.pending', { count: requests }) : null,
    matchesToCheck > 0 ? t('students.summary.matches', { count: matchesToCheck }) : null,
  ].filter(Boolean)

  const bar =
    picked.length > 0 ? (
      <SelectionBar testId="students-bulk" countText={t('students.bulk.selected', { count: picked.length })} clearLabel={t('students.bulk.clear')} onClear={() => setSelected(new Set())}>
        <Button testId="students-bulk-move" variant="on-dark" size="sm" icon="swap" disabled={!canWrite || tooMany} onClick={() => setDialog(openDialog('move', picked, true))}>
          {t('students.bulk.addToGroup')}
        </Button>
        <Button testId="students-bulk-message" variant="on-dark" size="sm" icon="lock" disabled={!canWrite || tooManyForMessage} onClick={() => setDialog(openDialog('message', picked, true))}>
          {t('students.bulk.message')}
        </Button>
        <Button testId="students-bulk-points" variant="on-dark" size="sm" icon="star" disabled={!canWrite || tooMany} onClick={() => setDialog(openDialog('points', picked, true))}>
          {t('students.bulk.points')}
        </Button>
        <Button testId="students-bulk-mute" variant="on-dark" size="sm" icon="volumeOff" disabled={!canMute || tooMany} onClick={() => setDialog(openDialog('mute', picked, true))}>
          {t('students.bulk.mute')}
        </Button>
        <Button testId="students-bulk-remove" variant="on-dark-danger" size="sm" icon="trash" disabled={!canWrite || tooMany} onClick={() => setDialog(openDialog('remove', picked, true))}>
          {t('students.bulk.remove')}
        </Button>
        {tooManyForMessage && (
          <span data-testid="students-bulk-limit" role="status" className="text-caption text-inverse-fg/80">
            {t('students.bulk.tooMany', { max: tooMany ? BULK_MAX : BULK_MESSAGE_MAX })}
          </span>
        )}
      </SelectionBar>
    ) : undefined

  return (
    <div data-testid="students" className="flex flex-col gap-5">
      <p data-testid="students-live" role="status" aria-live="polite" className="sr-only">
        {live}
      </p>
      <div data-testid="students-header" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="students-heading">
          <h2 data-testid="students-title" className="text-display text-fg">
            {t('students.title')}
          </h2>
          <p data-testid="students-summary" className="mt-1 text-body text-fg-muted">
            {summary.join(' · ')}
          </p>
        </div>
        <Button testId="students-import" icon="upload" disabled={!canWrite} onClick={() => setImporting(true)}>
          {t('roster.import')}
        </Button>
      </div>
      <RosterImportModal classId={classId} open={importing} onClose={() => setImporting(false)} onOpenMatches={() => setView('matches')} />
      {snoozeFor && (
        <SnoozeDialog
          classId={classId}
          memberId={snoozeFor.id}
          name={list.rows.find((r) => r.id === snoozeFor.id)?.display_name ?? ''}
          rule={snoozeFor.rule}
          prefix={`students-risk-${snoozeFor.id}-flag-${snoozeFor.rule}`}
          onClose={() => setSnoozeFor(null)}
        />
      )}
      <GroupModal
        key={editing === null ? 'closed' : editing === 'new' ? 'new' : editing.id}
        classId={classId}
        group={editing}
        onClose={() => setEditing(null)}
        onDeleted={(id) => {
          if (filters.group === id) narrow({ group: 'all' })
        }}
      />

      <div data-testid="students-layout" className="grid items-start gap-5 lg:grid-cols-[16.25rem_minmax(0,1fr)]">
        <StudentsSidebar
          groups={groupList}
          loading={groups.isPending}
          counts={counts}
          group={filters.group}
          onGroup={(g) => narrow({ group: filters.group === g ? 'all' : g })}
          muted={filters.muted}
          onMuted={() => narrow({ muted: !filters.muted })}
          writable={canWrite}
          onNew={() => setEditing('new')}
          onEdit={setEditing}
          onDropStudents={(ids, group) => move(ids, { group }, { ids, clear: selected.has(ids[0]!) })}
        />
        <section ref={listRef} tabIndex={-1} data-testid="students-list" aria-label={t('students.listLabel')} className="flex min-w-0 flex-col gap-3.5 focus:outline-hidden">
          <div data-testid="students-toolbar" className="flex flex-wrap items-center justify-between gap-3">
            <SegmentedControl
              testId="students-view"
              label={t('students.views')}
              semantics="tabs"
              value={view}
              onChange={(v) => setView(v as View)}
              options={[
                { value: 'members', label: t('students.view.members'), count: { text: String(counts?.all ?? 0), label: t('students.summary.enrolled', { count: counts?.all ?? 0 }) } },
                { value: 'requests', label: t('students.view.requests'), count: requests > 0 ? { text: String(requests), label: t('students.summary.pending', { count: requests }), tone: 'alert' } : undefined },
                { value: 'roster', label: t('students.view.roster') },
                {
                  value: 'matches',
                  label: t('students.view.matches'),
                  count: matchesToCheck > 0 ? { text: String(matchesToCheck), label: t('students.summary.matches', { count: matchesToCheck }), tone: 'alert' } : undefined,
                },
              ]}
            />
            {view === 'members' && (
              <SearchField
                testId="students-search"
                label={t('students.search.label')}
                placeholder={t('students.search.placeholder')}
                clearLabel={t('students.search.clear')}
                variant="bordered"
                size="lg"
                value={search}
                onChange={setSearch}
                className="w-full sm:w-72"
              />
            )}
          </div>

          {view === 'roster' ? (
            <RosterList classId={classId} />
          ) : view === 'matches' ? (
            <RosterMatches classId={classId} />
          ) : view === 'requests' ? (
            <div data-testid="students-requests" className="flex flex-col gap-3">
              {requests === 0 && pending.isSuccess ? (
                <div data-testid="students-requests-empty-card" className="rounded-3xl border border-border bg-surface">
                  <EmptyState testId="students-requests-empty" icon="inbox" title={t('students.requests.empty')} description={t('students.requests.emptyHint')} />
                </div>
              ) : (
                <JoinQueue classId={classId} readOnly={!canWrite} />
              )}
            </div>
          ) : (
            <>
              {list.capped && (
                <p data-testid="students-capped" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
                  {t('students.capped')}
                </p>
              )}
              <div data-testid="students-chips" role="group" aria-label={t('students.filter')} className="flex flex-wrap items-center gap-2">
                <Select
                  testId="students-group-filter"
                  variant="chip"
                  label={t('students.groupFilter.label')}
                  value={filters.group.startsWith('no-kind:') ? 'all' : filters.group}
                  onChange={(e) => narrow({ group: e.target.value })}
                  options={[
                    { value: 'all', label: t('students.groupFilter.all') },
                    ...groupList.map((g) => ({ value: g.id, label: t('students.groupFilter.one', { name: g.name }) })),
                  ]}
                />
                <FilterChip testId="students-chip-attendance" pressed={filters.attendanceLow} count={counts?.low_attendance ?? 0} onClick={() => narrow({ attendanceLow: !filters.attendanceLow })}>
                  {t('students.chip.attendance')}
                </FilterChip>
                <FilterChip testId="students-chip-average" pressed={filters.averageLow} count={counts?.low_average ?? 0} onClick={() => narrow({ averageLow: !filters.averageLow })}>
                  {t('students.chip.average')}
                </FilterChip>
                <FilterChip testId="students-chip-muted" pressed={filters.muted} count={counts?.muted ?? 0} onClick={() => narrow({ muted: !filters.muted })}>
                  {t('students.chip.muted')}
                </FilterChip>
                {list.hasOfficialList && (
                  <FilterChip testId="students-chip-unmatched" pressed={filters.unmatched} count={counts?.unmatched ?? 0} onClick={() => narrow({ unmatched: !filters.unmatched })}>
                    {t('students.chip.unmatched')}
                  </FilterChip>
                )}
                <FilterChip testId="students-toggle-average" pressed={showAverage} onClick={toggleAverage}>
                  {t('students.toggle.average')}
                </FilterChip>
                {riskOn && (
                  <FilterChip testId="students-filter-risk" pressed={filters.atRisk} count={counts?.flagged ?? 0} onClick={() => narrow({ atRisk: !filters.atRisk })}>
                    {t('risk.filter')}
                  </FilterChip>
                )}
              </div>
              {list.isPending ? (
                <SkeletonText testId="students-loading" lines={5} />
              ) : list.isError ? (
                <div data-testid="students-error-card" className="flex flex-col items-start gap-3">
                  <FormError testId="students-error" message={t(errorMessageKey(list.error))} />
                  <Button testId="students-retry" variant="secondary" size="sm" onClick={list.refetch}>
                    {t('students.retry')}
                  </Button>
                </div>
              ) : (
                <Table<StudentRow>
                  testId="students-table"
                  caption={t('students.title')}
                  density="lg"
                  rows={list.rows}
                  rowKey={(r) => r.id}
                  columns={columns}
                  sort={sort}
                  onSortChange={(s) => {
                    setSort(s as StudentsSort)
                                  }}
                  selection={{
                    selected,
                    onChange: setSelected,
                    rowLabel: (r) => t('students.select', { name: r.display_name }),
                    allLabel: t('students.selectAll'),
                  }}
                  rowActions={{
                    header: t('students.col.actions'),
                    label: (r) => t('students.rowActions', { name: r.display_name }),
                    items: (r, close) => (
                      <>
                        <MenuItem
                          testId={`students-menu-profile-${r.id}`}
                          icon="users"
                          close={close}
                          onSelect={() => void navigate({ to: '/workspace/$orgId/classes/$classId/students/$memberId', params: { orgId, classId, memberId: r.id } })}
                        >
                          {t('students.menu.profile')}
                        </MenuItem>
                        {canWrite && (
                          <>
                            <MenuItem testId={`students-menu-message-${r.id}`} icon="lock" close={close} onSelect={() => setDialog(openDialog('message', [r.id]))}>
                              {t('students.menu.message')}
                            </MenuItem>
                            <MenuItem testId={`students-menu-move-${r.id}`} icon="swap" close={close} onSelect={() => setDialog(openDialog('move', [r.id]))}>
                              {t('students.menu.move')}
                            </MenuItem>
                            <MenuItem testId={`students-menu-points-${r.id}`} icon="star" close={close} onSelect={() => setDialog(openDialog('points', [r.id]))}>
                              {t('students.menu.points')}
                            </MenuItem>
                            {writable && (riskById.get(r.id)?.flags.length || riskById.get(r.id)?.snoozed.length) ? (
                              <>
                                <MenuSeparator testId={`students-menu-risk-separator-${r.id}`} />
                                {riskById.get(r.id)!.flags.map((f) => (
                                  <MenuItem key={f.rule} testId={`students-menu-snooze-${r.id}-${f.rule}`} icon="clock" close={close} onSelect={() => setSnoozeFor({ id: r.id, rule: f.rule })}>
                                    {t('students.menu.snooze', { rule: t(`risk.rule.${f.rule}`) })}
                                  </MenuItem>
                                ))}
                                {riskById.get(r.id)!.snoozed.map((sn) => (
                                  <MenuItem key={sn.rule} testId={`students-menu-lift-${r.id}-${sn.rule}`} icon="refresh" close={close} onSelect={() => lift.mutate({ memberId: r.id, rule: sn.rule })}>
                                    {t('students.menu.lift', { rule: t(`risk.rule.${sn.rule}`) })}
                                  </MenuItem>
                                ))}
                              </>
                            ) : null}
                            <MenuSeparator testId={`students-menu-separator-${r.id}`} />
                            {canMute && (
                              <MenuItem testId={`students-mute-${r.id}`} icon="volumeOff" close={close} onSelect={() => muteOne.mutate({ row: r, muted: !r.muted })}>
                                {r.muted ? t('students.menu.unmute') : t('students.menu.mute')}
                              </MenuItem>
                            )}
                            <MenuItem testId={`students-menu-remove-${r.id}`} icon="trash" tone="danger" close={close} onSelect={() => setDialog(openDialog('remove', [r.id]))}>
                              {t('students.menu.remove')}
                            </MenuItem>
                          </>
                        )}
                      </>
                    ),
                  }}
                  toolbar={bar}
                  footer={<Pagination testId="students-pagination" page={list.page} pageSize={STUDENTS_PAGE_SIZE} total={list.total} onPageChange={list.goTo} />}
                  tableClassName="min-w-176"
                  empty={
                    <EmptyState
                      testId="students-empty"
                      icon="me"
                      title={filtered ? t('students.emptyFilter') : t('students.empty')}
                      description={filtered ? undefined : t('students.emptyHint')}
                      action={
                        filtered ? (
                          <Button testId="students-empty-reset" variant="secondary" size="sm" onClick={reset}>
                            {t('students.resetFilters')}
                          </Button>
                        ) : undefined
                      }
                    />
                  }
                />
              )}
            </>
          )}
        </section>
      </div>

      {dialog?.kind === 'move' && (
        <MoveDialog open count={dialogIds.length} groups={groupList} pending={run.isPending} onClose={() => setDialog(null)} onApply={(to) => move(dialogIds, to, inDialog(dialog))} />
      )}
      {dialog?.kind === 'points' && (
        <PointsDialog
          open
          count={dialogIds.length}
          pending={run.isPending}
          onClose={() => setDialog(null)}
          onApply={(value, note) =>
            exec(
              () => awardPoints(queryClient, classId, dialogIds, value, note, dialog.key),
              (n) => t('students.bulk.pointsDone', { count: n }),
              inDialog(dialog),
            )
          }
        />
      )}
      {dialog?.kind === 'message' && (
        <MessageDialog
          open
          count={dialogIds.length}
          pending={send.isPending}
          offReason={dmOff}
          result={messageResult}
          onClose={() => {
            setDialog(null)
            setMessageResult(null)
          }}
          onSend={(body) => send.mutate({ ids: dialogIds, body, key: dialog.key })}
        />
      )}
      <ConfirmModal
        testId="students-remove-confirm"
        open={dialog?.kind === 'remove'}
        title={t('students.confirm.removeTitle', { count: dialogIds.length })}
        body={t('students.removeBody')}
        confirmLabel={t('students.remove')}
        pending={run.isPending}
        onConfirm={() =>
          exec(
            () => removeStudents(queryClient, classId, dialogIds),
            (n) => t('students.bulk.removed', { count: n }),
            dialog ? inDialog(dialog) : { ids: [], clear: false },
          )
        }
        onClose={() => setDialog(null)}
      />
      <ConfirmModal
        testId="students-mute-confirm"
        open={dialog?.kind === 'mute'}
        title={t('students.confirm.muteTitle', { count: dialogIds.length })}
        body={t('students.confirm.muteBody', { count: dialogIds.length })}
        confirmLabel={t('students.mute')}
        pending={run.isPending}
        onConfirm={() =>
          exec(
            () => muteStudents(queryClient, classId, dialogIds, true),
            (n) => t('students.bulk.muted', { count: n }),
            dialog ? inDialog(dialog) : { ids: [], clear: false },
          )
        }
        onClose={() => setDialog(null)}
      />
    </div>
  )
}

function tableColumns({
  showAverage,
  t,
  fmt,
  orgId,
  classId,
  pointsOn,
  totals,
  writable,
  riskById,
  onDragStart,
  groups,
}: {
  showAverage: boolean
  t: TranslateFn
  fmt: ReturnType<typeof useFormat>
  orgId: string
  classId: string
  pointsOn: boolean
  totals: Map<string, number> | undefined
  writable: boolean
  riskById: Map<string, import('../workspace/risk-api').MemberRisk>
  onDragStart: (e: DragEvent, id: string) => void
  groups: ClassGroup[]
}): TableColumn<StudentRow>[] {
  const hasKind = (k: GroupKind) => groups.some((g) => g.kind === k)
  const columns: TableColumn<StudentRow>[] = [
    {
      key: 'name',
      header: t('students.name'),
      sortable: true,
      cell: (r) => (
        <div data-testid={`students-person-${r.id}`} draggable={writable} onDragStart={(e) => onDragStart(e, r.id)} className="flex min-w-0 flex-col py-1">
          <div data-testid={`students-identity-${r.id}`} className="flex min-w-0 items-center gap-3">
            <Avatar testId={`students-avatar-${r.id}`} name={r.display_name} toneKey={r.id} size={36} />
            <div data-testid={`students-identity-text-${r.id}`} className="flex min-w-0 flex-col">
              <Link
                data-testid={`students-name-${r.id}`}
                to="/workspace/$orgId/classes/$classId/students/$memberId"
                params={{ orgId, classId, memberId: r.id }}
                className="truncate text-body font-semibold text-fg hover:text-accent"
              >
                {r.display_name}
              </Link>
            </div>
            <div data-testid={`students-risk-wrap-${r.id}`} className="ms-auto shrink-0 empty:hidden">
              <RiskCell member={r} risk={riskById.get(r.id)} />
            </div>
          </div>
        </div>
      ),
    },
    {
      key: 'groups',
      header: t('students.groups'),
      cell: (r) =>
        r.groups.length === 0 ? (
          <span data-testid={`students-groups-${r.id}`} className="text-caption text-fg-muted">
            {t('students.unassigned')}
          </span>
        ) : (
          <span data-testid={`students-groups-${r.id}`} className="flex flex-wrap gap-1">
            {r.groups.map((g) => (
              <Badge key={g.id} testId={`students-chip-${r.id}-${g.id}`} shape="tag" tone={KIND_TONE[g.kind]}>
                {g.name}
              </Badge>
            ))}
          </span>
        ),
    },
    {
      key: 'attendance',
      header: t('students.col.attendance'),
      sortable: true,
      widthClassName: 'w-40',
      cell: (r) =>
        r.attendance.rate === null ? (
          <span data-testid={`students-attendance-${r.id}`} className="text-fg-muted">
            {PLACEHOLDER}
          </span>
        ) : (
          <div data-testid={`students-attendance-${r.id}`} className="flex items-center gap-2.5">
            <span data-testid={`students-attendance-${r.id}-value`} className={r.attendance.rate < ATTENDANCE_LOW ? 'font-semibold text-danger-fg' : 'font-semibold'}>
              {formatPercent(fmt, r.attendance.rate, 1)}
            </span>
            <ProgressBar testId={`students-attendance-${r.id}-bar`} value={r.attendance.rate} tone={attendanceTone(r.attendance.rate)} label={t('students.attendanceBar', { name: r.display_name })} className="w-18" />
          </div>
        ),
    },
    {
      key: 'average',
      header: t('students.col.average'),
      sortable: true,
      cell: (r) => {
        if (r.average === null) {
          return (
            <span data-testid={`students-average-${r.id}`} className="text-fg-muted">
              {PLACEHOLDER}
            </span>
          )
        }
        const g = gradeParts(fmt, r.average)
        return (
          <span data-testid={`students-average-${r.id}`} className="whitespace-nowrap">
            <bdi data-testid={`students-average-${r.id}-value`} className="font-semibold tabular-nums">
              {g.value}
            </bdi>{' '}
            <bdi data-testid={`students-average-${r.id}-max`} className="text-fg-muted">
              {g.suffix}
            </bdi>
          </span>
        )
      },
    },
  ]
  columns.push({
    key: 'participation',
    header: t('students.col.participation'),
    sortable: true,
    cell: (r) => {
      const net = r.participation.net
      return (
        <span
          data-testid={`students-participation-${r.id}`}
          className={cn('whitespace-nowrap font-semibold tabular-nums', net > 0 && 'text-success-fg', net < 0 && 'text-danger-fg')}
        >
          <bdi data-testid={`students-participation-${r.id}-value`} dir="ltr">
            {net > 0 ? '+' : ''}
            {formatNumber(fmt, net)}
          </bdi>{' '}
          <span data-testid={`students-participation-${r.id}-unit`}>{t('students.pts')}</span>
        </span>
      )
    },
  })
  // The class points (M11), where the class has them on: their own column, as before.
  if (pointsOn) {
    columns.push({
      key: 'points',
      header: t('engagement.column'),
      cell: (r) => (
        <bdi data-testid={`students-points-${r.id}`} dir="ltr" className="font-medium tabular-nums">
          {totals ? (totals.get(r.id) ?? PLACEHOLDER) : ''}
        </bdi>
      ),
    })
  }
  columns.push({
    key: 'status',
    header: t('students.col.status'),
    cell: (r) => (
      <span data-testid={`students-status-${r.id}`} className="flex flex-wrap gap-1">
        {r.muted && <StatusIcon id={`students-status-muted-${r.id}`} legacyId={`students-muted-${r.id}`} icon="volumeOff" tone="warning" label={t('students.status.muted')} />}
        {hasKind('tp') && !r.groups.some((g) => g.kind === 'tp') && (
          <StatusIcon
            id={`students-status-no-tp-${r.id}`}
            legacyId={`students-no-tp-${r.id}`}
            icon="users"
            tone="neutral"
            label={t('students.status.noKind', { kind: t('students.kind.tp') })}
          />
        )}
        {r.matched === false && <StatusIcon id={`students-status-unmatched-${r.id}`} legacyId={`students-unmatched-${r.id}`} icon="link" tone="warning" label={t('students.status.unmatched')} />}
      </span>
    ),
  })
  return showAverage ? columns : columns.filter((c) => c.key !== 'average')
}
