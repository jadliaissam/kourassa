import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { CancelSessionDialog } from '../attendance/CancelSession'
import { LiveStepper } from '../attendance/LiveStepper'
import { meQuery } from '../auth/session'
import { PageHeader } from '../layouts/PageHeader'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { SocketError } from '../realtime/socket'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { StackedProgressBar } from '../ui/ProgressBar'
import { SearchField } from '../ui/SearchField'
import { StickyActionBar } from '../ui/StickyActionBar'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { useNow } from '../ui/useNow'
import { totalsQuery } from '../workspace/participation-api'
import { ParticipationModal } from './ParticipationModal'
import { CorrectionModal } from './CorrectionModal'
import { JustificationsPanel } from './Justifications'
import { cancellable, cancelLeave, closeSession, currentSessionsQuery, flagsQuery, leaveRoster, markPresent, rosterQuery, sessionError, verifySession, type RosterRow } from '../workspace/attendance-api'

// The live session (M1-T14, redesigned UX5-T03): the session's expected
// students with their status as it happens, "Marquer présent" in one tap,
// the corrections, the close, the cancel (H-T01s) and, for a session the system opened or closed,
// the confirmation. The same page is the laptop's and the phone remote's
// (the projector's "Télécommande" QR opens it): every screen is attached to
// the session's staff channel, so they stay in sync. On a phone the list can
// be stepped through one student at a time (LiveStepper). Spec:
// docs/specs/attendance.md.

const route = getRouteApi('/workspace/$orgId/classes/$classId/sessions/$sessionId/live')

type Filter = 'all' | 'missing' | 'present' | 'late' | 'excused'
const FILTERS: Filter[] = ['all', 'missing', 'present', 'late', 'excused']

const MARK_ERRORS: Record<string, MessageKey> = { invalid_member: 'live.error.notExpected' }

const TONE = { present: 'success', late: 'warning', excused: 'brand', absent: 'danger' } as const

function matches(row: RosterRow, filter: Filter): boolean {
  if (filter === 'all') return true
  if (filter === 'missing') return row.status === null || row.status === 'absent'
  return row.status === filter
}

/** Case- and accent-insensitive. */
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** The row's grid: student, status, arrival, participation, actions (desktop); stacked on a phone. */
const ROW_GRID = 'max-md:grid max-md:grid-cols-[minmax(0,1fr)_auto] max-md:items-center max-md:gap-x-3 max-md:gap-y-1 md:grid md:grid-cols-[minmax(0,2fr)_7.5rem_minmax(0,1.4fr)_5rem_13rem] md:items-center md:gap-x-4'

