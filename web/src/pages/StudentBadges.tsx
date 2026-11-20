// The student's badges shelf and leaderboard card (M11-T02b; docs/specs/
// engagement.md): the catalogue of six badges, earned ones with the date,
// the others as a goal; and the leaderboard, which shows only points, only of
// the students who joined, and nothing at all while the professor's switch is
// off. Never a rank or a name for a student who did not join. Joining is
// refused on a read-only class and under impersonation (leaving never is,
// except under impersonation, which is read-only).
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { myClassQuery } from '../auth/student-classes-api'
import { leaderboardQuery, setLeaderboardOptin, type MyEngagement } from '../auth/student-engagement-api'
import { meQuery } from '../auth/session'
import { engagementKeys } from '../engagement/engagement-event'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { BADGES } from '../workspace/engagement-api'

/** "Mes badges": the whole catalogue in its own order (the shelf stays still), earned ones with their date. */
export function MyBadges({ data }: { data: UseQueryResult<MyEngagement> }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const e = data.data
  if (!e?.enabled || !e.badges) return null
  const earned = new Map(e.badges.map((b) => [b.badge, b.earned_at]))
  return (
    <section data-testid="student-badges" aria-labelledby="student-badges-title" className="mb-4 flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <div data-testid="student-badges-head" className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h2 id="student-badges-title" data-testid="student-badges-title" className="font-semibold">
          {t('badges.title')}
        </h2>
        <p data-testid="student-badges-count" className="text-sm text-fg-muted">
          <bdi data-testid="student-badges-count-value" dir="ltr">{`${earned.size} / ${BADGES.length}`}</bdi>
        </p>
      </div>
      <ul data-testid="student-badges-list" aria-label={t('badges.list')} className="grid gap-2 sm:grid-cols-2">
        {BADGES.map((b) => {
          const at = earned.get(b)
          return (
            <li
              key={b}
              data-testid={`student-badge-${b}`}
              data-earned={at ? 'true' : 'false'}
              className={cn('flex items-start gap-3 rounded-xl border p-3', at ? 'border-brand bg-brand-subtle' : 'border-border bg-surface-muted opacity-80')}
            >
              <Icon testId={`student-badge-${b}-icon`} name="award" className={cn('mt-0.5 size-6 shrink-0', at ? 'text-brand' : 'text-fg-muted')} />
              <div data-testid={`student-badge-${b}-text`} className="min-w-0">
                <p data-testid={`student-badge-${b}-name`} className="text-sm font-semibold">
                  {t(`badge.name.${b}`)}
                </p>
                <p data-testid={`student-badge-${b}-hint`} className="text-xs text-fg-muted">
                  {t(`badge.hint.${b}`)}
                </p>
                <p data-testid={`student-badge-${b}-status`} className="mt-1 text-xs font-medium">
                  {at ? t('badges.earnedOn', { date: fmt.date(at, 'medium') }) : t('badges.locked')}
                </p>
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

const ERRORS: Partial<Record<string, MessageKey>> = {
  leaderboard_off: 'leaderboard.error.off',
  class_read_only: 'class.error.readOnly',
  invalid_optin: 'leaderboard.error.optin',
}

/** The leaderboard card: nothing while the class has points or the board off. */
export function MyLeaderboard({ classId, active, readOnly }: { classId: string; active: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const board = useQuery({ ...leaderboardQuery(classId), enabled: active })
  // The board switched off under a join: the card goes, this notice stays.
  const [offNotice, setOffNotice] = useState(false)
  const change = useMutation({
    mutationFn: (optin: boolean) => setLeaderboardOptin(qc, classId, optin),
    onSuccess: () => setOffNotice(false),
    onError: (err) => {
      if (!isApiError(err)) return
      // The professor switched the board off (or the class became read-only) meanwhile: read it again.
      if (err.code === 'leaderboard_off') {
        setOffNotice(true)
        void qc.invalidateQueries({ queryKey: engagementKeys.leaderboard(classId) })
      }
      if (err.code === 'class_read_only') {
        void qc.invalidateQueries({ queryKey: engagementKeys.leaderboard(classId) })
        // The class page's own read-only flag, so "Rejoindre" goes.
        void qc.invalidateQueries({ queryKey: myClassQuery(classId).queryKey })
      }
    },
  })
  const b = board.data
  if (!active || board.isPending) return null
  if (board.isError)
    return (
      <section data-testid="student-leaderboard-failed" className="mb-4">
        <FormError testId="student-leaderboard-load-error" message={t(errorMessageKey(board.error))} />
      </section>
    )
  if (!b?.enabled)
    return offNotice ? (
      <p data-testid="student-leaderboard-off-notice" role="status" className="mb-4 rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
        {t('leaderboard.error.off')}
      </p>
    ) : null
  const joined = b.opted_in === true
  const locked = impersonating
  return (
    <section data-testid="student-leaderboard" aria-labelledby="student-leaderboard-title" className="mb-4 flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <div data-testid="student-leaderboard-head" className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h2 id="student-leaderboard-title" data-testid="student-leaderboard-title" className="font-semibold">
          {t('leaderboard.title')}
        </h2>
        {joined && b.rank !== undefined && (
          <p data-testid="student-leaderboard-rank" className="text-sm font-medium">
            {t('leaderboard.rank')}{' '}
            <bdi data-testid="student-leaderboard-rank-value" dir="ltr" className="tabular-nums">
              {b.rank}
            </bdi>
          </p>
        )}
      </div>
      <p data-testid="student-leaderboard-hint" className="text-xs text-fg-muted">
        {t('leaderboard.hint')}
      </p>
      {joined ? (
        <ol data-testid="student-leaderboard-top" aria-label={t('leaderboard.top')} className="flex flex-col divide-y divide-border text-sm">
          {(b.top ?? []).map((r, i) => (
            <li
              key={i}
              data-testid={`student-leaderboard-row-${i + 1}`}
              data-me={r.me ? 'true' : 'false'}
              aria-current={r.me ? 'true' : undefined}
              className={cn('flex items-baseline gap-3 px-2 py-2', r.me && 'rounded-lg bg-brand-subtle font-semibold')}
            >
              <bdi data-testid={`student-leaderboard-row-${i + 1}-rank`} dir="ltr" className="w-6 shrink-0 tabular-nums text-fg-muted">
                {r.rank}
              </bdi>
              <span data-testid={`student-leaderboard-row-${i + 1}-name`} className="min-w-0 flex-1 truncate">
                <bdi data-testid={`student-leaderboard-row-${i + 1}-name-value`}>{r.name}</bdi>
                {r.me && (
                  <span data-testid={`student-leaderboard-row-${i + 1}-me`} className="ms-2 text-xs font-medium text-brand">
                    {t('leaderboard.me')}
                  </span>
                )}
              </span>
              <bdi data-testid={`student-leaderboard-row-${i + 1}-points`} dir="ltr" className="shrink-0 tabular-nums">
                {t('engagement.total', { count: r.points })}
              </bdi>
            </li>
          ))}
        </ol>
      ) : (
        <div data-testid="student-leaderboard-private" className="flex flex-col gap-2">
          <p data-testid="student-leaderboard-points" className="text-sm">
            {t('leaderboard.yourPoints')}{' '}
            <bdi data-testid="student-leaderboard-points-value" dir="ltr" className="font-semibold tabular-nums">
              {t('engagement.total', { count: b.points ?? 0 })}
            </bdi>
          </p>
          <p data-testid="student-leaderboard-not-joined" className="text-sm text-fg-muted">
            {t('leaderboard.notJoined')}
          </p>
        </div>
      )}
      {locked && (
        <p data-testid="student-leaderboard-read-only" role="status" className="text-xs text-fg-muted">
          {t('errors.readOnlyImpersonation')}
        </p>
      )}
      {!locked && !joined && readOnly && (
        <p data-testid="student-leaderboard-class-read-only" role="status" className="text-xs text-fg-muted">
          {t('class.error.readOnly')}
        </p>
      )}
      {change.isError && <FormError testId="student-leaderboard-error" message={t(errorMessageKey(change.error, ERRORS))} />}
      {!locked && (joined || !readOnly) && (
        <div data-testid="student-leaderboard-actions" className="flex">
          {joined ? (
            <Button testId="student-leaderboard-leave" variant="secondary" loading={change.isPending} onClick={() => change.mutate(false)}>
              {t('leaderboard.leave')}
            </Button>
          ) : (
            <Button testId="student-leaderboard-join" loading={change.isPending} onClick={() => change.mutate(true)}>
              {t('leaderboard.join')}
            </Button>
          )}
        </div>
      )}
    </section>
  )
}
