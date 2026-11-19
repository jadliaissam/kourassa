import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { SocketError } from '../realtime/socket'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { totalsQuery } from '../workspace/participation-api'
import { ParticipationModal } from './ParticipationModal'
import { CorrectionModal } from './CorrectionModal'
import { JustificationsPanel } from './Justifications'
import { cancelLeave, closeSession, flagsQuery, leaveRoster, markPresent, rosterQuery, sessionError, type RosterRow } from '../workspace/attendance-api'

// The live roster (M1-T14): the session's expected students with their
// status as it happens, "Marquer présent" in one tap, and the close. The
// same page is the laptop's and the phone remote's (the projector's
// "Télécommande" QR opens it): every screen is attached to the session's
// staff channel, so they stay in sync. Spec: docs/specs/attendance.md.

const route = getRouteApi('/workspace/$orgId/classes/$classId/sessions/$sessionId/live')

type Filter = 'all' | 'missing' | 'present' | 'late'
const FILTERS: Filter[] = ['all', 'missing', 'present', 'late']

const MARK_ERRORS: Record<string, MessageKey> = { invalid_member: 'live.error.notExpected' }

const TONE = { present: 'success', late: 'warning', excused: 'brand', absent: 'danger' } as const

function matches(row: RosterRow, filter: Filter): boolean {
  if (filter === 'all') return true
  if (filter === 'missing') return row.status === null || row.status === 'absent'
  return row.status === filter
}

/** Case- and accent-insensitive. */
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

