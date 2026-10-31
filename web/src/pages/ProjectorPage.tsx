import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { SocketError } from '../realtime/socket'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { Skeleton } from '../ui/Skeleton'
import { leaveProjector, nextRefreshMs, projectorQuery, type ProjectorState } from '../workspace/attendance-api'

// The projector (M1-T12): full screen, for the classroom. The QR code and
// the typed code rotate every step (the query refetches at the step's end),
// check-ins arrive on the projector channel and patch the counts and ticker
// at once. Spec: docs/specs/attendance.md.

// The QR renderer is a lazy chunk (ROADMAP 2.7).
const QrCode = lazy(() => import('../ui/QrCode'))

const route = getRouteApi('/workspace/$orgId/classes/$classId/sessions/$sessionId/projector')

/** Seconds until the late window ends, on the server's clock; ticks every second. */
function useLateCountdown(p: ProjectorState | undefined): number | null {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1_000)
    return () => clearInterval(id)
  }, [])
  if (!p?.opened_at) return null
  // Measured once per answer: a pushed check-in does not move it.
  const skew = Date.parse(p.now) - p.fetched_at
  const lateAt = Date.parse(p.opened_at) + p.late_after_minutes * 60_000
  return Math.max(0, Math.ceil((lateAt - (now + skew)) / 1_000))
}

/** Stable keys: a pushed tick does not remount (and re-animate) the others. */
function tickerKeys(ticker: ProjectorState['ticker']): [ProjectorState['ticker'][number], string][] {
  const seen = new Map<string, number>()
  // Counted from the oldest, so a new tick at the head changes no other key.
  return ticker
    .toReversed()
    .map((tick): [ProjectorState['ticker'][number], string] => {
      const base = `${tick.at}|${tick.status}|${tick.name ?? ''}`
      const n = (seen.get(base) ?? 0) + 1
      seen.set(base, n)
      return [tick, `${base}|${n}`]
    })
    .toReversed()
}

function mmss(seconds: number): string {
  const m = Math.floor(seconds / 60)
  const s = seconds % 60
  return `${m}:${String(s).padStart(2, '0')}`
}

