import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { RosterMatches } from './RosterMatches'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useIsPhone } from '../ui/useIsPhone'
import { useToast } from '../ui/toast-context'
import { StudentsDesktop } from './StudentsDesktop'
import { GroupModal, RiskCell } from './StudentsShared'
import { RosterImportModal, RosterList } from './RosterImport'
import { chatErrorText, classChatQuery, setChatMute } from '../app/chat-api'
import { meQuery } from '../auth/session'
import { classQuery } from '../workspace/classes-api'
import { classPointsQuery, engagementQuery } from '../workspace/engagement-api'
import { riskQuery } from '../workspace/risk-api'
import {
  GROUP_KINDS,
  groupsQuery,
  membersQuery,
  moveMembers,
  removeMember,
  type ClassGroup,
  type GroupKind,
  type Member,
  type MemberFilter,
} from '../workspace/class-members-api'

/** The class page's Students tab (M1-T03): groups, the member list, bulk moves and removal. */
const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

export function StudentsTab({ classId }: { classId: string }) {
  // From 768 px the redesigned list (UX4-T02); the phone keeps this one until UX4-T07.
  const phone = useIsPhone()
  return phone ? <PhoneStudentsTab classId={classId} /> : <StudentsDesktop classId={classId} />
}

function PhoneStudentsTab({ classId }: { classId: string }) {
  const { orgId } = classRoute.useParams()
  const { t } = useI18n()
  const [filter, setFilter] = useState<MemberFilter>('all')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [view, setView] = useState<'members' | 'roster' | 'matches'>('members')
  const [importing, setImporting] = useState(false)
  const groups = useQuery(groupsQuery(classId))
  const members = useInfiniteQuery(membersQuery(classId, filter))
  // The mute (M8-T04b) as the Discussion tab offers it: never on a read-only class (archived class or org, inactive owner) or under impersonation.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const cls = useQuery(classQuery(classId))
  const chat = useQuery(classChatQuery(classId))
  const canMute = !impersonating && cls.data?.archived_at === null && chat.data?.read_only === ''
  // "À suivre" (M11-T03b): the members with at least one flag, in the list's own order; never a score. Flags are on by default and the professor can switch them off.
  const risk = useQuery(riskQuery(classId))
  const riskOn = risk.data?.enabled === true
  const riskById = new Map((risk.data?.members ?? []).map((r) => [r.member_id, r]))
  const flaggedIds = new Set((risk.data?.members ?? []).filter((r) => r.flags.length > 0).map((r) => r.member_id))
  const [atRisk, setAtRisk] = useState(false)
  const showAtRisk = atRisk && riskOn
  const loaded = members.data?.pages.flatMap((p) => p.members) ?? []
  const rows = showAtRisk ? loaded.filter((m) => flaggedIds.has(m.id)) : loaded
  // The filter reads the whole list: the next pages are fetched while it is on.
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = members
  useEffect(() => {
    if (showAtRisk && hasNextPage && !isFetchingNextPage && !members.isError) void fetchNextPage()
  }, [showAtRisk, hasNextPage, isFetchingNextPage, fetchNextPage, members.isError])
  // The Points column (M11-T01b), only where the class has points on: read once, then on engagement.changed and a session's close.
  const engagement = useQuery(engagementQuery(classId))
  const pointsOn = engagement.data?.enabled === true
  const points = useQuery(classPointsQuery(classId, pointsOn))
  const totals = new Map((points.data ?? []).map((p) => [p.member_id, p.total]))

  const pick = (f: MemberFilter) => {
    setFilter(f)
    // A group is picked on its own: "À suivre" is cleared (its chip then shows the intersection when set again).
    setAtRisk(false)
    setSelected(new Set())
  }
  const toggle = (id: string, on: boolean) =>
    setSelected((s) => {
      const next = new Set(s)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })
  // Only members still listed: a removed or refetched-away member is not sent.
  const picked = rows.filter((m) => selected.has(m.id)).map((m) => m.id)
  const allOn = rows.length > 0 && picked.length === rows.length

  return (
    <div data-testid="students" className="grid gap-6 xl:grid-cols-[minmax(0,18rem)_minmax(0,1fr)]">
      <GroupsPanel
        classId={classId}
        groups={groups.data ?? []}
        loading={groups.isPending}
        filter={filter}
        onFilter={pick}
        risk={riskOn ? { count: flaggedIds.size, on: atRisk, toggle: () => { setAtRisk((v) => !v); setSelected(new Set()) } } : undefined}
      />
      <section data-testid="students-list" aria-label={t('students.title')} className="flex min-w-0 flex-col gap-4">
        <div data-testid="students-toolbar" className="flex flex-wrap items-center justify-between gap-2">
          <div data-testid="students-views" role="group" aria-label={t('students.views')} className="inline-flex rounded-lg border border-border p-0.5">
            {(['members', 'roster', 'matches'] as const).map((v) => (
              <button
                key={v}
                type="button"
                data-testid={`students-view-${v}`}
                aria-pressed={view === v}
                onClick={() => setView(v)}
                className={cn(
                  'rounded-md px-3 py-1 text-sm transition-colors duration-150 motion-reduce:transition-none',
                  view === v ? 'bg-accent/10 font-medium text-accent' : 'text-fg-muted hover:text-fg',
                )}
              >
                {t(`students.view.${v}`)}
              </button>
            ))}
          </div>
          <Button testId="students-import" variant="secondary" size="sm" onClick={() => setImporting(true)}>
            {t('roster.import')}
          </Button>
        </div>
        <RosterImportModal
          classId={classId}
          open={importing}
          onClose={() => {
            setImporting(false)
          }}
          onOpenMatches={() => setView('matches')}
        />
        {view === 'roster' ? (
          <RosterList classId={classId} />
        ) : view === 'matches' ? (
          <RosterMatches classId={classId} />
        ) : (
          <>
            {picked.length > 0 && <BulkBar classId={classId} groups={groups.data ?? []} ids={picked} onDone={() => setSelected(new Set())} />}
            {members.isPending || (showAtRisk && rows.length === 0 && !members.isError && (hasNextPage || isFetchingNextPage)) ? (
              <SkeletonText testId="students-loading" lines={4} />
            ) : members.isError ? (
              <FormError testId="students-error" message={t(errorMessageKey(members.error))} />
            ) : (
              <Table<Member>
                testId="students-table"
                caption={t('students.title')}
                rows={rows}
                rowKey={(m) => m.id}
                empty={
                  <EmptyState
                    testId="students-empty"
                    icon="me"
                    title={showAtRisk ? t('risk.list.empty') : filter === 'all' ? t('students.empty') : t('students.emptyFilter')}
                    description={filter === 'all' && !showAtRisk ? t('students.emptyHint') : undefined}
                  />
                }
                columns={[
                  {
                    key: 'select',
                    header: '',
                    cell: (m) => (
                      <input
                        type="checkbox"
                        data-testid={`students-select-${m.id}`}
                        aria-label={t('students.select', { name: m.display_name })}
                        checked={selected.has(m.id)}
                        onChange={(e) => toggle(m.id, e.target.checked)}
                        className="size-4 accent-accent"
                      />
                    ),
                  },
                  {
                    key: 'name',
                    header: t('students.name'),
                    cell: (m) => (
                      <div data-testid={`students-person-${m.id}`} className="flex flex-col">
                        <div data-testid={`students-name-row-${m.id}`} className="flex min-w-0 items-center justify-between gap-2">
                          <Link
                            data-testid={`students-name-${m.id}`}
                            to="/workspace/$orgId/classes/$classId/students/$memberId"
                            params={{ orgId, classId, memberId: m.id }}
                            className="min-w-0 truncate font-medium hover:text-accent"
                          >
                            {m.display_name}
                          </Link>
                          <RiskCell member={m} risk={riskById.get(m.id)} />
                        </div>
                        <span data-testid={`students-email-${m.id}`} dir="ltr" className="text-start text-xs text-fg-muted">
                          {m.email}
                        </span>
                        {m.chat_muted_at && (
                          <span data-testid={`students-muted-row-${m.id}`} className="mt-1">
                            <Badge testId={`students-muted-${m.id}`} tone="warning">
                              {t('students.chatMuted')}
                            </Badge>
                          </span>
                        )}
                      </div>
                    ),
                  },
                  {
                    key: 'groups',
                    header: t('students.groups'),
                    cell: (m) =>
                      m.groups.length === 0 ? (
                        <span data-testid={`students-groups-${m.id}`} className="text-xs text-fg-muted">
                          {t('students.unassigned')}
                        </span>
                      ) : (
                        <span data-testid={`students-groups-${m.id}`} className="flex flex-wrap gap-1">
                          {m.groups.map((g) => (
                            <Badge key={g.id} testId={`students-chip-${m.id}-${g.id}`} tone="brand">
                              {g.name}
                            </Badge>
                          ))}
                        </span>
                      ),
                  },
                  ...(pointsOn
                    ? [
                        {
                          key: 'points',
                          header: t('engagement.column'),
                          align: 'end' as const,
                          cell: (m: Member) => (
                            <bdi data-testid={`students-points-${m.id}`} dir="ltr" className="font-medium tabular-nums">
                              {points.data ? (totals.get(m.id) ?? '–') : ''}
                            </bdi>
                          ),
                        },
                      ]
                    : []),
                  {
                    key: 'actions',
                    header: '',
                    align: 'end',
                    cell: (m) => (
                      <div data-testid={`students-actions-${m.id}`} className="flex flex-wrap justify-end gap-1">
                        {canMute && m.status === 'active' && <MuteButton classId={classId} member={m} />}
                        <RemoveButton classId={classId} member={m} />
                      </div>
                    ),
                  },
                ]}
              />
            )}
            {rows.length > 0 && (
              <div data-testid="students-footer" className="flex flex-wrap items-center justify-between gap-2">
                <Button testId="students-select-all" variant="ghost" size="sm" onClick={() => setSelected(allOn ? new Set() : new Set(rows.map((m) => m.id)))}>
                  {allOn ? t('students.selectNone') : t('students.selectAll')}
                </Button>
                {members.hasNextPage && (
                  <Button
                    testId="students-load-more"
                    variant="secondary"
                    size="sm"
                    loading={members.isFetchingNextPage}
                    onClick={() => void members.fetchNextPage()}
                  >
                    {t('orgs.loadMore')}
                  </Button>
                )}
              </div>
            )}
          </>
        )}
      </section>
    </div>
  )
}

