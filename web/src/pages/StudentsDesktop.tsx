import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useState, type DragEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { classChatQuery, chatErrorText, setChatMute } from '../app/chat-api'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { formatNumber, formatPercent, gradeParts, PLACEHOLDER } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import type { TranslateFn } from '../i18n/translate'
import { useSocket } from '../realtime/socket-context'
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
import { groupsQuery, type ClassGroup, type GroupKind } from '../workspace/class-members-api'
import { engagementQuery } from '../workspace/engagement-api'
import { riskQuery } from '../workspace/risk-api'
import {
  bulkMessage,
  bulkMove,
  bulkMute,
  bulkPoints,
  bulkRemove,
  DRAG_TYPE,
  NO_FILTERS,
  STUDENTS_PAGE_SIZE,
  useStudentsList,
  type BulkResult,
  type StudentRow,
  type StudentsFilters,
  type StudentsSort,
} from '../workspace/students-api'
import { pendingQuery } from '../workspace/class-members-api'
import { GroupModal, RiskCell } from './ClassStudents'
import { JoinQueue } from './JoinQueue'
import { useRiskWritable } from './risk-hooks'
import { RosterImportModal, RosterList } from './RosterImport'
import { RosterMatches } from './RosterMatches'
import { MessageDialog, MoveDialog, PointsDialog, StudentsSidebar } from './StudentsParts'

// The class's Students tab from 768 px (UX4-T02; artboard Students): the
// groups sidebar, the four views (Inscrits, Demandes, Liste officielle,
// Correspondances), the search and filter chips, the table with its
// selection bar, row menu and pagination. The data comes from
// workspace/students-api.ts. The phone keeps the earlier list (UX4-T07).

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

type View = 'members' | 'requests' | 'roster' | 'matches'
type Dialog =
  | { kind: 'move' | 'points' | 'message' | 'remove' | 'mute'; ids: string[] }
  | null

const KIND_TONE: Record<GroupKind, BadgeTone> = { cours: 'accent', td: 'success', tp: 'todo' }

const attendanceTone = (pct: number): ProgressTone => (pct < 70 ? 'danger' : pct < 80 ? 'warning' : 'success')