export function LiveRosterPage() {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, sessionId } = route.useParams()
  const socket = useSocket()
  const qc = useQueryClient()
  const toast = useToast()
  const query = useQuery(rosterQuery(socket, sessionId))
  const r = query.data
  const { refetch } = query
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
  const close = useMutation({
    mutationFn: () => closeSession(qc, classId, sessionId),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('attendance.done.close') })
      void refetch()
    },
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
  const totals = useMemo(() => {
    const byMember = new Map<string, string>()
    for (const x of totalsData ?? []) {
      const parts = [x.plus ? `+${x.plus}` : '', x.minus ? `−${x.minus}` : ''].filter(Boolean)
      if (parts.length) byMember.set(x.member_id, parts.join(' '))
    }
    return byMember
  }, [totalsData])

  const counts = useMemo(() => {
    const c = { present: 0, late: 0, missing: 0 }
    for (const m of r?.members ?? []) {
      if (m.status === 'present') c.present++
      else if (m.status === 'late') c.late++
      else if (m.status === null || m.status === 'absent') c.missing++
    }
    return c
  }, [r])
  const rows = useMemo(() => {
    const q = fold(search.trim())
    return (r?.members ?? []).filter((m) => matches(m, filter) && (!q || fold(m.name).includes(q)))
  }, [r, filter, search])

  const open = r?.status === 'open' && !r.read_only
  // Corrections (M1-T17): open or closed, not read-only.
  const correctable = !!r && r.status !== 'planned' && !r.read_only
  const [correcting, setCorrecting] = useState<RosterRow | null>(null)
  const flags = useQuery({ ...flagsQuery(classId, sessionId, r?.status === 'open'), enabled: !!r && r.status !== 'planned' }).data ?? []
  const list = (names: string[]) => new Intl.ListFormat(locale, { style: 'long', type: 'conjunction' }).format(names)
  const notFound = query.error instanceof SocketError && query.error.code === 'not_found'

  return (
    <main data-testid="live" className="flex min-h-dvh flex-col gap-4 bg-canvas p-4 text-fg sm:p-6">
      <header data-testid="live-head" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="live-heading" className="min-w-0">
          <h1 data-testid="live-title" className="truncate text-xl font-semibold sm:text-2xl">
            {r ? r.class_title : t('live.title')}
          </h1>
          {r && (
            <p data-testid="live-subtitle" className="text-sm text-fg-muted">
              {r.group_name || t('attendance.wholeClass')}
              {r.opened_at && ` · ${t('attendance.openWhen', { start: fmt.time(r.opened_at), end: fmt.time(r.ends_at) })}`}
            </p>
          )}
        </div>
        <div data-testid="live-actions" className="flex flex-wrap gap-2">
          {r && (
            <Badge testId="live-status" tone={r.status === 'open' ? 'success' : 'neutral'}>
              {t(`attendance.status.${r.status}`)}
            </Badge>
          )}
          {open && (
            <Link
              data-testid="live-project"
              to="/workspace/$orgId/classes/$classId/sessions/$sessionId/projector"
              params={{ orgId, classId, sessionId }}
              className={buttonClasses('secondary', 'sm')}
            >
              <Icon testId="live-project-icon" name="monitor" className="size-4" />
              {t('projector.open')}
            </Link>
          )}
          {open && (
            <Button testId="live-close" variant="danger" size="sm" onClick={() => setConfirming(true)}>
              {t('attendance.close')}
            </Button>
          )}
          <Link
            data-testid="live-back"
            to="/workspace/$orgId/classes/$classId"
            params={{ orgId, classId }}
            search={{ tab: 'attendance' }}
            className={buttonClasses('ghost', 'sm')}
          >
            {t('projector.back')}
          </Link>
        </div>
      </header>

      {query.isPending ? (
        <SkeletonText testId="live-loading" lines={6} />
      ) : notFound ? (
        <FormError testId="live-not-found" message={t('projector.notFound')} />
      ) : !r ? (
        <FormError testId="live-error" message={t('projector.error')} />
      ) : (
        <>
          {!open && (
            <p data-testid="live-closed" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
              {r.read_only ? t('projector.readOnly') : r.status === 'planned' ? t('projector.notStarted') : t('projector.closed')}
            </p>
          )}
          <dl data-testid="live-counts" className="grid grid-cols-3 gap-2 text-center">
            {(['present', 'late', 'missing'] as const).map((k) => (
              <div key={k} data-testid={`live-count-${k}`} className="rounded-xl border border-border bg-surface px-2 py-3">
                <dt data-testid={`live-count-${k}-label`} className="text-xs text-fg-muted">
                  {t(`live.count.${k}`)}
                </dt>
                <dd data-testid={`live-count-${k}-value`} className="text-2xl font-semibold tabular-nums">
                  {fmt.number(counts[k])}
                </dd>
              </div>
            ))}
          </dl>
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
          <div data-testid="live-tools" className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div data-testid="live-filters" role="group" aria-label={t('live.filter')} className="flex flex-wrap gap-1">
              {FILTERS.map((f) => (
                <Button
                  key={f}
                  testId={`live-filter-${f}`}
                  size="sm"
                  variant={filter === f ? 'primary' : 'secondary'}
                  aria-pressed={filter === f}
                  onClick={() => setFilter(f)}
                >
                  {t(`live.filter.${f}`)}
                </Button>
              ))}
            </div>
            <div data-testid="live-search-wrap" className="sm:ms-auto sm:w-64">
              <Input testId="live-search" label={t('live.search')} type="search" value={search} onChange={(e) => setSearch(e.target.value)} />
            </div>
          </div>
          {rows.length === 0 ? (
            <p data-testid="live-empty" className="py-8 text-center text-sm text-fg-muted">
              {r.members.length === 0 ? t('live.noStudents') : t('live.noMatch')}
            </p>
          ) : (
            <ul data-testid="live-list" className="flex flex-col divide-y divide-border rounded-xl border border-border bg-surface">
              {rows.map((m) => {
                const id = `live-row-${m.member_id}`
                return (
                  <li key={m.member_id} data-testid={id} className="flex items-center justify-between gap-3 px-3 py-2.5">
                    <button
                      type="button"
                      data-testid={`${id}-name`}
                      onClick={() => setMarking({ id: m.member_id, name: m.name })}
                      aria-label={
                        totals.get(m.member_id)
                          ? t('participation.openWithTotals', { name: m.name, totals: totals.get(m.member_id)! })
                          : t('participation.open', { name: m.name })
                      }
                      className="flex min-w-0 items-center gap-2 rounded-md text-start font-medium hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
                    >
                      <span data-testid={`${id}-name-text`} className="truncate">
                        {m.name}
                      </span>
                      {totals.get(m.member_id) && (
                        <span data-testid={`${id}-participation`} className="shrink-0 text-xs font-normal text-fg-muted tabular-nums" dir="ltr">
                          {totals.get(m.member_id)}
                        </span>
                      )}
                    </button>
                    <div data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-1 pointer-coarse:gap-3">
                      {m.status ? (
                        <Badge testId={`${id}-status`} tone={TONE[m.status]}>
                          {m.checked_in_at
                            ? t('checkIn.recordAt', { status: t(`checkIn.status.${m.status}`), time: fmt.time(m.checked_in_at) })
                            : t(`checkIn.status.${m.status}`)}
                          {m.source === 'manual' && ` · ${t('live.manual')}`}
                        </Badge>
                      ) : open ? (
                        <Button
                          testId={`${id}-mark`}
                          size="sm"
                          variant="secondary"
                          loading={mark.isPending && mark.variables === m.member_id}
                          disabled={mark.isPending}
                          onClick={() => mark.mutate(m.member_id)}
                        >
                          <Icon testId={`${id}-mark-icon`} name="check" className="size-4" />
                          {t('live.markPresent')}
                        </Button>
                      ) : (
                        <Badge testId={`${id}-status`} tone="neutral">
                          {t('live.notYet')}
                        </Badge>
                      )}
                      {correctable && (
                        <Button testId={`${id}-correct`} size="sm" variant="ghost" aria-label={t('correction.open', { name: m.name })} onClick={() => setCorrecting(m)}>
                          {t('correction.action')}
                        </Button>
                      )}
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}
      {/* The session's justifications, decided ones included (they leave the Présence tab once decided). */}
      <div data-testid="live-justifications" className="mt-6 empty:hidden">
        <JustificationsPanel classId={classId} sessionId={sessionId} readOnly={!!r?.read_only} />
      </div>
      <CorrectionModal classId={classId} sessionId={sessionId} row={correcting} onClose={() => setCorrecting(null)} />
      <ParticipationModal classId={classId} sessionId={sessionId} member={marking} onClose={() => setMarking(null)} />
      <ConfirmModal
        testId="live-confirm"
        open={confirming}
        title={t('attendance.close')}
        body={t('attendance.closeBody')}
        confirmLabel={t('attendance.close')}
        pending={close.isPending}
        onConfirm={() => close.mutate()}
        onClose={() => setConfirming(false)}
      />
    </main>
  )
}

