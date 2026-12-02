import { useQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { formatDuration } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { meQuery } from '../auth/session'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { SocketError } from '../realtime/socket'
import { Button } from '../ui/Button'
import { CodeChars } from '../ui/CodeChars'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Kbd } from '../ui/Kbd'
import { MediaImage } from '../ui/MediaImage'
import { PersonName } from '../ui/PersonName'
import { RingTimer } from '../ui/charts'
import { Skeleton } from '../ui/Skeleton'
import { leaveProjector, nextRefreshMs, projectorQuery, type ProjectorState } from '../workspace/attendance-api'
import { classQuery } from '../workspace/classes-api'

// The projector (M1-T12): full screen, for the classroom. The QR code and
// the typed code rotate every step (the query refetches at the step's end),
// check-ins arrive on the projector channel and patch the counts and ticker
// at once. Spec: docs/specs/attendance.md.

// The QR renderer is a lazy chunk (ROADMAP 2.7).
const QrCode = lazy(() => import('../ui/QrCode'))

const route = getRouteApi('/workspace/$orgId/classes/$classId/sessions/$sessionId/projector')

/** The server's clock, on the page's: ticks every second. The skew is measured once per answer, so a pushed check-in does not move it. */
function useServerNow(p: ProjectorState | undefined): number | null {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1_000)
    return () => clearInterval(id)
  }, [])
  if (!p) return null
  return now + (Date.parse(p.now) - p.fetched_at)
}

const secondsUntil = (at: number, now: number) => Math.max(0, Math.ceil((at - now) / 1_000))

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