export function StudentsDesktop({ classId }: { classId: string }) {
  const { orgId } = classRoute.useParams()
  const { t } = useI18n()
  const fmt = useFormat()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const toast = useToast()
  const socket = useSocket()
  const [view, setView] = useState<View>('members')
  const [filters, setFilters] = useState<StudentsFilters>(NO_FILTERS)
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<StudentsSort>({ key: 'name', direction: 'asc' })
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [dialog, setDialog] = useState<Dialog>(null)
  const [importing, setImporting] = useState(false)
  const [editing, setEditing] = useState<ClassGroup | 'new' | null>(null)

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
  const risk = useQuery(riskQuery(classId))
  const riskOn = risk.data?.enabled === true
  const riskById = new Map((risk.data?.members ?? []).map((r) => [r.member_id, r]))
  const flaggedIds = new Set((risk.data?.members ?? []).filter((r) => r.flags.length > 0).map((r) => r.member_id))
  const pending = useQuery(pendingQuery(classId))
  const requests = pending.data?.members.length ?? 0

  const list = useStudentsList(classId, { filters, sort, page }, { pointsOn, atRiskIds: flaggedIds })
  const groupList = groups.data ?? []

  const narrow = (change: Partial<StudentsFilters>) => {
    setFilters((f) => ({ ...f, ...change }))
    setPage(1)
    setSelected(new Set())
  }
  const reset = () => {
    setSearch('')
    narrow({ ...NO_FILTERS })
  }
  const filtered = filters.group !== 'all' || filters.q !== '' || filters.attendanceLow || filters.averageLow || filters.muted || filters.unmatched || filters.atRisk

  const picked = [...selected]

  const done = (result: BulkResult, ok: string) => {
    if (result.failed.length > 0) {
      toast.push({ kind: 'error', message: t('students.bulk.partial', { done: result.done, total: result.done + result.failed.length, failed: result.failed.length }) })
      setSelected(new Set(result.failed))
    } else {
      toast.push({ kind: 'success', message: ok })
      setSelected(new Set())
    }
    setDialog(null)
  }
  const fail = (err: unknown) => {
    setDialog(null)
    toast.push({ kind: 'error', message: chatErrorText(t, err) })
  }
  const run = useMutation({
    mutationFn: (job: () => Promise<BulkResult>) => job(),
    onError: fail,
  })
  const exec = (job: () => Promise<BulkResult>, ok: (r: BulkResult) => string) => run.mutate(job, { onSuccess: (r) => done(r, ok(r)) })

  const move = (ids: string[], to: { group: ClassGroup } | { leave: GroupKind }) =>
    exec(
      () => bulkMove(queryClient, classId, ids, to),
      (r) => t('students.moved', { count: r.done }),
    )
  const muteOne = useMutation({
    mutationFn: ({ row, muted }: { row: StudentRow; muted: boolean }) => setChatMute(queryClient, classId, row.id, muted),
    onSuccess: (r, { row }) => toast.push({ kind: 'success', message: t(r.muted ? 'chat.mute.done' : 'chat.mute.undone', { name: row.display_name }) }),
    onError: (err) => toast.push({ kind: 'error', message: chatErrorText(t, err) }),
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

  const columns = tableColumns({ t, fmt, orgId, classId, pointsOn, writable: canWrite, riskById, canSnooze: writable, onDragStart, groups: groupList })
  const dialogIds = dialog?.ids ?? []
  const summary = [
    t('students.summary.enrolled', { count: list.counts.all }),
    requests > 0 ? t('students.summary.pending', { count: requests }) : null,
    list.matchesToCheck > 0 ? t('students.summary.matches', { count: list.matchesToCheck }) : null,
  ].filter(Boolean)

  const bar =
    picked.length > 0 ? (
      <SelectionBar testId="students-bulk" countText={t('students.bulk.selected', { count: picked.length })} clearLabel={t('students.bulk.clear')} onClear={() => setSelected(new Set())}>
        <Button testId="students-bulk-move" variant="on-dark" size="sm" icon="swap" disabled={!canWrite} onClick={() => setDialog({ kind: 'move', ids: picked })}>
          {t('students.bulk.addToGroup')}
        </Button>
        <Button testId="students-bulk-message" variant="on-dark" size="sm" icon="lock" disabled={!canWrite} onClick={() => setDialog({ kind: 'message', ids: picked })}>
          {t('students.bulk.message')}
        </Button>
        <Button testId="students-bulk-points" variant="on-dark" size="sm" icon="star" disabled={!canWrite} onClick={() => setDialog({ kind: 'points', ids: picked })}>
          {t('students.bulk.points')}
        </Button>
        <Button testId="students-bulk-mute" variant="on-dark" size="sm" icon="volumeOff" disabled={!canMute} onClick={() => setDialog({ kind: 'mute', ids: picked })}>
          {t('students.bulk.mute')}
        </Button>
        <Button testId="students-bulk-remove" variant="on-dark-danger" size="sm" icon="trash" disabled={!canWrite} onClick={() => setDialog({ kind: 'remove', ids: picked })}>
          {t('students.bulk.remove')}
        </Button>
      </SelectionBar>
    ) : undefined

  return (
    <div data-testid="students" className="flex flex-col gap-5">
      <div data-testid="students-header" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="students-heading">
          <h1 data-testid="students-title" className="text-display text-fg">
            {t('students.title')}
          </h1>
          <p data-testid="students-summary" className="mt-1 text-body text-fg-muted">
            {summary.join(' · ')}
          </p>
        </div>
        <Button testId="students-import" icon="upload" disabled={!canWrite} onClick={() => setImporting(true)}>
          {t('roster.import')}
        </Button>
      </div>
      <RosterImportModal classId={classId} open={importing} onClose={() => setImporting(false)} />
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
          counts={list.counts}
          group={filters.group}
          onGroup={(g) => narrow({ group: filters.group === g ? 'all' : g })}
          muted={filters.muted}
          onMuted={() => narrow({ muted: !filters.muted })}
          writable={canWrite}
          onNew={() => setEditing('new')}
          onEdit={setEditing}
          onDropStudents={(ids, group) => move(ids, { group })}
        />
        <section data-testid="students-list" aria-label={t('students.listLabel')} className="flex min-w-0 flex-col gap-3.5">
          <div data-testid="students-toolbar" className="flex flex-wrap items-center justify-between gap-3">
            <SegmentedControl
              testId="students-view"
              label={t('students.views')}
              semantics="tabs"
              value={view}
              onChange={(v) => setView(v as View)}
              options={[
                { value: 'members', label: t('students.view.members'), count: { text: String(list.counts.all), label: t('students.summary.enrolled', { count: list.counts.all }) } },
                { value: 'requests', label: t('students.view.requests'), count: requests > 0 ? { text: String(requests), label: t('students.summary.pending', { count: requests }), tone: 'alert' } : undefined },
                { value: 'roster', label: t('students.view.roster') },
                {
                  value: 'matches',
                  label: t('students.view.matches'),
                  count: list.matchesToCheck > 0 ? { text: String(list.matchesToCheck), label: t('students.summary.matches', { count: list.matchesToCheck }), tone: 'alert' } : undefined,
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
                <JoinQueue classId={classId} />
              )}
            </div>
          ) : (
            <>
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
                <FilterChip testId="students-chip-attendance" pressed={filters.attendanceLow} count={list.counts.attendanceLow} onClick={() => narrow({ attendanceLow: !filters.attendanceLow })}>
                  {t('students.chip.attendance')}
                </FilterChip>
                <FilterChip testId="students-chip-average" pressed={filters.averageLow} count={list.counts.averageLow} onClick={() => narrow({ averageLow: !filters.averageLow })}>
                  {t('students.chip.average')}
                </FilterChip>
                <FilterChip testId="students-chip-muted" pressed={filters.muted} count={list.counts.muted} onClick={() => narrow({ muted: !filters.muted })}>
                  {t('students.chip.muted')}
                </FilterChip>
                {list.hasOfficialList && (
                  <FilterChip testId="students-chip-unmatched" pressed={filters.unmatched} count={list.counts.unmatched} onClick={() => narrow({ unmatched: !filters.unmatched })}>
                    {t('students.chip.unmatched')}
                  </FilterChip>
                )}
                {riskOn && (
                  <FilterChip testId="students-filter-risk" pressed={filters.atRisk} count={list.counts.atRisk} onClick={() => narrow({ atRisk: !filters.atRisk })}>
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
                    setPage(1)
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
                            <MenuItem testId={`students-menu-message-${r.id}`} icon="lock" close={close} onSelect={() => setDialog({ kind: 'message', ids: [r.id] })}>
                              {t('students.menu.message')}
                            </MenuItem>
                            <MenuItem testId={`students-menu-move-${r.id}`} icon="swap" close={close} onSelect={() => setDialog({ kind: 'move', ids: [r.id] })}>
                              {t('students.menu.move')}
                            </MenuItem>
                            <MenuItem testId={`students-menu-points-${r.id}`} icon="star" close={close} onSelect={() => setDialog({ kind: 'points', ids: [r.id] })}>
                              {t('students.menu.points')}
                            </MenuItem>
                            <MenuSeparator testId={`students-menu-separator-${r.id}`} />
                            {canMute && (
                              <MenuItem testId={`students-mute-${r.id}`} icon="volumeOff" close={close} onSelect={() => muteOne.mutate({ row: r, muted: !r.muted })}>
                                {r.muted ? t('students.menu.unmute') : t('students.menu.mute')}
                              </MenuItem>
                            )}
                            <MenuItem testId={`students-menu-remove-${r.id}`} icon="trash" tone="danger" close={close} onSelect={() => setDialog({ kind: 'remove', ids: [r.id] })}>
                              {t('students.menu.remove')}
                            </MenuItem>
                          </>
                        )}
                      </>
                    ),
                  }}
                  toolbar={bar}
                  footer={<Pagination testId="students-pagination" page={list.page} pageSize={STUDENTS_PAGE_SIZE} total={list.total} onPageChange={setPage} />}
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
        <MoveDialog open count={dialogIds.length} groups={groupList} pending={run.isPending} onClose={() => setDialog(null)} onApply={(to) => move(dialogIds, to)} />
      )}
      {dialog?.kind === 'points' && (
        <PointsDialog
          open
          count={dialogIds.length}
          pending={run.isPending}
          onClose={() => setDialog(null)}
          onApply={(value, note) =>
            exec(
              () => bulkPoints(queryClient, classId, dialogIds, value, note),
              (r) => t('students.bulk.pointsDone', { count: r.done }),
            )
          }
        />
      )}
      {dialog?.kind === 'message' && (
        <MessageDialog
          open
          count={dialogIds.length}
          pending={run.isPending}
          offReason={dmOff}
          onClose={() => setDialog(null)}
          onSend={(body) =>
            exec(
              () => bulkMessage(socket, queryClient, classId, dialogIds, body),
              (r) => t('students.bulk.messaged', { count: r.done }),
            )
          }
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
            () => bulkRemove(queryClient, classId, dialogIds),
            (r) => t('students.bulk.removed', { count: r.done }),
          )
        }
        onClose={() => setDialog(null)}
      />
      <ConfirmModal
        testId="students-mute-confirm"
        open={dialog?.kind === 'mute'}
        title={t('students.confirm.muteTitle', { count: dialogIds.length })}
        body={t('students.confirm.muteBody')}
        confirmLabel={t('students.mute')}
        pending={run.isPending}
        onConfirm={() =>
          exec(
            () => bulkMute(queryClient, classId, dialogIds, true),
            (r) => t('students.bulk.muted', { count: r.done }),
          )
        }
        onClose={() => setDialog(null)}
      />
    </div>
  )
}

