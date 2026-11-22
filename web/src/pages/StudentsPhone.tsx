import { useQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { IconButton } from '../ui/IconButton'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { SelectionBar } from '../ui/SelectionBar'
import { SkeletonText } from '../ui/Skeleton'
import { groupsQuery, pendingQuery, type ClassGroup, type GroupKind } from '../workspace/class-members-api'
import { classPointsQuery, engagementQuery } from '../workspace/engagement-api'
import { riskQuery } from '../workspace/risk-api'
import { matchesQuery, reviewsQuery } from '../workspace/roster-api'
import { BULK_MAX, BULK_MESSAGE_MAX, NO_FILTERS, useStudentsFeed, type StudentRow, type StudentsFilters, type StudentsSort } from '../workspace/students-api'
import { JoinQueue } from './JoinQueue'
import { RosterImportModal, RosterList } from './RosterImport'
import { RosterMatches } from './RosterMatches'
import { StudentDialogs } from './StudentDialogs'
import { PhoneRow, StudentSheet } from './StudentsPhoneParts'
import { openDialog, readAverage, useStudentActions, writeAverage } from './students-actions'
import { GroupModal } from './StudentsShared'

// The Students tab on a phone (UX4-T07; artboards MobileStudents and
// MobileStudentActions): the views and filters as chip rows, the roster as rows
// read by keyset cursor as the list scrolls, a long press (or "Sélectionner")
// for the selection and its bulk bar, the actions in a sheet. The data and the
// actions are the desktop's (workspace/students-api, students-actions).

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

type View = 'members' | 'requests' | 'roster' | 'matches'
const KIND_DOT: Record<GroupKind, string> = {
  cours: 'bg-accent',
  td: 'bg-success',
  tp: 'bg-orange',
}
type SortChoice = 'name' | 'attendance' | 'average' | 'participation'
const SORTS: Record<SortChoice, StudentsSort> = {
  name: { key: 'name', direction: 'asc' },
  attendance: { key: 'attendance', direction: 'asc' },
  average: { key: 'average', direction: 'asc' },
  participation: { key: 'participation', direction: 'desc' },
}

export function StudentsPhone({ classId }: { classId: string }) {
  const { orgId } = classRoute.useParams()
  const { t } = useI18n()
  const navigate = useNavigate()
  const [view, setView] = useState<View>('members')
  const [filters, setFilters] = useState<StudentsFilters>(NO_FILTERS)
  const [search, setSearch] = useState('')
  const [searchOpen, setSearchOpen] = useState(false)
  const [sortChoice, setSortChoice] = useState<SortChoice>('name')
  const [showAverage, setShowAverage] = useState(readAverage)
  const [selecting, setSelecting] = useState(false)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [sheetFor, setSheetFor] = useState<string | null>(null)
  const [importing, setImporting] = useState(false)
  const [editing, setEditing] = useState<ClassGroup | 'new' | null>(null)
  const listRef = useRef<HTMLUListElement>(null)

  useEffect(() => {
    const id = setTimeout(() => setFilters((f) => (f.q === search ? f : { ...f, q: search })), 200)
    return () => clearTimeout(id)
  }, [search])

  const sort = SORTS[showAverage || sortChoice !== 'average' ? sortChoice : 'name']
  const request = { filters, sort }
  const feed = useStudentsFeed(classId, request)
  const a = useStudentActions(classId, feed.rows, setSelected, () => setTimeout(() => listRef.current?.focus(), 0))
  const { writable, canMute } = a
  const groups = useQuery(groupsQuery(classId))
  const groupList = groups.data ?? []
  const risk = useQuery(riskQuery(classId))
  const riskById = new Map((risk.data?.members ?? []).map((r) => [r.member_id, r]))
  // The class points (M11-T01b), only where the class has them on: read once, then on engagement.changed and a session's close.
  const engagement = useQuery(engagementQuery(classId))
  const pointsOn = engagement.data?.enabled === true
  const points = useQuery(classPointsQuery(classId, pointsOn))
  const totals = new Map((points.data ?? []).map((p) => [p.member_id, p.total]))
  const matches = useQuery(matchesQuery(classId))
  const reviews = useQuery(reviewsQuery(classId))
  const matchesToCheck = (matches.data?.matches.length ?? 0) + (reviews.data?.length ?? 0)
  const pending = useQuery(pendingQuery(classId))
  const counts = feed.counts
  const requests = counts?.pending ?? pending.data?.members.length ?? 0

  const narrow = (change: Partial<StudentsFilters>) => setFilters((f) => ({ ...f, ...change }))
  const filtered = filters.group !== 'all' || filters.q !== '' || filters.attendanceLow || filters.averageLow || filters.muted || filters.unmatched || filters.atRisk
  const reset = () => {
    setSearch('')
    narrow({ ...NO_FILTERS })
  }
  const toggleAverage = () => {
    const next = !showAverage
    setShowAverage(next)
    writeAverage(next)
  }

  // The next read starts when the end of the list comes into view.
  const sentinel = useRef<HTMLDivElement>(null)
  const { hasMore, loadingMore, loadMore } = feed
  useEffect(() => {
    const el = sentinel.current
    if (!el || !hasMore || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && loadMore(), { rootMargin: '300px' })
    io.observe(el)
    return () => io.disconnect()
  }, [hasMore, loadMore, feed.rows.length])

  const picked = [...selected]
  const tooMany = picked.length > BULK_MAX
  const tooManyForMessage = picked.length > BULK_MESSAGE_MAX
  const allLoadedOn = feed.rows.length > 0 && feed.rows.every((r) => selected.has(r.id))
  const sheetRow: StudentRow | null = feed.rows.find((r) => r.id === sheetFor) ?? null
  const startSelecting = (id?: string) => {
    setSelecting(true)
    if (id) setSelected((s) => new Set(s).add(id))
  }
  const stopSelecting = () => {
    setSelecting(false)
    setSelected(new Set())
  }
  const toggle = (id: string) =>
    setSelected((s) => {
      const next = new Set(s)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const closeSheet = () => setSheetFor(null)
  /** Closes the sheet, then runs `open` once it is gone: the focus goes back to the row's actions button first, so the dialog's own return lands there. */
  const afterSheet = (open: () => void) => {
    closeSheet()
    setTimeout(open, 0)
  }
  const viewChips: { value: View; label: string; count?: number }[] = [
    {
      value: 'members',
      label: t('students.view.members'),
      count: counts?.all ?? 0,
    },
    {
      value: 'requests',
      label: t('students.view.requests'),
      count: requests > 0 ? requests : undefined,
    },
    { value: 'roster', label: t('students.view.roster') },
    {
      value: 'matches',
      label: t('students.view.matches'),
      count: matchesToCheck > 0 ? matchesToCheck : undefined,
    },
  ]
  const openGroup = groupList.find((g) => g.id === filters.group)
  const hasTp = groupList.some((g) => g.kind === 'tp')
  const noKinds = (['cours', 'td', 'tp'] as const).filter((k) => (k === 'tp' ? hasTp : (counts?.no_group[k] ?? 0) > 0 && groupList.some((g) => g.kind === k)))

  return (
    <div data-testid="students" className="flex flex-col gap-1 pb-4">
      <p data-testid="students-live" role="status" aria-live="polite" className="sr-only">
        {a.live}
      </p>
      <div data-testid="students-header" className="flex items-center gap-1">
        <h2 data-testid="students-title" className="min-w-0 flex-1 font-display text-title-2">
          {t('students.title')}{' '}
          <span data-testid="students-count" className="text-fg-muted tabular-nums">
            {counts?.all ?? ''}
          </span>
        </h2>
        {view === 'members' && (
          <>
            <IconButton
              testId="students-phone-search-toggle"
              label={t('students.search.label')}
              icon="search"
              size="lg"
              variant="ghost"
              aria-pressed={searchOpen || search !== ''}
              onClick={() => setSearchOpen((v) => !v)}
            />
            <IconButton
              testId="students-phone-select"
              label={t('students.phone.select')}
              icon="checkSquare"
              size="lg"
              variant="ghost"
              aria-pressed={selecting}
              onClick={() => (selecting ? stopSelecting() : startSelecting())}
            />
          </>
        )}
        <IconButton testId="students-import" label={t('roster.import')} icon="upload" size="lg" variant="ghost" disabled={!writable} onClick={() => setImporting(true)} />
      </div>
      <RosterImportModal classId={classId} open={importing} onClose={() => setImporting(false)} onOpenMatches={() => setView('matches')} />
      <GroupModal
        key={editing === null ? 'closed' : editing === 'new' ? 'new' : editing.id}
        classId={classId}
        group={editing}
        onClose={() => setEditing(null)}
        onDeleted={(id) => {
          if (filters.group === id) narrow({ group: 'all' })
        }}
      />

      <div data-testid="students-view-bleed" className="-mx-4">
        <ChipRow testId="students-view" label={t('students.views')}>
          {viewChips.map((v) => (
            <FilterChip key={v.value} testId={`students-view-${v.value}`} pressed={view === v.value} count={v.count} onClick={() => setView(v.value)}>
              {v.label}
            </FilterChip>
          ))}
        </ChipRow>
      </div>

      {view === 'roster' ? (
        <RosterList classId={classId} />
      ) : view === 'matches' ? (
        <RosterMatches classId={classId} />
      ) : view === 'requests' ? (
        requests === 0 && pending.isSuccess ? (
          <EmptyState testId="students-requests-empty" icon="inbox" title={t('students.requests.empty')} description={t('students.requests.emptyHint')} />
        ) : (
          <JoinQueue classId={classId} readOnly={!writable} />
        )
      ) : (
        <>
          {(searchOpen || search !== '') && (
            <SearchField
              testId="students-search"
              label={t('students.search.label')}
              placeholder={t('students.search.placeholder')}
              clearLabel={t('students.search.clear')}
              variant="bordered"
              size="lg"
              value={search}
              onChange={setSearch}
            />
          )}
          {feed.capped && (
            <p data-testid="students-capped" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
              {t('students.capped')}
            </p>
          )}
          <div data-testid="students-groups-bleed" className="-mx-4">
            <ChipRow testId="students-groups" label={t('students.groupsTitle')}>
              <FilterChip testId="students-filter-all" pressed={filters.group === 'all'} count={counts?.all ?? 0} onClick={() => narrow({ group: 'all' })}>
                {t('students.all')}
              </FilterChip>
              {groupList.map((g) => (
                <FilterChip
                  key={g.id}
                  testId={`students-filter-${g.id}`}
                  pressed={filters.group === g.id}
                  count={g.members}
                  swatch={KIND_DOT[g.kind]}
                  onClick={() => narrow({ group: filters.group === g.id ? 'all' : g.id })}
                >
                  {g.name}
                </FilterChip>
              ))}
              {noKinds.map((k) => (
                <FilterChip
                  key={k}
                  testId={`students-filter-no-${k}`}
                  pressed={filters.group === `no-kind:${k}`}
                  count={counts?.no_group[k] ?? 0}
                  onClick={() =>
                    narrow({
                      group: filters.group === `no-kind:${k}` ? 'all' : `no-kind:${k}`,
                    })
                  }
                >
                  {t('students.noKind', { kind: t(`students.kind.${k}`) })}
                </FilterChip>
              ))}
              {writable && (
                <FilterChip testId="students-group-new" pressed={false} onClick={() => setEditing('new')}>
                  {`+ ${t('students.newGroup')}`}
                </FilterChip>
              )}
            </ChipRow>
          </div>
          <div data-testid="students-chips-bleed" className="-mx-4 bg-surface-subtle">
            <ChipRow testId="students-chips" label={t('students.filter')}>
              <FilterChip
                testId="students-chip-attendance"
                pressed={filters.attendanceLow}
                count={counts?.low_attendance ?? 0}
                onClick={() => narrow({ attendanceLow: !filters.attendanceLow })}
              >
                {t('students.chip.attendance')}
              </FilterChip>
              <FilterChip testId="students-chip-average" pressed={filters.averageLow} count={counts?.low_average ?? 0} onClick={() => narrow({ averageLow: !filters.averageLow })}>
                {t('students.chip.average')}
              </FilterChip>
              <FilterChip testId="students-chip-muted" pressed={filters.muted} count={counts?.muted ?? 0} onClick={() => narrow({ muted: !filters.muted })}>
                {t('students.chip.muted')}
              </FilterChip>
              {feed.hasOfficialList && (
                <FilterChip testId="students-chip-unmatched" pressed={filters.unmatched} count={counts?.unmatched ?? 0} onClick={() => narrow({ unmatched: !filters.unmatched })}>
                  {t('students.chip.unmatched')}
                </FilterChip>
              )}
              {feed.riskEnabled && (
                <FilterChip testId="students-filter-risk" pressed={filters.atRisk} count={counts?.flagged ?? 0} onClick={() => narrow({ atRisk: !filters.atRisk })}>
                  {t('risk.filter')}
                </FilterChip>
              )}
              <FilterChip testId="students-toggle-average" pressed={showAverage} onClick={toggleAverage}>
                {t('students.toggle.average')}
              </FilterChip>
            </ChipRow>
          </div>
          <div data-testid="students-phone-sortbar" className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1">
            <div data-testid="students-phone-sort-wrap" className="min-w-0 shrink-0">
              <Select
                testId="students-phone-sort"
                variant="chip"
                label={t('students.sort.label')}
                value={sort.key}
                onChange={(e) => setSortChoice(e.target.value as SortChoice)}
                options={[
                  { value: 'name', label: t('students.sort.name') },
                  { value: 'attendance', label: t('students.sort.attendance') },
                  ...(showAverage ? [{ value: 'average', label: t('students.sort.average') }] : []),
                  {
                    value: 'participation',
                    label: t('students.sort.participation'),
                  },
                ]}
              />
            </div>
            {!selecting && openGroup && writable && (
              <Button testId="students-group-edit" variant="ghost" size="sm" onClick={() => setEditing(openGroup)}>
                {t('students.editGroup')}
              </Button>
            )}
            {!selecting && !openGroup && (
              <span data-testid="students-phone-hint" className="text-caption text-fg-muted">
                {t('students.phone.hint')}
              </span>
            )}
            {selecting && feed.rows.length > 0 && (
              <Button testId="students-select-all" variant="ghost" size="sm" onClick={() => setSelected(allLoadedOn ? new Set() : new Set(feed.rows.map((r) => r.id)))}>
                {allLoadedOn ? t('students.selectNone') : t('students.selectAll')}
              </Button>
            )}
          </div>

          {feed.isPending ? (
            <SkeletonText testId="students-loading" lines={5} />
          ) : feed.isError ? (
            <div data-testid="students-error-card" className="flex flex-col items-start gap-3">
              <FormError testId="students-error" message={t(errorMessageKey(feed.error))} />
              <Button testId="students-retry" variant="secondary" size="sm" onClick={feed.refetch}>
                {t('students.retry')}
              </Button>
            </div>
          ) : feed.rows.length === 0 ? (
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
          ) : (
            <>
              <ul ref={listRef} tabIndex={-1} data-testid="students-phone-list" aria-label={t('students.listLabel')} className="-mx-4 flex flex-col px-0 focus:outline-hidden">
                {feed.rows.map((r) => (
                  <PhoneRow
                    key={r.id}
                    row={r}
                    orgId={orgId}
                    classId={classId}
                    risk={riskById.get(r.id)}
                    showAverage={showAverage}
                    points={pointsOn ? (points.data ? String(totals.get(r.id) ?? '–') : '') : undefined}
                    selecting={selecting}
                    checked={selected.has(r.id)}
                    onToggle={() => toggle(r.id)}
                    onLongPress={() => startSelecting(r.id)}
                    onActions={() => setSheetFor(r.id)}
                  />
                ))}
              </ul>
              <div ref={sentinel} data-testid="students-phone-end" className="flex min-h-11 items-center justify-center">
                {hasMore && (
                  <Button testId="students-load-more" variant="secondary" size="sm" loading={loadingMore} onClick={loadMore}>
                    {t('orgs.loadMore')}
                  </Button>
                )}
              </div>
            </>
          )}
        </>
      )}

      {view === 'members' && selecting && (
        <div data-testid="students-bulk-dock" className={cn('sticky bottom-[var(--bottom-bar-height,0px)] z-20 -mx-4')}>
          <SelectionBar testId="students-bulk" countText={t('students.bulk.selected', { count: picked.length })} clearLabel={t('students.bulk.clear')} onClear={stopSelecting}>
            <Button
              testId="students-bulk-move"
              variant="on-dark"
              size="sm"
              icon="swap"
              disabled={!writable || picked.length === 0 || tooMany}
              onClick={() => a.setDialog(openDialog('move', picked, true))}
            >
              {t('students.bulk.addToGroup')}
            </Button>
            <Button
              testId="students-bulk-message"
              variant="on-dark"
              size="sm"
              icon="lock"
              disabled={!writable || picked.length === 0 || tooManyForMessage}
              onClick={() => a.setDialog(openDialog('message', picked, true))}
            >
              {t('students.bulk.message')}
            </Button>
            <Button
              testId="students-bulk-points"
              variant="on-dark"
              size="sm"
              icon="star"
              disabled={!writable || picked.length === 0 || tooMany}
              onClick={() => a.setDialog(openDialog('points', picked, true))}
            >
              {t('students.bulk.points')}
            </Button>
            <Button
              testId="students-bulk-mute"
              variant="on-dark"
              size="sm"
              icon="volumeOff"
              disabled={!canMute || picked.length === 0 || tooMany}
              onClick={() => a.setDialog(openDialog('mute', picked, true))}
            >
              {t('students.bulk.mute')}
            </Button>
            <Button
              testId="students-bulk-remove"
              variant="on-dark-danger"
              size="sm"
              icon="trash"
              disabled={!writable || picked.length === 0 || tooMany}
              onClick={() => a.setDialog(openDialog('remove', picked, true))}
            >
              {t('students.bulk.remove')}
            </Button>
            {tooManyForMessage && (
              <span data-testid="students-bulk-limit" role="status" className="text-caption text-inverse-fg/80">
                {t('students.bulk.tooMany', {
                  max: tooMany ? BULK_MAX : BULK_MESSAGE_MAX,
                })}
              </span>
            )}
          </SelectionBar>
        </div>
      )}

      <StudentSheet
        row={sheetRow}
        writable={writable}
        canMute={canMute}
        onClose={closeSheet}
        onProfile={() => {
          closeSheet()
          void navigate({
            to: '/workspace/$orgId/classes/$classId/students/$memberId',
            params: { orgId, classId, memberId: sheetRow!.id },
          })
        }}
        onMessage={() => {
          const id = sheetRow!.id
          afterSheet(() => a.setDialog(openDialog('message', [id])))
        }}
        onPlusOne={() => {
          a.plusOne.mutate({ row: sheetRow! })
          closeSheet()
        }}
        onMove={() => {
          const id = sheetRow!.id
          afterSheet(() => a.setDialog(openDialog('move', [id])))
        }}
        onMute={() => {
          a.muteOne.mutate({ row: sheetRow!, muted: !sheetRow!.muted })
          closeSheet()
        }}
        onRemove={() => {
          const id = sheetRow!.id
          afterSheet(() => a.setDialog(openDialog('remove', [id])))
        }}
      />
      <StudentDialogs classId={classId} groups={groupList} a={a} />
    </div>
  )
}
