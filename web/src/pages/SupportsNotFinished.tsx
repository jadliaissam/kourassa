// "N'ont rien terminé" (UX6-T02): the class's active students who have marked
// no item done among what the class sees now. Marked done, never "opened":
// the app does not record a reader's opens (owner decision, 2026-11-22).
// Lazy: the list is only read once the card is opened.
import { useInfiniteQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Avatar } from '../ui/Avatar'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { notFinishedPage, supportsKey } from '../workspace/materials-api'

export default function NotFinishedCard({ classId, count }: { classId: string; count: number }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const list = useInfiniteQuery({
    queryKey: [...supportsKey(classId), 'not-finished'] as const,
    queryFn: ({ pageParam, signal }) => notFinishedPage(classId, pageParam || undefined, signal),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled: open,
  })
  const students = list.data?.pages.flatMap((p) => p.students) ?? []
  return (
    <Card testId="materials-not-finished" as="section" aria-labelledby="materials-not-finished-title" className="flex flex-col gap-3">
      <CardHeader testId="materials-not-finished-head" titleId="materials-not-finished-title" title={t('materials.notFinished.title')} />
      <p data-testid="materials-not-finished-summary" className="text-body-sm text-fg-muted">
        {t('materials.notFinished.summary', { count })}
      </p>
      <p data-testid="materials-not-finished-hint" className="text-caption text-fg-muted">
        {t('materials.notFinished.hint')}
      </p>
      <Button
        testId="materials-not-finished-toggle"
        size="sm"
        variant="secondary"
        aria-expanded={open}
        aria-controls="materials-not-finished-list"
        onClick={() => setOpen((v) => !v)}
        className="self-start"
      >
        {open ? t('materials.notFinished.hide') : t('materials.notFinished.show')}
        <Icon testId="materials-not-finished-toggle-icon" name={open ? 'chevronUp' : 'chevronDown'} size={14} />
      </Button>
      {open && (
        <div id="materials-not-finished-list" data-testid="materials-not-finished-list" className="flex flex-col gap-2">
          {list.isPending && <SkeletonText testId="materials-not-finished-loading" lines={3} />}
          {list.isError && <FormError testId="materials-not-finished-error" message={t(errorMessageKey(list.error))} />}
          {students.length > 0 && (
            <ul data-testid="materials-not-finished-students" className="flex flex-col divide-y divide-border">
              {students.map((s) => (
                <li key={s.id} data-testid={`materials-not-finished-${s.id}`} className="flex min-h-11 items-center gap-3 py-2">
                  <Avatar testId={`materials-not-finished-${s.id}-avatar`} name={s.display_name} toneKey={s.id} size={32} />
                  <span data-testid={`materials-not-finished-${s.id}-text`} className="flex min-w-0 flex-col">
                    <span data-testid={`materials-not-finished-${s.id}-name`} dir="auto" className="truncate text-body-sm font-medium">
                      {s.display_name}
                    </span>
                    <span data-testid={`materials-not-finished-${s.id}-email`} dir="ltr" className="truncate text-caption text-fg-muted">
                      {s.email}
                    </span>
                  </span>
                </li>
              ))}
            </ul>
          )}
          {list.hasNextPage && (
            <Button testId="materials-not-finished-more" size="sm" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()} className="self-start">
              {t('pagination.showMore')}
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}
