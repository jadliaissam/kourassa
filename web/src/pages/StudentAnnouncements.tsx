// The class's announcements on the student's class page (M7-T02b): the
// published ones to the whole class or one of the student's groups, newest
// first, their text rendered, "modifiée" once edited, older ones on demand.
// Live through announcement.* on class:{id} (app/announcements-api.ts). The
// bell's announcement.published link opens the page at #announcements.
// Spec: docs/specs/announcements.md.
import type { InfiniteData, UseInfiniteQueryResult } from '@tanstack/react-query'
import { lazy, Suspense } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { groupLabel, type MyAnnouncement } from '../app/announcements-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { SkeletonText } from '../ui/Skeleton'

const Markdown = lazy(() => import('../markdown/Markdown'))

type Pages = InfiniteData<{ announcements: MyAnnouncement[]; next: string }>

/** The page reads the first page with the rest of its content (no layout shift) and hands it here. */
export function AnnouncementsCard({ data: list }: { data: UseInfiniteQueryResult<Pages> }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (list.isPending) return null
  const items = list.data?.pages.flatMap((p) => p.announcements) ?? []
  return (
    <Card
      id="announcements"
      testId="student-announcements"
      as="section"
      aria-labelledby="student-announcements-title"
      padding="none"
      className="mb-4 scroll-mt-20"
    >
      <h2 id="student-announcements-title" data-testid="student-announcements-title" className="px-4 py-3 text-heading text-fg md:px-4.5">
        {t('announcements.title')}
      </h2>
      {list.isError && items.length === 0 ? (
        <div data-testid="student-announcements-failed" className="p-4">
          <FormError testId="student-announcements-error" message={t(errorMessageKey(list.error))} />
        </div>
      ) : items.length === 0 ? (
        <p data-testid="student-announcements-empty" className="border-t border-divider px-4 py-3 text-body-sm text-fg-muted md:px-4.5">
          {t('announcements.studentEmpty')}
        </p>
      ) : (
        <ul data-testid="student-announcements-list">
          {items.map((a) => {
            const id = `student-announcement-${a.id}`
            return (
              <li key={a.id} data-testid={id}>
                <article data-testid={`${id}-article`} aria-labelledby={`${id}-title`} className="flex flex-col gap-2 border-t border-divider px-4 py-3 md:px-4.5">
                  <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <h3 id={`${id}-title`} data-testid={`${id}-title`} dir="auto" className="min-w-0 flex-1 basis-48 text-heading text-fg">
                      {a.title}
                    </h3>
                    <Badge testId={`${id}-group`} tone={a.group ? 'brand' : 'neutral'}>
                      {groupLabel(t, a.group)}
                    </Badge>
                  </div>
                  <p data-testid={`${id}-meta`} className="text-xs text-fg-muted">
                    <time data-testid={`${id}-date`} dateTime={a.published_at}>
                      {fmt.dateTime(a.published_at, 'short')}
                    </time>
                    {a.edited_at && (
                      <span data-testid={`${id}-edited`} title={fmt.dateTime(a.edited_at, 'short')}>
                        {` · ${t('announcements.edited')}`}
                      </span>
                    )}
                  </p>
                  {a.body_md.trim() !== '' && (
                    <Suspense fallback={<SkeletonText testId={`${id}-body-loading`} lines={2} />}>
                      <Markdown testId={`${id}-body`} source={a.body_md} />
                    </Suspense>
                  )}
                </article>
              </li>
            )
          })}
        </ul>
      )}
      {list.hasNextPage && (
        <div data-testid="student-announcements-more-row" className="flex justify-center border-t border-divider px-4 py-3">
          <Button testId="student-announcements-more" variant="secondary" size="sm" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('announcements.more')}
          </Button>
        </div>
      )}
      {list.isFetchNextPageError && (
        <div data-testid="student-announcements-more-failed" className="px-4 pb-3">
          <FormError testId="student-announcements-more-error" message={t(errorMessageKey(list.error))} />
        </div>
      )}
    </Card>
  )
}
