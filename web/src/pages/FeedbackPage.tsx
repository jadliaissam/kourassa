import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { InZone } from '../i18n/InZone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { Tabs } from '../ui/Tabs'
import { useToast } from '../ui/toast-context'
import { feedbackListQuery, setFeedbackHandled, type FeedbackItem, type FeedbackStatus } from '../workspace/feedback-api'

// The admin's feedback list (M1-T24): every org's, newest first; open ones
// by default, "Tous" includes the handled; each can be marked handled or
// reopened. Spec: docs/specs/feedback.md.

export function FeedbackPage() {
  const { t } = useI18n()
  const [status, setStatus] = useState<FeedbackStatus>('open')
  const list = useInfiniteQuery(feedbackListQuery(status))
  const items = useMemo(() => list.data?.pages.flatMap((p) => p.feedback) ?? [], [list.data])

  return (
    <AdminShell active="feedback">
      <PageHeader testId="feedback-header" title={t('feedback.adminTitle')} description={t('feedback.adminDescription')} />
      <Tabs
        testId="feedback-tabs"
        label={t('feedback.adminTitle')}
        value={status}
        onChange={(v) => setStatus(v as FeedbackStatus)}
        tabs={[
          { id: 'open', label: t('feedback.status.open') },
          { id: 'all', label: t('feedback.status.all') },
        ]}
      />
      <div data-testid="feedback-panel" className="mt-4">
        {list.isPending ? (
          <SkeletonText testId="feedback-loading" lines={4} />
        ) : list.isError ? (
          <FormError testId="feedback-load-error" message={t(errorMessageKey(list.error))} />
        ) : items.length === 0 ? (
          <EmptyState testId="feedback-empty" icon="message" title={t(status === 'open' ? 'feedback.emptyOpen' : 'feedback.empty')} />
        ) : (
          <ul data-testid="feedback-list" className="flex flex-col gap-3">
            {items.map((f) => (
              <FeedbackCard key={f.id} item={f} />
            ))}
          </ul>
        )}
      </div>
      {list.hasNextPage && (
        <div data-testid="feedback-more" className="mt-4 flex justify-center">
          <Button testId="feedback-load-more" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </AdminShell>
  )
}

function FeedbackCard({ item: f }: { item: FeedbackItem }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const id = f.id
  const handled = f.handled_at !== null
  const toggle = useMutation({
    mutationFn: () => setFeedbackHandled(qc, id, !handled),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  return (
    <li data-testid={`feedback-${id}`} className="flex flex-col gap-2 rounded-2xl border border-border bg-surface px-4 py-3.5 md:p-4.5">
      <div data-testid={`feedback-${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <div data-testid={`feedback-${id}-who`} className="min-w-0">
          <p data-testid={`feedback-${id}-author`} className="font-medium">
            {f.author_name} <bdi data-testid={`feedback-${id}-email`} className="text-sm font-normal text-fg-muted">{f.author_email}</bdi>
          </p>
          <p data-testid={`feedback-${id}-meta`} className="text-sm text-fg-muted">
            {f.org_name} · <InZone timeZone={f.org_timezone}>{(z) => z.dateTime(f.created_at)}</InZone>
          </p>
        </div>
        <div data-testid={`feedback-${id}-actions`} className="flex items-center gap-2">
          {handled && (
            <Badge testId={`feedback-${id}-handled`} tone="success">
              {t('feedback.handled')}
            </Badge>
          )}
          <Button testId={`feedback-${id}-toggle`} variant={handled ? 'ghost' : 'secondary'} size="sm" loading={toggle.isPending} onClick={() => toggle.mutate()}>
            {t(handled ? 'feedback.reopen' : 'feedback.markHandled')}
          </Button>
        </div>
      </div>
      <p data-testid={`feedback-${id}-body`} dir="auto" className="whitespace-pre-wrap break-words">
        {f.body}
      </p>
      <p data-testid={`feedback-${id}-context`} dir="ltr" className="font-mono text-xs break-all text-fg-muted">
        {f.page} · {f.app_sha || '?'}
      </p>
      {f.screenshot_url && (
        <a
          data-testid={`feedback-${id}-screenshot`}
          href={f.screenshot_url}
          target="_blank"
          rel="noopener noreferrer"
          className="w-fit text-sm font-medium text-accent underline-offset-2 hover:underline"
        >
          {t('feedback.screenshotOpen')}
        </a>
      )}
    </li>
  )
}