function GroupsPanel({
  classId,
  groups,
  loading,
  filter,
  onFilter,
  risk,
}: {
  classId: string
  groups: ClassGroup[]
  loading: boolean
  filter: MemberFilter
  onFilter: (f: MemberFilter) => void
  /** The "À suivre" filter (M11-T03b): absent while the flags are off. */
  risk?: { count: number; on: boolean; toggle: () => void }
}) {
  const { t } = useI18n()
  const [editing, setEditing] = useState<ClassGroup | 'new' | null>(null)
  const chip = (id: MemberFilter, label: string, count?: number) => (
    <button
      key={id}
      type="button"
      data-testid={`students-filter-${id}`}
      aria-pressed={filter === id}
      onClick={() => onFilter(id)}
      className={cn(
        'flex w-full items-center justify-between gap-2 rounded-lg px-3 py-1.5 text-start text-sm transition-colors duration-150 motion-reduce:transition-none',
        filter === id ? 'bg-accent/10 font-medium text-accent' : 'hover:bg-surface-muted',
      )}
    >
      <span data-testid={`students-filter-${id}-label`} className="truncate">
        {label}
      </span>
      {count !== undefined && (
        <span data-testid={`students-filter-${id}-count`} className="text-xs text-fg-muted">
          {count}
        </span>
      )}
    </button>
  )
  return (
    <section
      data-testid="students-groups"
      aria-labelledby="students-groups-title"
      className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm"
    >
      <div data-testid="students-groups-header" className="flex items-center justify-between gap-2">
        <h2 id="students-groups-title" data-testid="students-groups-title" className="text-base font-semibold">
          {t('students.groupsTitle')}
        </h2>
        <Button testId="students-group-new" variant="secondary" size="sm" onClick={() => setEditing('new')}>
          <Icon testId="students-group-new-icon" name="plus" className="size-4" />
          {t('students.newGroup')}
        </Button>
      </div>
      <nav data-testid="students-filters" aria-label={t('students.filter')} className="flex flex-col gap-1">
        {chip('all', t('students.all'))}
        {chip('unassigned', t('students.unassigned'))}
        {risk && (
          <button
            type="button"
            data-testid="students-filter-risk"
            aria-pressed={risk.on}
            onClick={risk.toggle}
            className={cn(
              'flex w-full items-center justify-between gap-2 rounded-lg px-3 py-1.5 text-start text-sm transition-colors duration-150 motion-reduce:transition-none',
              risk.on ? 'bg-accent/10 font-medium text-accent' : 'hover:bg-surface-muted',
            )}
          >
            <span data-testid="students-filter-risk-label" className="truncate">
              {t('risk.filter')}
            </span>
            <span data-testid="students-filter-risk-count" className="text-xs text-fg-muted">
              {risk.count}
            </span>
          </button>
        )}
      </nav>
      {loading ? (
        <SkeletonText testId="students-groups-loading" lines={3} />
      ) : (
        GROUP_KINDS.map((kind) => {
          const ofKind = groups.filter((g) => g.kind === kind)
          if (ofKind.length === 0) return null
          return (
            <div key={kind} data-testid={`students-kind-${kind}`} className="flex flex-col gap-1">
              <h3 data-testid={`students-kind-${kind}-title`} className="px-3 text-xs font-medium uppercase tracking-wide text-fg-muted">
                {t(`students.kind.${kind}`)}
              </h3>
              {ofKind.map((g) => (
                <div data-testid={`students-group-${g.id}`} key={g.id} className="group/row flex items-center gap-1">
                  <div data-testid={`students-group-${g.id}-filter`} className="min-w-0 flex-1">
                    {chip(g.id, g.name, g.members)}
                  </div>
                  <Button testId={`students-group-edit-${g.id}`} variant="ghost" size="sm" onClick={() => setEditing(g)}>
                    {t('students.edit')}
                  </Button>
                </div>
              ))}
            </div>
          )
        })
      )}
      <GroupModal
        key={editing === null ? 'closed' : editing === 'new' ? 'new' : editing.id}
        classId={classId}
        group={editing}
        onClose={() => setEditing(null)}
        onDeleted={(id) => {
          if (filter === id) onFilter('all')
        }}
      />
    </section>
  )
}

