// The iCal subscription card on /account (M7-T05b), for students and
// professors: off until asked for; once on, since when, with regenerate
// (confirmed: the old URL stops working) and turn off (confirmed). The URL is
// shown once, right after it is created or regenerated, with a copy button:
// only its hash is stored. Read-only under impersonation (the server refuses
// the writes too). Spec: docs/specs/calendar.md (T05b).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { calendarFeedKey, calendarFeedQuery, createCalendarFeed, deleteCalendarFeed, type CalendarFeedState } from './calendar-api'

export function CalendarFeed({ readOnly }: { readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const qc = useQueryClient()
  const feed = useQuery(calendarFeedQuery)
  // The URL of the create or regenerate just made (this page only).
  const [url, setUrl] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<null | 'regenerate' | 'off'>(null)

  const create = useMutation({
    mutationFn: createCalendarFeed,
    onSuccess: (r) => {
      setConfirm(null)
      setUrl(r.url)
      qc.setQueryData<CalendarFeedState | null>(calendarFeedKey, r.feed)
      toast.push({ kind: 'success', message: t(r.replaced ? 'calendarFeed.regenerated' : 'calendarFeed.created') })
    },
    onError: (err) => {
      setConfirm(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: () => qc.invalidateQueries({ queryKey: calendarFeedKey }),
  })
  const off = useMutation({
    mutationFn: deleteCalendarFeed,
    onSuccess: () => {
      setConfirm(null)
      setUrl(null)
      qc.setQueryData<CalendarFeedState | null>(calendarFeedKey, null)
      toast.push({ kind: 'success', message: t('calendarFeed.turnedOff') })
    },
    onError: (err) => {
      setConfirm(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: () => qc.invalidateQueries({ queryKey: calendarFeedKey }),
  })

  const copy = async () => {
    if (!url) return
    try {
      await navigator.clipboard.writeText(url)
      toast.push({ kind: 'success', message: t('calendarFeed.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('calendarFeed.copyFailed') })
    }
  }

  const on = feed.data ?? null
  return (
    <section id="calendar-feed" data-testid="account-calendar-feed" className="scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5">
      <div data-testid="account-calendar-feed-heading" className="mb-2 flex flex-wrap items-center gap-2">
        <h2 data-testid="account-calendar-feed-title" className="text-heading md:text-title-3">
          {t('calendarFeed.title')}
        </h2>
        {feed.isSuccess && (
          <Badge testId="account-calendar-feed-state" tone={on ? 'success' : 'neutral'}>
            {t(on ? 'calendarFeed.on' : 'calendarFeed.off')}
          </Badge>
        )}
      </div>
      <p data-testid="account-calendar-feed-hint" className="mb-4 text-sm text-fg-muted">
        {readOnly ? t('calendarFeed.readOnly') : t('calendarFeed.hint')}
      </p>
      {feed.isPending ? (
        <SkeletonText testId="account-calendar-feed-loading" lines={2} />
      ) : feed.isError ? (
        <FormError testId="account-calendar-feed-error" message={t(errorMessageKey(feed.error))} />
      ) : (
        <div data-testid="account-calendar-feed-body" className="flex flex-col gap-4">
          {on && (
            <p data-testid="account-calendar-feed-since" className="text-sm">
              {t('calendarFeed.since', { date: fmt.dateTime(on.created_at, 'long') })}
            </p>
          )}
          {on && url && (
            <div data-testid="account-calendar-feed-url-box" className="flex flex-col gap-2 rounded-xl border border-accent/40 bg-accent/5 p-4">
              <div data-testid="account-calendar-feed-url-row" className="flex flex-wrap items-end gap-2">
                <div data-testid="account-calendar-feed-url-wrap" className="min-w-0 flex-1">
                  <Input testId="account-calendar-feed-url" label={t('calendarFeed.urlLabel')} value={url} readOnly dir="ltr" onFocus={(e) => e.currentTarget.select()} />
                </div>
                <Button testId="account-calendar-feed-copy" variant="secondary" onClick={() => void copy()}>
                  {t('calendarFeed.copy')}
                </Button>
              </div>
              <p data-testid="account-calendar-feed-once" className="text-sm font-medium">
                {t('calendarFeed.once')}
              </p>
              <p data-testid="account-calendar-feed-howto" className="text-sm text-fg-muted">
                {t('calendarFeed.howTo')}
              </p>
            </div>
          )}
          {on && !url && (
            <p data-testid="account-calendar-feed-hidden" className="text-sm text-fg-muted">
              {t('calendarFeed.hidden')}
            </p>
          )}
          <div data-testid="account-calendar-feed-actions" className="flex flex-wrap gap-2">
            {on ? (
              <>
                <Button testId="account-calendar-feed-regenerate" variant="secondary" disabled={readOnly} onClick={() => setConfirm('regenerate')}>
                  {t('calendarFeed.regenerate')}
                </Button>
                <Button testId="account-calendar-feed-turn-off" variant="ghost" disabled={readOnly} onClick={() => setConfirm('off')}>
                  {t('calendarFeed.turnOff')}
                </Button>
              </>
            ) : (
              <Button testId="account-calendar-feed-create" disabled={readOnly} loading={create.isPending} onClick={() => !readOnly && create.mutate()}>
                {t('calendarFeed.create')}
              </Button>
            )}
          </div>
        </div>
      )}
      <ConfirmModal
        testId="account-calendar-feed-confirm"
        open={confirm !== null}
        title={t(confirm === 'off' ? 'calendarFeed.confirmOffTitle' : 'calendarFeed.confirmRegenerateTitle')}
        body={t(confirm === 'off' ? 'calendarFeed.confirmOffBody' : 'calendarFeed.confirmRegenerateBody')}
        confirmLabel={t(confirm === 'off' ? 'calendarFeed.turnOff' : 'calendarFeed.regenerate')}
        pending={create.isPending || off.isPending}
        onConfirm={() => {
          if (readOnly) return
          if (confirm === 'off') off.mutate()
          else create.mutate()
        }}
        onClose={() => setConfirm(null)}
      />
    </section>
  )
}
