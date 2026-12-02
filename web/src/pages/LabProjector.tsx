// A live lab's projector (UX10-T04, "Projeter l’avancement"): full screen, for
// the classroom. Counts only (no name, no note: the room sees it): each
// exercise handed in over the room, the requests waiting, the professor's
// message. It reads the projection (workspace/lab-live-api.ts) and reads it
// again on every push of the lab's staff channel. Spec: docs/specs/labs.md
// "Live lab tools".
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useEffect } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Skeleton } from '../ui/Skeleton'
import { cn } from '../ui/cn'
import { leaveGrid, watchGrid } from '../workspace/lab-grid-api'
import { projectionQuery } from '../workspace/lab-live-api'
import { LAB_ERRORS } from '../workspace/labs-api'

const route = getRouteApi('/workspace/$orgId/classes/$classId/labs/$labId/projector')

export function LabProjectorPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, labId } = route.useParams()
  const socket = useSocket()
  const qc = useQueryClient()
  const { status } = useSocketState()
  const query = useQuery(projectionQuery(classId, labId))
  const p = query.data
  // Online (again): attach to the lab's channel, then read again; leaving detaches it.
  useEffect(() => {
    if (status !== 'online') return
    watchGrid(socket, qc, labId).catch(() => undefined)
  }, [status, socket, qc, labId])
  useEffect(() => () => leaveGrid(socket), [socket, labId])
  const navigate = useNavigate()
  const quit = () =>
    void navigate({
      to: '/workspace/$orgId/classes/$classId/labs/$labId',
      params: { orgId, classId, labId },
    })
  // Échap leaves (in full screen the browser takes the key first and only exits it).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) quit()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })
  const fullscreen = () => {
    // Refused (a policy, an iframe): the page stays as it is.
    if (document.fullscreenElement) document.exitFullscreen().catch(() => undefined)
    else document.documentElement.requestFullscreen?.().catch(() => undefined)
  }
  const released = p?.exercises.filter((e) => e.released_at !== null) ?? []
  return (
    <main data-testid="lab-projector" className="flex min-h-dvh flex-col gap-6 bg-projection-bg p-6 text-projection-fg md:px-12 md:py-9">
      <header data-testid="lab-projector-head" className="flex flex-wrap items-start justify-between gap-4">
        <div data-testid="lab-projector-heading" className="min-w-0">
          <div data-testid="lab-projector-name" className="flex min-w-0 flex-wrap items-center gap-3">
            <h1 data-testid="lab-projector-title" dir="auto" className="min-w-0 font-display text-title-1-m md:text-title-1 lg:text-display">
              {p?.title ?? ' '}
            </h1>
            {p?.state === 'open' && (
              <span data-testid="lab-projector-live" className="inline-flex items-center gap-2 rounded-pill bg-projection-surface px-3 py-1 text-body font-semibold">
                <span data-testid="lab-projector-live-dot" aria-hidden="true" className="size-2.5 rounded-full bg-success" />
                {t('lpage.live.pill')}
              </span>
            )}
          </div>
          {p && (
            <p data-testid="lab-projector-room" className="mt-1 text-title-3 text-projection-fg-muted">
              {t('lpage.live.present', { count: p.room })}
              {p.started_at ? ` · ${fmt.time(p.started_at)}` : ''}
            </p>
          )}
        </div>
        <div data-testid="lab-projector-actions" className="flex flex-wrap items-center gap-2">
          <Button testId="lab-projector-fullscreen" variant="projection-outline" onClick={fullscreen}>
            <Icon testId="lab-projector-fullscreen-icon" name="expand" size={16} />
            {t('projector.fullscreen')}
          </Button>
          <Button testId="lab-projector-quit" variant="projection-outline" onClick={quit}>
            {t('projector.quit')}
          </Button>
        </div>
      </header>
      {query.isPending ? (
        <div data-testid="lab-projector-loading" aria-hidden="true" className="flex flex-col gap-4">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} testId={`lab-projector-loading-${i}`} className="h-20 rounded-2xl bg-projection-surface" />
          ))}
        </div>
      ) : query.isError || !p ? (
        <div data-testid="lab-projector-failed" role="alert" className="flex flex-col items-start gap-3 text-title-3">
          <p data-testid="lab-projector-error">{t(errorMessageKey(query.error, LAB_ERRORS))}</p>
          <Button testId="lab-projector-retry" variant="projection-outline" onClick={() => void query.refetch()}>
            {t('lpage.retry')}
          </Button>
        </div>
      ) : (
        <div data-testid="lab-projector-body" className="flex flex-1 flex-col gap-6">
          {p.state !== 'open' && (
            <p data-testid="lab-projector-ended" role="status" className="text-title-3 text-projection-fg-muted">
              {t(p.state === 'closed' ? 'lpage.projector.closed' : 'lpage.projector.draft')}
            </p>
          )}
          {p.message && (
            <p data-testid="lab-projector-message" dir="auto" role="status" className="whitespace-pre-wrap rounded-2xl bg-projection-surface px-5 py-4 text-title-3">
              {p.message.text}
            </p>
          )}
          {p.help_waiting > 0 && (
            <p data-testid="lab-projector-help" role="status" className="flex items-center gap-3 text-title-3">
              <Icon testId="lab-projector-help-icon" name="hand" size={20} />
              {t('lpage.projector.help', { count: p.help_waiting })}
            </p>
          )}
          <ol data-testid="lab-projector-exercises" aria-label={t('lpage.live.steps.title')} className="flex flex-col gap-4">
            {p.exercises.map((e, i) => {
              const open = e.released_at !== null
              const pct = p.room > 0 ? Math.min(100, (e.answered / p.room) * 100) : 0
              return (
                <li key={e.id} data-testid={`lab-projector-ex-${e.id}`} className={cn('flex flex-col gap-3 rounded-2xl bg-projection-surface p-5', !open && 'opacity-70')}>
                  <div data-testid={`lab-projector-ex-${e.id}-head`} className="flex items-center gap-4">
                    <span
                      data-testid={`lab-projector-ex-${e.id}-n`}
                      aria-hidden="true"
                      className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-projection-fg/15 text-title-3 font-bold"
                    >
                      {i + 1}
                    </span>
                    <span data-testid={`lab-projector-ex-${e.id}-title`} dir="auto" className="min-w-0 flex-1 text-title-3 font-semibold">
                      {open ? e.title : t('lpage.projector.hidden')}
                    </span>
                    {open ? (
                      <span data-testid={`lab-projector-ex-${e.id}-figure`} dir="ltr" className="shrink-0 font-display text-title-1 tabular-nums">
                        {e.answered} / {p.room}
                      </span>
                    ) : (
                      <Icon testId={`lab-projector-ex-${e.id}-lock`} name="lock" size={20} className="text-projection-fg-muted" />
                    )}
                  </div>
                  {open && (
                    <div
                      data-testid={`lab-projector-ex-${e.id}-bar`}
                      role="progressbar"
                      aria-label={t('lpage.live.steps.progressLabel', {
                        n: i + 1,
                      })}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={Math.round(pct)}
                      aria-valuetext={t('lpage.live.steps.progressText', {
                        done: e.answered,
                        total: p.room,
                      })}
                      className="h-3 overflow-hidden rounded-pill bg-projection-fg/15"
                    >
                      <div
                        data-testid={`lab-projector-ex-${e.id}-fill`}
                        className="h-full rounded-pill bg-success transition-[inline-size] duration-200 motion-reduce:transition-none"
                        style={{ inlineSize: `${pct}%` }}
                      />
                    </div>
                  )}
                </li>
              )
            })}
          </ol>
          {released.length === 0 && p.exercises.length > 0 && (
            <p data-testid="lab-projector-waiting" role="status" className="text-title-3 text-projection-fg-muted">
              {t('lpage.projector.waiting')}
            </p>
          )}
        </div>
      )}
    </main>
  )
}
