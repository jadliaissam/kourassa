// The bank of the class's course as a picker (M3-T05; M10-T01c for draws):
// with its tag filter, a question not yet in the quiz is added with its
// default points. A retired question is never offered (the bank's default
// list leaves them out). For a draw, a chosen tag can add all its questions.
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { bankQuery, excerptText, type QuestionKind } from '../workspace/questions-api'

export interface BankRow {
  id: string
  kind: QuestionKind
  excerpt: string
  points: number
}

export function BankPicker({
  testPrefix = 'quiz-bank',
  courseId,
  taken,
  full,
  onAdd,
  onAddAll,
  addAllTestId,
}: {
  testPrefix?: string
  courseId: string
  taken: string[]
  full: boolean
  onAdd: (row: BankRow) => void
  /** With a tag chosen: every question of the bank with that tag not yet in the quiz; returns how many were added. */
  onAddAll?: (rows: BankRow[]) => number
  addAllTestId?: string
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const [tag, setTag] = useState('')
  const [adding, setAdding] = useState(false)
  const [addError, setAddError] = useState<unknown>(null)
  // The list stays while another tag's loads.
  const bank = useInfiniteQuery({ ...bankQuery(courseId, { tag: tag || undefined }), placeholderData: keepPreviousData })
  const rows = (bank.data?.pages.flatMap((p) => p.questions) ?? []).filter((q) => !taken.includes(q.id))
  const tags = bank.data?.pages[0]?.tags ?? []
  const addAll = async () => {
    if (!onAddAll) return
    setAdding(true)
    setAddError(null)
    try {
      // Every page of the tag, not only the ones on screen.
      let res: { data: typeof bank.data; hasNextPage: boolean } = bank
      while (res.hasNextPage) res = await bank.fetchNextPage()
      const all = (res.data?.pages.flatMap((p) => p.questions) ?? []).filter((q) => !taken.includes(q.id))
      const n = onAddAll(all)
      toast.push({ kind: n > 0 ? 'success' : 'info', message: n > 0 ? t('quizzes.pool.addedTag', { count: n, tag }) : t('quizzes.pool.addedNone', { tag }) })
    } catch (e) {
      setAddError(e)
    } finally {
      setAdding(false)
    }
  }
  return (
    <div data-testid={testPrefix} className="flex flex-col gap-3 rounded-xl border border-border bg-canvas p-4">
      <div data-testid={`${testPrefix}-bar`} className="flex flex-wrap items-end justify-between gap-3">
        <h3 data-testid={`${testPrefix}-title`} className="text-sm font-semibold">
          {t('quizzes.fromBank')}
        </h3>
        <div data-testid={`${testPrefix}-filter`} className="flex w-full flex-wrap items-end gap-2 sm:w-auto">
          <div data-testid={`${testPrefix}-tag-wrap`} className="w-full sm:w-56">
            <Select
              testId={`${testPrefix}-tag`}
              label={t('questions.filter.tag')}
              placeholder={t('questions.filter.allTags')}
              value={tag}
              options={tags.map((x) => ({ value: x, label: x }))}
              onChange={(e) => setTag(e.target.value)}
            />
          </div>
          {onAddAll && (
            <Button testId={addAllTestId ?? `${testPrefix}-add-tag`} variant="secondary" size="sm" disabled={tag === '' || full || bank.isPending} loading={adding} onClick={() => void addAll()}>
              {t('quizzes.pool.addTag')}
            </Button>
          )}
        </div>
      </div>
      {addError != null && <FormError testId={`${testPrefix}-add-error`} message={t(errorMessageKey(addError))} />}
      {bank.isPending ? (
        <SkeletonText testId={`${testPrefix}-loading`} lines={3} />
      ) : bank.isError ? (
        <FormError testId={`${testPrefix}-error`} message={t(errorMessageKey(bank.error))} />
      ) : rows.length === 0 ? (
        <p data-testid={`${testPrefix}-empty`} className="text-sm text-fg-muted">
          {t('quizzes.bankEmpty')}
        </p>
      ) : (
        <ul data-testid={`${testPrefix}-list`} className="flex flex-col divide-y divide-border">
          {rows.map((q) => {
            const id = `${testPrefix}-q-${q.id}`
            const text = excerptText(q.excerpt) || t('questions.untitled')
            return (
              <li key={q.id} data-testid={id} className="flex flex-wrap items-center gap-2 py-2">
                <span data-testid={`${id}-text`} dir="auto" className="min-w-0 flex-1 basis-48 truncate text-sm">
                  {text}
                </span>
                <Badge testId={`${id}-kind`}>{t(`questions.kind.${q.kind}`)}</Badge>
                <span data-testid={`${id}-points`} className="text-xs tabular-nums text-fg-muted">
                  {t('questions.pointsValue', { points: fmt.number(q.points) })}
                </span>
                <Button testId={`${id}-add`} variant="secondary" size="sm" disabled={full} aria-label={t('quizzes.addOf', { title: text })} onClick={() => onAdd(q)}>
                  <Icon testId={`${id}-add-icon`} name="plus" className="size-4" />
                  {t('quizzes.add')}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      {bank.hasNextPage && (
        <div data-testid={`${testPrefix}-more`} className="flex justify-center">
          <Button testId={`${testPrefix}-load-more`} variant="secondary" size="sm" loading={bank.isFetchingNextPage} onClick={() => void bank.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </div>
  )
}