/** The selection's actions: one request moves every selected member. */
function BulkBar({ classId, groups, ids, onDone }: { classId: string; groups: ClassGroup[]; ids: string[]; onDone: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [target, setTarget] = useState('')
  const move = useMutation({
    mutationFn: () => {
      const leave = value.startsWith('leave:') ? (value.slice(6) as GroupKind) : null
      const group = groups.find((g) => g.id === value)
      return moveMembers(queryClient, classId, ids, leave ? { leave } : { group: group! })
    },
    onSuccess: () => {
      toast.push({
        kind: 'success',
        message: t('students.moved', { count: ids.length }),
      })
      setTarget('')
      onDone()
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const options = [
    ...GROUP_KINDS.flatMap((k) =>
      groups
        .filter((g) => g.kind === k)
        .map((g) => ({
          value: g.id,
          label: t('students.moveTo', { name: g.name }),
        })),
    ),
    ...GROUP_KINDS.filter((k) => groups.some((g) => g.kind === k)).map((k) => ({
      value: `leave:${k}`,
      label: t('students.leaveKind', { kind: t(`students.kind.${k}`) }),
    })),
  ]
  // A target whose group was deleted meanwhile is no choice.
  const value = options.some((o) => o.value === target) ? target : ''
  return (
    <div
      data-testid="students-bulk"
      role="region"
      aria-label={t('students.selection')}
      className="flex flex-wrap items-end gap-3 rounded-xl border border-accent/30 bg-accent/5 p-3"
    >
      <p data-testid="students-bulk-count" className="me-auto self-center text-sm font-medium">
        {t('students.selected', { count: ids.length })}
      </p>
      {options.length === 0 ? (
        <p data-testid="students-no-groups" className="self-center text-sm text-fg-muted">
          {t('students.noGroups')}
        </p>
      ) : (
        <>
          <Select
            testId="students-bulk-target"
            label={t('students.moveLabel')}
            placeholder={t('students.movePlaceholder')}
            value={value}
            onChange={(e) => setTarget(e.target.value)}
            options={options}
          />
          <Button testId="students-bulk-apply" size="sm" disabled={!value} loading={move.isPending} onClick={() => move.mutate()}>
            {t('students.apply')}
          </Button>
        </>
      )}
    </div>
  )
}

/**
 * Mute or unmute in the class's discussion (M8-T04b): the student keeps
 * reading it and writing privately to the professor; the list is read again
 * with the new state.
 */
function MuteButton({ classId, member }: { classId: string; member: Member }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const muted = Boolean(member.chat_muted_at)
  const toggle = useMutation({
    mutationFn: () => setChatMute(queryClient, classId, member.id, !muted),
    onSuccess: (r) => toast.push({ kind: 'success', message: t(r.muted ? 'chat.mute.done' : 'chat.mute.undone', { name: member.display_name }) }),
    onError: (err) => toast.push({ kind: 'error', message: chatErrorText(t, err) }),
  })
  return (
    <Button
      testId={`students-mute-${member.id}`}
      variant="ghost"
      size="sm"
      aria-label={t(muted ? 'students.unmuteLabel' : 'students.muteLabel', { name: member.display_name })}
      loading={toggle.isPending}
      onClick={() => toggle.mutate()}
    >
      {muted ? t('students.unmute') : t('students.mute')}
    </Button>
  )
}

function RemoveButton({ classId, member }: { classId: string; member: Member }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const remove = useMutation({
    mutationFn: () => removeMember(queryClient, classId, member.id),
    onSuccess: () => {
      setConfirming(false)
      toast.push({
        kind: 'success',
        message: t('students.removed', { name: member.display_name }),
      })
    },
    onError: (err) => {
      setConfirming(false)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
  })
  return (
    <>
      <Button testId={`students-remove-${member.id}`} variant="ghost" size="sm" onClick={() => setConfirming(true)}>
        {t('students.remove')}
      </Button>
      <ConfirmModal
        testId={`students-remove-confirm-${member.id}`}
        open={confirming}
        title={t('students.removeTitle', { name: member.display_name })}
        body={t('students.removeBody')}
        confirmLabel={t('students.remove')}
        pending={remove.isPending}
        onConfirm={() => remove.mutate()}
        onClose={() => setConfirming(false)}
      />
    </>
  )
}