export function LiveRosterPage() {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, sessionId } = route.useParams()
  const navigate = useNavigate()
  const socket = useSocket()
  const qc = useQueryClient()
  const toast = useToast()
  const phone = useIsPhone()
  const query = useQuery(rosterQuery(socket, sessionId))
  const r = query.data
  const { refetch } = query
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  // A new connection has no staff channel: ask again, which attaches.
  const { status } = useSocketState()
  const seenOnline = useRef(false)
  useEffect(() => {
    if (status !== 'online') return
    if (seenOnline.current) void refetch()
    seenOnline.current = true
  }, [status, refetch])
  useEffect(() => {
    if (!query.isError) return
    const id = setTimeout(() => void refetch(), 5_000)
    return () => clearTimeout(id)
  }, [query.isError, query.errorUpdatedAt, refetch])
  // Leaving (or another session) detaches; a remount cancels the leave.
  useEffect(() => {
    cancelLeave()
    return () => leaveRoster(socket)
  }, [socket, sessionId])

  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [confirming, setConfirming] = useState(false)
  // The phone remote is in the URL (`?remote=1`): a reload or back keeps it.
  const stepping = route.useSearch().remote === true
  const setStepping = (on: boolean) =>
    void navigate({ to: '/workspace/$orgId/classes/$classId/sessions/$sessionId/live', params: { orgId, classId, sessionId }, search: on ? { remote: true } : {}, replace: true })
  const [stepIndex, setStepIndex] = useState(0)
  const close = useMutation({
    mutationFn: () => closeSession(qc, classId, sessionId),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('attendance.done.close') })
      void refetch()
    },
    onError: (err) => {
      setConfirming(false)
      toast.push({ kind: 'error', message: t(sessionError(err)?.key ?? 'errors.generic') })
    },
  })
  const verify = useMutation({
    mutationFn: () => verifySession(qc, classId, sessionId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('attendance.verified') })
      void refetch()
    },
    onError: (err) => toast.push({ kind: 'error', message: t(sessionError(err)?.key ?? 'errors.generic') }),
  })
  const mark = useMutation({
    mutationFn: (memberId: string) => markPresent(qc, classId, sessionId, memberId),
    onError: (err) => {
      toast.push({ kind: 'error', message: t(MARK_ERRORS[isApiError(err) ? err.code : ''] ?? sessionError(err)?.key ?? 'errors.generic') })
      // The session may have closed meanwhile: show it as it is.
      if (isApiError(err) && err.status === 409) void refetch()
    },
  })

  // Participation (M1-T16): tap a name for +1 / −1; the row shows the totals.
  const [marking, setMarking] = useState<{ id: string; name: string } | null>(null)
  const totalsData = useQuery(totalsQuery(classId)).data
  const totalsById = useMemo(() => new Map((totalsData ?? []).map((x) => [x.member_id, { plus: x.plus, minus: x.minus }])), [totalsData])
  const totals = useMemo(() => {
    const byMember = new Map<string, string>()
    for (const [id, x] of totalsById) {
      const parts = [x.plus ? `+${x.plus}` : '', x.minus ? `−${x.minus}` : ''].filter(Boolean)
      if (parts.length) byMember.set(id, parts.join(' '))
    }
    return byMember
  }, [totalsById])

  const counts = useMemo(() => {
    const c = { present: 0, late: 0, excused: 0, missing: 0 }
    for (const m of r?.members ?? []) {
      if (m.status === 'present') c.present++
      else if (m.status === 'late') c.late++
      else if (m.status === 'excused') c.excused++
      else c.missing++
    }
    return c
  }, [r])
  const total = r?.members.length ?? 0
  const rows = useMemo(() => {
    const q = fold(search.trim())
    return (r?.members ?? []).filter((m) => matches(m, filter) && (!q || fold(m.name).includes(q)))
  }, [r, filter, search])

  const locked = impersonating || !!r?.read_only
  // Cancelled (H-T01s): final; the records are shown, nothing is written. The
  // reason and date are in the owner's sessions list only (until a day past the end).
  const cancelled = r?.status === 'cancelled'
  const cancelInfo = useQuery({ ...currentSessionsQuery(classId), enabled: cancelled }).data?.find((s) => s.id === sessionId)
  const now = useNow([r?.ends_at])
  const canCancel = !!r && !locked && cancellable(r.status, r.ends_at, now)
  const [cancelling, setCancelling] = useState(false)
  const open = r?.status === 'open' && !locked
  // Corrections (M1-T17): open or closed, not read-only.
  const correctable = !!r && (r.status === 'open' || r.status === 'closed') && !locked
  const [correcting, setCorrecting] = useState<RosterRow | null>(null)
  const flags = useQuery({ ...flagsQuery(classId, sessionId, r?.status === 'open'), enabled: !!r && r.status !== 'planned' }).data ?? []
  const list = (names: string[]) => new Intl.ListFormat(locale, { style: 'long', type: 'conjunction' }).format(names)
  const notFound = query.error instanceof SocketError && query.error.code === 'not_found'
  const classHref = `/workspace/${encodeURIComponent(orgId)}/classes/${encodeURIComponent(classId)}`
  const toClass = (tab?: string) =>
    void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: tab ? { tab: 'attendance' } : undefined })
  const day = r ? fmt.shortDate(r.opened_at ?? r.ends_at) : ''
  const group = r ? r.group_name || t('attendance.wholeClass') : ''
  const pct = (n: number) => (total ? (n / total) * 100 : 0)
  const showStep = phone && stepping && !cancelled
  // The session's actions: in the header on a laptop, in the bar above the bottom edge on a phone.
  const projectLink = open && (
    <Link
      data-testid="live-project"
      to="/workspace/$orgId/classes/$classId/sessions/$sessionId/projector"
      params={{ orgId, classId, sessionId }}
      className={cn(buttonClasses(phone ? 'secondary' : 'primary', phone ? 'lg' : 'md'), phone && 'flex-1')}
    >
      <Icon testId="live-project-icon" name="monitor" size={16} />
      {t('projector.open')}
    </Link>
  )
  const closeButton = open && (
    <Button testId="live-close" size={phone ? 'lg' : 'md'} variant={phone ? 'danger' : 'danger-outline'} onClick={() => setConfirming(true)}>
      <Icon testId="live-close-icon" name="stop" size={15} />
      {t('attendance.close')}
    </Button>
  )

  const cancelButton = canCancel && (
    <Button testId="live-cancel" size={phone ? 'lg' : 'md'} variant="danger-outline" onClick={() => setCancelling(true)}>
      <Icon testId="live-cancel-icon" name="close" size={15} />
      {t('attendance.cancel.action')}
    </Button>
  )

  return (
    <main data-testid="live" className="mx-auto flex min-h-dvh w-full max-w-7xl flex-col bg-canvas p-4 text-fg max-md:pb-0 md:px-7 md:py-6">
      <PageHeader
        testId="live-head"
        breadcrumb={
          <Breadcrumb
            testId="live-crumbs"
            label={t('class.breadcrumb')}
            items={[
              { id: 'class', label: r ? r.class_title : t('live.title'), href: classHref },
              { id: 'presence', label: t('class.tab.attendance'), href: `${classHref}?tab=attendance` },
              { id: 'session', label: t('live.crumb.session') },
            ]}
            onNavigate={(item) => toClass(item.id === 'presence' ? 'attendance' : undefined)}
          />
        }
        title={r ? `${group} · ${day}` : t('live.title')}
        titleAside={
          r && (
            <Badge testId="live-status" tone={r.status === 'open' ? 'success' : r.status === 'planned' ? 'accent' : cancelled ? 'danger' : 'neutral'} dot={r.status === 'open'}>
              {t(`attendance.status.${r.status}`)}
            </Badge>
          )
        }
        meta={
          r?.opened_at
            ? [
                <span key="time" data-testid="live-subtitle" className="inline-flex items-center gap-1.5">
                  <Icon testId="live-subtitle-icon" name="clock" size={15} />
                  {fmt.time(r.opened_at)} – {fmt.time(r.ends_at)} · {t('attendance.lateAfter', { minutes: fmt.number(r.late_after_minutes) })}
                </span>,
                r.auto_opened && (
                  <span key="auto" data-testid="live-auto-opened" className="inline-flex items-center gap-1.5">
                    <Icon testId="live-auto-opened-icon" name="repeat" size={15} />
                    {t('attendance.live.autoOpened')}
                  </span>
                ),
                r.status === 'open' && (
                  <span key="autoclose" data-testid="live-auto-close">
                    {t('live.autoClose', { time: fmt.time(r.ends_at) })}
                  </span>
                ),
              ].filter(Boolean)
            : undefined
        }
        actions={phone ? undefined : <>{projectLink}{closeButton}{cancelButton}</>}
      />

      {query.isPending ? (
        <SkeletonText testId="live-loading" lines={6} />
      ) : notFound ? (
        <FormError testId="live-not-found" message={t('projector.notFound')} />
      ) : !r ? (
        <FormError testId="live-error" message={t('projector.error')} />
      ) : (
        <div data-testid="live-body" className="flex flex-col gap-4">
          {cancelled && (
            <InfoBanner testId="live-cancelled" tone="danger" title={t('attendance.cancel.state')} live="status">
              {t('attendance.cancel.kept')}
              {cancelInfo?.cancel_reason && (
                <span data-testid="live-cancel-reason" className="block break-words">
                  {t('attendance.cancel.reasonLine', { reason: `\u2068${cancelInfo.cancel_reason}\u2069` })}
                </span>
              )}
              {cancelInfo?.cancelled_at && (
                <span data-testid="live-cancelled-at" className="block">
                  {t('attendance.cancel.at', { date: fmt.dateTime(cancelInfo.cancelled_at, 'short') })}
                </span>
              )}
            </InfoBanner>
          )}
          {!open && !cancelled && (
            <p data-testid="live-closed" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-body-sm text-fg-muted">
              {locked ? t('projector.readOnly') : r.status === 'planned' ? t('projector.notStarted') : t('projector.closed')}
            </p>
          )}
          {r.to_verify && r.status === 'closed' && (
            <InfoBanner
              testId="live-verify"
              tone="warning"
              title={t('attendance.toVerify')}
              live="none"
              actions={
                !locked && (
                  <Button testId="live-verify-confirm" size="sm" variant="secondary" loading={verify.isPending} onClick={() => verify.mutate()}>
                    {t('attendance.verify')}
                  </Button>
                )
              }
            >
              {t('live.verify.body')}
            </InfoBanner>
          )}
          <section data-testid="live-panel" aria-label={t('projector.live')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-4">
            <dl data-testid="live-counts" className="grid grid-cols-4 gap-1.5 text-start md:gap-3">
              {(
                [
                  ['present', 'bg-success-subtle text-success-fg'],
                  ['late', 'bg-warning-subtle text-warning-fg'],
                  ['excused', 'bg-accent-subtle text-accent-fg-strong'],
                  ['missing', 'bg-neutral-subtle text-fg-secondary'],
                ] as const
              ).map(([k, tone]) => (
                <div key={k} data-testid={`live-count-${k}`} className={cn('rounded-xl px-4 py-3 max-md:px-1.5 max-md:py-2 max-md:text-center', tone)}>
                  <dd data-testid={`live-count-${k}-value`} className="font-display text-display tabular-nums max-md:text-title-2">
                    {fmt.number(counts[k])}
                  </dd>
                  <dt data-testid={`live-count-${k}-label`} className="text-body-sm font-semibold max-md:text-caption max-md:leading-tight">
                    {t(`live.count.${k}`)}
                  </dt>
                </div>
              ))}
            </dl>
            <StackedProgressBar
              testId="live-progress"
              label={t('projector.live')}
              valueText={t('attendance.live.counts', { present: fmt.number(counts.present), late: fmt.number(counts.late) })}
              segments={[
                { value: pct(counts.present), tone: 'success' },
                { value: pct(counts.late), tone: 'warning-bright' },
                { value: pct(counts.excused), tone: 'accent-muted' },
              ]}
            />
            {phone && open && (
              <Button testId={showStep ? 'live-remote-exit' : 'live-remote'} variant={showStep ? 'secondary' : 'dark'} size="lg" onClick={() => setStepping(!showStep)}>
                <Icon testId="live-remote-icon" name={showStep ? 'list' : 'hand'} size={16} />
                {t(showStep ? 'live.remote.exit' : 'live.remote')}
              </Button>
            )}
            {/* The phone's (and the remote's): apart from the bar's close, which it must not be taken for. */}
            {phone && cancelButton}
            <div data-testid="live-tools" className="flex flex-col gap-3 md:flex-row md:items-center">
              <div data-testid="live-filters" role="group" aria-label={t('live.filter')} className="flex flex-wrap gap-2">
                {FILTERS.map((f) => (
                  <FilterChip
                    key={f}
                    testId={`live-filter-${f}`}
                    pressed={filter === f}
                    count={fmt.number(f === 'all' ? total : f === 'missing' ? counts.missing : counts[f])}
                    onClick={() => setFilter(f)}
                  >
                    {t(`live.filter.${f}`)}
                  </FilterChip>
                ))}
              </div>
              <div data-testid="live-search-wrap" className="flex items-center gap-2 md:ms-auto md:w-72">
                <SearchField testId="live-search" label={t('live.search')} placeholder={t('live.search')} variant="filled" value={search} onChange={setSearch} className="flex-1" />
              </div>
            </div>
            {flags.length > 0 && (
              <section data-testid="live-flags" aria-labelledby="live-flags-title" className="rounded-xl border border-warning-fg/30 bg-warning-subtle p-3 text-sm text-warning-fg">
                <h2 data-testid="live-flags-title" id="live-flags-title" className="font-semibold">
                  {t('flags.title')}
                </h2>
                <p data-testid="live-flags-hint" className="mb-2 text-xs">
                  {t('flags.hint')}
                </p>
                <ul data-testid="live-flags-list" className="flex flex-col gap-1">
                  {flags.map((f, i) => (
                    <li key={`${f.kind}-${i}`} data-testid={`live-flag-${i}`}>
                      {t('flags.line', { kind: t(`flags.kind.${f.kind}`), names: list(f.members.map((m) => m.name)) })}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {showStep ? (
              <LiveStepper
                classId={classId}
                sessionId={sessionId}
                rows={rows}
                index={stepIndex}
                onIndexChange={setStepIndex}
                open={open}
                locked={!correctable}
                totals={totalsById}
                counts={counts}
              />
            ) : rows.length === 0 ? (
              <p data-testid="live-empty" className="py-8 text-center text-sm text-fg-muted">
                {r.members.length === 0 ? t('live.noStudents') : t('live.noMatch')}
              </p>
            ) : (
              <div data-testid="live-table" className="overflow-hidden rounded-xl border border-border">
                <div data-testid="live-table-head" aria-hidden="true" className="hidden border-b border-border bg-surface-subtle px-4 py-2 text-body-sm font-semibold text-fg-muted md:grid md:grid-cols-[minmax(0,2fr)_7.5rem_minmax(0,1.4fr)_5rem_13rem] md:items-center md:gap-x-4">
                  <span data-testid="live-col-student">{t('live.col.student')}</span>
                  <span data-testid="live-col-status">{t('live.col.status')}</span>
                  <span data-testid="live-col-arrival">{t('live.col.arrival')}</span>
                  <span data-testid="live-col-participation">{t('live.col.participation')}</span>
                  <span data-testid="live-col-actions" />
                </div>
                <ul data-testid="live-list" className="flex flex-col divide-y divide-divider">
                  {rows.map((m) => {
                    const id = `live-row-${m.member_id}`
                    const source = m.source === 'manual' ? t('live.manual') : m.source === 'qr' || m.source === 'code' ? t(`live.source.${m.source}`) : null
                    const arrival = [m.checked_in_at ? fmt.time(m.checked_in_at) : null, source].filter(Boolean).join(' · ')
                    const pts = totals.get(m.member_id)
                    return (
                      <li key={m.member_id} data-testid={id} className={cn('px-4 py-2.5', ROW_GRID)}>
                        <button
                          type="button"
                          data-testid={`${id}-name`}
                          disabled={cancelled}
                          onClick={() => setMarking({ id: m.member_id, name: m.name })}
                          aria-label={pts ? t('participation.openWithTotals', { name: m.name, totals: pts }) : t('participation.open', { name: m.name })}
                          className="flex min-w-0 items-center gap-2.5 rounded-md text-start font-semibold enabled:hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
                        >
                          <Avatar testId={`${id}-avatar`} name={m.name} toneKey={m.member_id} size={32} />
                          <span data-testid={`${id}-name-text`} className="truncate">
                            {m.name}
                          </span>
                        </button>
                        <div data-testid={`${id}-facts`} className="flex min-w-0 items-center gap-2 max-md:col-start-1 max-md:row-start-2 md:contents">
                        {m.status ? (
                          <Badge testId={`${id}-status`} tone={TONE[m.status]} className="justify-self-start">
                            {t(`checkIn.status.${m.status}`)}
                          </Badge>
                        ) : (
                          <Badge testId={`${id}-status`} tone="neutral" className="justify-self-start">
                            {t('live.notYet')}
                          </Badge>
                        )}
                        <span data-testid={`${id}-arrival`} className="truncate text-body-sm text-fg-muted max-md:text-caption">
                          {arrival || '–'}
                        </span>
                        </div>
                        <span data-testid={`${id}-participation`} dir="ltr" className={cn('text-body-sm tabular-nums text-fg-muted max-md:hidden', 'text-start')}>
                          {pts ?? '–'}
                        </span>
                        <div data-testid={`${id}-actions`} className="flex shrink-0 items-center justify-end gap-1 pointer-coarse:gap-3 max-md:col-start-2 max-md:row-span-2 max-md:row-start-1">
                          {!m.status && open && (
                            <Button
                              testId={`${id}-mark`}
                              size="sm"
                              variant="secondary"
                              loading={mark.isPending && mark.variables === m.member_id}
                              disabled={mark.isPending}
                              onClick={() => mark.mutate(m.member_id)}
                            >
                              <Icon testId={`${id}-mark-icon`} name="check" size={15} />
                              <span data-testid={`${id}-mark-text`} className="max-md:sr-only">{t('live.markPresent')}</span>
                            </Button>
                          )}
                          {correctable && (
                            <Button testId={`${id}-correct`} size="sm" variant="ghost" aria-label={t('correction.open', { name: m.name })} className={cn(!m.status && open && 'max-md:hidden')} onClick={() => setCorrecting(m)}>
                              {t('correction.action')}
                            </Button>
                          )}
                        </div>
                      </li>
                    )
                  })}
                </ul>
                <p data-testid="live-shown" className="border-t border-divider px-4 py-2 text-caption text-fg-muted">
                  {t('live.shown', { shown: fmt.number(rows.length), total: fmt.number(total) })}
                </p>
              </div>
            )}
          </section>
        </div>
      )}
      {/* The session's justifications, decided ones included (they leave the Présence tab once decided). */}
      <div data-testid="live-justifications" className="mt-6 empty:hidden">
        <JustificationsPanel classId={classId} sessionId={sessionId} readOnly={locked} />
      </div>
      {phone && open && (
        <StickyActionBar testId="live-actions" label={t('live.actions')} className="-mx-4 mt-4">
          {projectLink}
          {closeButton}
        </StickyActionBar>
      )}
      <CorrectionModal classId={classId} sessionId={sessionId} row={cancelled ? null : correcting} onClose={() => setCorrecting(null)} />
      <ParticipationModal classId={classId} sessionId={sessionId} member={cancelled ? null : marking} onClose={() => setMarking(null)} />
      <ConfirmModal
        testId="live-confirm"
        open={confirming && open}
        title={t('attendance.close')}
        body={t('attendance.closeBody')}
        confirmLabel={t('attendance.close')}
        pending={close.isPending}
        onConfirm={() => close.mutate()}
        onClose={() => setConfirming(false)}
      />
      {cancelling && canCancel && <CancelSessionDialog testId="live-cancel-dialog" classId={classId} sessionId={sessionId} onClose={() => setCancelling(false)} />}
    </main>
  )
}