export function ProjectorPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, sessionId } = route.useParams()
  const socket = useSocket()
  const query = useQuery(projectorQuery(socket, sessionId))
  const p = query.data
  // A new connection has no projector channel (it is not a subscribed
  // topic, so the socket's refetch skips it): ask again, which attaches.
  const { status } = useSocketState()
  const { refetch } = query
  // The next code: a little after the step ends. Keyed on the answer, so
  // pushed check-ins (cache patches) leave the timer alone.
  const refreshIn = p ? nextRefreshMs(p) : null
  useEffect(() => {
    if (refreshIn === null) return
    const id = setTimeout(() => void refetch(), refreshIn)
    return () => clearTimeout(id)
  }, [p?.fetched_at, refetch]) // eslint-disable-line react-hooks/exhaustive-deps -- once per answer
  // A failed ask (timeout, retries spent) is asked again a little later.
  useEffect(() => {
    if (!query.isError) return
    const id = setTimeout(() => void refetch(), 5_000)
    return () => clearTimeout(id)
  }, [query.isError, query.errorUpdatedAt, refetch])
  // Leaving the page detaches the projector channel.
  useEffect(() => () => leaveProjector(socket), [socket])
  const seenOnline = useRef(false)
  useEffect(() => {
    if (status !== 'online') return
    if (seenOnline.current) void refetch()
    seenOnline.current = true
  }, [status, refetch])
  const lateIn = useLateCountdown(p)
  const [remote, setRemote] = useState(false)
  const remoteUrl = `${window.location.origin}/workspace/${orgId}/classes/${classId}/sessions/${sessionId}/live`
  const open = p?.status === 'open' && p.code && p.url
  const why = !p ? 'projector.closed' : p.read_only ? 'projector.readOnly' : p.status === 'planned' ? 'projector.notStarted' : 'projector.closed'

  const fullscreen = () => {
    // Refused (a policy, an iframe): the page stays as it is.
    if (document.fullscreenElement) document.exitFullscreen().catch(() => undefined)
    else document.documentElement.requestFullscreen?.().catch(() => undefined)
  }

  return (
    <main data-testid="projector" className="flex min-h-dvh flex-col gap-6 bg-canvas p-4 text-fg sm:p-8">
      <header data-testid="projector-head" className="flex flex-wrap items-center justify-between gap-3">
        <div data-testid="projector-heading" className="min-w-0">
          <h1 data-testid="projector-title" className="truncate text-2xl font-semibold sm:text-3xl">
            {p ? p.class_title : t('projector.heading')}
          </h1>
          {p && (
            <p data-testid="projector-group" className="text-lg text-fg-muted">
              {p.group_name || t('attendance.wholeClass')}
            </p>
          )}
        </div>
        <div data-testid="projector-actions" className="flex flex-wrap gap-2">
          <Button testId="projector-remote" variant="secondary" size="sm" onClick={() => setRemote(true)}>
            {t('projector.remote')}
          </Button>
          <Button testId="projector-fullscreen" variant="secondary" size="sm" onClick={fullscreen}>
            <Icon testId="projector-fullscreen-icon" name="monitor" className="size-4" />
            {t('projector.fullscreen')}
          </Button>
          <Link
            data-testid="projector-back"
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
        <Skeleton testId="projector-loading" className="mx-auto aspect-square w-full max-w-md" />
      ) : query.isError && !p ? (
        <EmptyState
          testId="projector-error"
          icon="calendar"
          title={t(query.error instanceof SocketError && query.error.code === 'not_found' ? 'projector.notFound' : 'projector.error')}
        />
      ) : (
        <div data-testid="projector-body" className="grid flex-1 gap-8 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
          <section data-testid="projector-checkin" aria-labelledby="projector-scan" className="flex flex-col items-center justify-center gap-5">
            {open ? (
              <>
                <h2 id="projector-scan" data-testid="projector-scan" className="text-center text-xl font-medium">
                  {t('projector.scan')}
                </h2>
                <div data-testid="projector-qr-frame" className="w-full max-w-[min(58vh,34rem)] rounded-2xl bg-qr-light p-4 shadow-md">
                  <Suspense fallback={<Skeleton testId="projector-qr-loading" className="aspect-square w-full" />}>
                    <QrCode testId="projector-qr" value={p.url!} label={t('projector.qrLabel')} className="aspect-square w-full" />
                  </Suspense>
                </div>
                <p data-testid="projector-code-label" className="text-lg text-fg-muted">
                  {t('projector.codeLabel')}
                </p>
                <p data-testid="projector-code" dir="ltr" className="font-mono text-6xl font-bold tracking-[0.3em] text-accent sm:text-7xl">
                  {p.code!.code}
                </p>
              </>
            ) : (
              <EmptyState testId="projector-closed" icon="calendar" title={t(why)} />
            )}
          </section>

          <section data-testid="projector-side" aria-label={t('projector.live')} className="flex flex-col gap-6">
            <div data-testid="projector-counts" className="grid grid-cols-2 gap-4">
              <div data-testid="projector-present" className="rounded-2xl border border-border bg-surface p-4 text-center">
                <p data-testid="projector-present-count" className="text-5xl font-bold text-success-fg">
                  {fmt.number(p!.present)}
                </p>
                <p data-testid="projector-present-label" className="text-fg-muted">
                  {t('projector.present')}
                </p>
              </div>
              <div data-testid="projector-late" className="rounded-2xl border border-border bg-surface p-4 text-center">
                <p data-testid="projector-late-count" className="text-5xl font-bold text-warning-fg">
                  {fmt.number(p!.late)}
                </p>
                <p data-testid="projector-late-label" className="text-fg-muted">
                  {t('projector.late')}
                </p>
              </div>
            </div>
            {open && lateIn !== null && (
              <p data-testid="projector-countdown" role="timer" className={cn('text-center text-xl font-medium', lateIn === 0 && 'text-warning-fg')}>
                {lateIn > 0 ? t('projector.lateIn', { time: mmss(lateIn) }) : t('projector.lateNow')}
              </p>
            )}
            <div data-testid="projector-ticker" className="flex min-h-0 flex-1 flex-col gap-2">
              <h2 data-testid="projector-ticker-title" className="text-lg font-medium">
                {t('projector.ticker')}
              </h2>
              {!p!.show_names ? (
                <p data-testid="projector-names-hidden" className="text-fg-muted">
                  {t('projector.namesHidden')}
                </p>
              ) : p!.ticker.length === 0 ? (
                <p data-testid="projector-ticker-empty" className="text-fg-muted">
                  {t('projector.tickerEmpty')}
                </p>
              ) : (
                <ul data-testid="projector-ticker-list" aria-live="polite" className="flex flex-wrap gap-2 overflow-hidden">
                  {tickerKeys(p!.ticker).map(([tick, key], i) => (
                    <li
                      key={key}
                      data-testid={`projector-tick-${i}`}
                      className={cn(
                        'rounded-full px-3 py-1 text-lg font-medium motion-safe:animate-fade-in',
                        tick.status === 'late' ? 'bg-warning-subtle text-warning-fg' : 'bg-success-subtle text-success-fg',
                      )}
                    >
                      {tick.name}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </section>
        </div>
      )}

      <Modal testId="projector-remote-modal" open={remote} onClose={() => setRemote(false)} title={t('projector.remoteTitle')} closeLabel={t('common.close')}>
        <div data-testid="projector-remote-body" className="flex flex-col items-center gap-4 p-5">
          <div data-testid="projector-remote-frame" className="w-full max-w-sm rounded-xl bg-qr-light p-3">
            <Suspense fallback={<Skeleton testId="projector-remote-loading" className="aspect-square w-full" />}>
              {remote && <QrCode testId="projector-remote-qr" value={remoteUrl} label={t('projector.remoteQrLabel')} className="aspect-square w-full" />}
            </Suspense>
          </div>
          <p data-testid="projector-remote-hint" className="text-center text-sm text-fg-muted">
            {t('projector.remoteHint')}
          </p>
        </div>
      </Modal>
    </main>
  )
}