function tableColumns({
  t,
  fmt,
  orgId,
  classId,
  pointsOn,
  writable,
  riskById,
  canSnooze,
  onDragStart,
  groups,
}: {
  t: TranslateFn
  fmt: ReturnType<typeof useFormat>
  orgId: string
  classId: string
  pointsOn: boolean
  writable: boolean
  riskById: Map<string, import('../workspace/risk-api').MemberRisk>
  canSnooze: boolean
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
              <span data-testid={`students-email-${r.id}`} dir="ltr" className="truncate text-start font-mono text-caption text-fg-muted">
                {r.institutional_id ?? r.email}
              </span>
            </div>
          </div>
          <div data-testid={`students-risk-wrap-${r.id}`} className="ps-12 empty:hidden">
            <RiskCell orgId={orgId} classId={classId} member={r} risk={riskById.get(r.id)} canSnooze={canSnooze} />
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
        r.attendance_pct === null ? (
          <span data-testid={`students-attendance-${r.id}`} className="text-fg-muted">
            {PLACEHOLDER}
          </span>
        ) : (
          <div data-testid={`students-attendance-${r.id}`} className="flex items-center gap-2.5">
            <span data-testid={`students-attendance-${r.id}-value`} className={r.attendance_pct < 70 ? 'font-semibold text-danger-fg' : 'font-semibold'}>
              {formatPercent(fmt, r.attendance_pct, 0)}
            </span>
            <ProgressBar testId={`students-attendance-${r.id}-bar`} value={r.attendance_pct} tone={attendanceTone(r.attendance_pct)} label={t('students.attendanceBar', { name: r.display_name })} className="w-18" />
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
  if (pointsOn) {
    columns.push({
      key: 'points',
      header: t('students.col.participation'),
      sortable: true,
      cell: (r) => (
        <span data-testid={`students-participation-${r.id}`} className="whitespace-nowrap">
          <bdi data-testid={`students-points-${r.id}`} dir="ltr" className="font-semibold tabular-nums">
            {r.participation === null ? '' : formatNumber(fmt, r.participation)}
          </bdi>{' '}
          <span data-testid={`students-points-${r.id}-unit`} className="text-fg-muted">
            {t('students.pts')}
          </span>
        </span>
      ),
    })
  }
  columns.push({
    key: 'status',
    header: t('students.col.status'),
    cell: (r) => (
      <span data-testid={`students-status-${r.id}`} className="flex flex-wrap gap-1">
        {r.muted && (
          <Badge testId={`students-muted-${r.id}`} icon="volumeOff">
            {t('students.status.muted')}
          </Badge>
        )}
        {(['tp', 'td', 'cours'] as const).map(
          (k) =>
            k === 'tp' &&
            hasKind(k) &&
            !r.groups.some((g) => g.kind === k) && (
              <Badge key={k} testId={`students-no-${k}-${r.id}`}>
                {t('students.status.noKind', { kind: t(`students.kind.${k}`) })}
              </Badge>
            ),
        )}
        {r.matched === false && (
          <Badge testId={`students-unmatched-${r.id}`} tone="todo">
            {t('students.status.unmatched')}
          </Badge>
        )}
      </span>
    ),
  })
  return columns
}