export function ProjectorPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, sessionId } = route.useParams()
  const socket = useSocket()
  const query = useQuery(projectorQuery(socket, sessionId))
  const p = query.data
  // The projector's own state carries no media: the org's logo and the class's.
  const orgLogo = useQuery(meQuery).data?.active_org_logo_url
  const classLogo = useQuery(classQuery(classId)).data?.media?.logo_url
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
  const serverNow = useServerNow(p)
  const lateIn = p?.opened_at && serverNow !== null ? secondsUntil(Date.parse(p.opened_at) + p.late_after_minutes * 60_000, serverNow) : null
  const endIn = p && serverNow !== null ? secondsUntil(Date.parse(p.ends_at), serverNow) : null
  const stepIn = p?.code && serverNow !== null ? secondsUntil(Date.parse(p.code.valid_until), serverNow) : null
  const navigate = useNavigate()
  const quit = () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'attendance' } })
  const open = p?.status === 'open' && p.code && p.url
  const why = !p ? 'projector.closed' : p.read_only ? 'projector.readOnly' : p.status === 'planned' ? 'projector.notStarted' : p.status === 'cancelled' ? 'projector.cancelled' : 'projector.closed'

  const fullscreen = () => {
    // Refused (a policy, an iframe): the page stays as it is.
    if (document.fullscreenElement) document.exitFullscreen().catch(() => undefined)
    else document.documentElement.requestFullscreen?.().catch(() => undefined)
  }
  // Échap leaves (in full screen the browser takes the key first and only exits it).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) quit()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const group = p ? p.group_name || t('attendance.wholeClass') : ''
  const times = p?.opened_at ? ` · ${fmt.time(p.opened_at)} – ${fmt.time(p.ends_at)}` : ''
  const tool = 'min-h-11 border border-projection-fg/15 bg-projection-surface text-projection-fg hover:bg-projection-fg/10'
  const message = (key: MessageKey, id: string) => (
    <div data-testid={id} role="status" className="flex flex-col items-center gap-4 text-center text-title-1 text-projection-fg">
      <Icon testId={`${id}-icon`} name="calendar" size={20} className="size-12 text-projection-fg-muted" />
      {t(key)}
    </div>
  )

  return (
    <main data-testid="projector" className="flex min-h-dvh flex-col gap-6 bg-projection-bg p-6 text-projection-fg md:px-12 md:py-9">
      <header data-testid="projector-head" className="flex flex-wrap items-start justify-between gap-4">
        <div data-testid="projector-brand" className="flex min-w-0 items-center gap-4">
          <MediaImage testId="projector-org-logo" url={orgLogo} queryKey={meQuery.queryKey} className="size-12 md:size-16" />
          <div data-testid="projector-heading" className="min-w-0">
            <div data-testid="projector-name" className="flex min-w-0 items-center gap-3">
              <MediaImage testId="projector-class-logo" url={classLogo} queryKey={classQuery(classId).queryKey} className="size-10 md:size-12" />
              <h1 data-testid="projector-title" className="min-w-0 font-display text-title-1-m md:text-title-1 lg:text-display">
                {p ? p.class_title : t('projector.heading')}
              </h1>
            </div>
            {p && (
              <p data-testid="projector-group" className="mt-1 text-title-3 text-projection-fg-muted">
                {group}
                {times}
              </p>
            )}
          </div>
        </div>
        <div data-testid="projector-actions" className="flex flex-wrap items-center gap-2">
          <Button testId="projector-fullscreen" variant="projection-outline" className={tool} icon="expand" onClick={fullscreen}>
            {t('projector.fullscreen')}
          </Button>
          <Button testId="projector-back" variant="projection-outline" className={tool} icon="close" onClick={quit}>
            {t('projector.quit')}
            <Kbd testId="projector-back-key" decorative className="border-projection-fg/20 bg-transparent text-projection-fg-muted">
              Esc
            </Kbd>
          </Button>
        </div>
      </header>

      {query.isPending ? (
        <Skeleton testId="projector-loading" className="mx-auto aspect-square w-full max-w-md bg-projection-surface" />
      ) : query.isError && !p ? (
        message(query.error instanceof SocketError && query.error.code === 'not_found' ? 'projector.notFound' : 'projector.error', 'projector-error')
      ) : (
        <div data-testid="projector-body" className="grid flex-1 content-center gap-10 lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
          <section data-testid="projector-checkin" aria-labelledby="projector-scan" className="flex flex-col items-center justify-center gap-5">
            {open ? (
              <>
                <h2 id="projector-scan" data-testid="projector-scan" className="text-center text-title-1-m font-semibold md:text-title-1">
                  {t('projector.scan')}
                </h2>
                <div data-testid="projector-qr-frame" className="relative w-full max-w-[min(46vh,34rem)] rounded-3xl bg-qr-light p-4">
                  <Suspense fallback={<Skeleton testId="projector-qr-loading" className="aspect-square w-full" />}>
                    <QrCode testId="projector-qr" value={p.url!} label={t('projector.qrLabel')} className="aspect-square w-full" />
                  </Suspense>
                  {stepIn !== null && (
                    <RingTimer
                      testId="projector-ring"
                      remaining={stepIn}
                      total={p.code!.step_seconds}
                      label={t('projector.qrIn', { seconds: fmt.number(stepIn) })}
                      size={56}
                      className="absolute -end-3 -top-3 rounded-full bg-projection-bg"
                    />
                  )}
                </div>
                <p data-testid="projector-code-hint" className="text-title-3 text-projection-fg-muted">
                  {t('projector.codeLabel')}
                </p>
                <CodeChars testId="projector-code" code={p.code!.code} label={t('checkIn.codeLabel')} size="xl" tone="projection" />
              </>
            ) : (
              message(why, 'projector-closed')
            )}
          </section>

          <section data-testid="projector-side" aria-label={t('projector.live')} className="flex flex-col justify-center gap-6">
            <div data-testid="projector-counts" className="grid grid-cols-2 gap-4">
              <div data-testid="projector-present" className="rounded-3xl bg-projection-success-bg p-6">
                <p data-testid="projector-present-count" className="font-display text-[clamp(3.5rem,8vw,7rem)] leading-none font-bold text-projection-success tabular-nums">
                  {fmt.number(p!.present)}
                </p>
                <p data-testid="projector-present-label" className="mt-2 text-title-3 font-semibold text-projection-success-fg">
                  {t('projector.present')}
                </p>
              </div>
              <div data-testid="projector-late" className="rounded-3xl bg-projection-warning-bg p-6">
                <p data-testid="projector-late-count" className="font-display text-[clamp(3.5rem,8vw,7rem)] leading-none font-bold text-projection-warning tabular-nums">
                  {fmt.number(p!.late)}
                </p>
                <p data-testid="projector-late-label" className="mt-2 text-title-3 font-semibold text-projection-warning">
                  {t('projector.late')}
                </p>
              </div>
            </div>
            {open && lateIn !== null && endIn !== null && (
              <div data-testid="projector-timers" className="flex flex-col gap-2 rounded-3xl bg-projection-surface px-6 py-5">
                <p data-testid="projector-countdown" role="timer" className={cn('flex flex-wrap items-baseline justify-between gap-x-4 text-title-3 font-medium', lateIn === 0 && 'text-projection-warning')}>
                  <span data-testid="projector-countdown-text">{lateIn > 0 ? t('projector.lateLabel') : t('projector.lateNow')}</span>{' '}
                  {lateIn > 0 && (
                    <span data-testid="projector-countdown-time" dir="ltr" className="font-mono text-[clamp(2.5rem,5vw,4.5rem)] leading-none font-bold tabular-nums">
                      {formatDuration(fmt, lateIn, { clock: true })}
                    </span>
                  )}
                </p>
                <p data-testid="projector-end" role="timer" className="flex flex-wrap items-baseline justify-between gap-x-4 text-title-3 text-projection-fg-muted">
                  <span data-testid="projector-end-text">{t('projector.endLabel')}</span>{' '}
                  <span data-testid="projector-end-time" dir="ltr" className="font-mono text-title-1 font-bold tabular-nums text-projection-fg">
                    {formatDuration(fmt, endIn, { clock: true })}
                  </span>
                </p>
              </div>
            )}
            <div data-testid="projector-ticker" className="flex min-h-0 flex-col gap-3">
              <h2 data-testid="projector-ticker-title" className="flex items-center gap-2 text-body font-bold tracking-[0.08em] text-projection-fg-muted uppercase">
                <span aria-hidden="true" data-testid="projector-ticker-dot" className="size-2.5 rounded-full bg-live-dot" />
                {t('projector.ticker')}
              </h2>
              {!p!.show_names ? (
                <p data-testid="projector-names-hidden" className="text-title-3 text-projection-fg-muted">
                  {t('projector.namesHidden')}
                </p>
              ) : p!.ticker.length === 0 ? (
                <p data-testid="projector-ticker-empty" className="text-title-3 text-projection-fg-muted">
                  {t('projector.tickerEmpty')}
                </p>
              ) : (
                <ul data-testid="projector-ticker-list" aria-live="polite" className="flex max-h-[24vh] flex-wrap gap-2 overflow-hidden">
                  {tickerKeys(p!.ticker).map(([tick, key], i) => (
                    <li
                      key={key}
                      data-testid={`projector-tick-${i}`}
                      dir="auto"
                      className={cn(
                        'rounded-full bg-projection-surface px-4 py-1.5 text-title-3 font-medium motion-safe:animate-fade-in',
                        tick.status === 'late' ? 'text-projection-warning' : 'text-projection-fg',
                      )}
                    >
                      <PersonName testId={`projector-tick-${i}-name`} name={tick.name ?? ''} nameAr={tick.name_ar} />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </section>
        </div>
      )}

      <footer data-testid="projector-footer" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 text-body-sm text-projection-fg-muted">
        {p?.code && (
          <span data-testid="projector-footer-qr">{t('projector.footerQr', { seconds: fmt.number(p.code.step_seconds) })}</span>
        )}
        {p && p.status === 'open' && (
          <span data-testid="projector-footer-close">{t('projector.autoClose', { time: fmt.time(p.ends_at) })}</span>
        )}
      </footer>

    </main>
  )
}
