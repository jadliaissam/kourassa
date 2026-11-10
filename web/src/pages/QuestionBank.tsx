// A course's question bank (M3-T01): the course page's second tab. The
// questions newest first, narrowed by tag and by type; one opens its form;
// delete after a confirmation.
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { bankQuery, deleteQuestion, excerptText, isQuestionKind, QUESTION_ERRORS, QUESTION_KINDS, type BankFilter, type QuestionRow } from '../workspace/questions-api'

export function QuestionBank({ orgId, courseId, filter }: { orgId: string; courseId: string; filter: BankFilter }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const bank = useInfiniteQuery(bankQuery(courseId, filter))
  const [deleting, setDeleting] = useState<QuestionRow | null>(null)
  const remove = useMutation({
    mutationFn: (q: QuestionRow) => deleteQuestion(qc, courseId, q.id),
    onSuccess: () => setDeleting(null),
  })
  const setFilter = (next: BankFilter) =>
    void navigate({
      to: '/workspace/$orgId/courses/$courseId',
      params: { orgId, courseId },
      search: { tab: 'questions', tag: next.tag || undefined, kind: next.kind },
      replace: true,
    })
  const rows = bank.data?.pages.flatMap((p) => p.questions) ?? []
  // The bank's tags; a filter on a tag no question carries any more stays listed, so it can be seen and cleared.
  const known = bank.data?.pages[0]?.tags ?? []
  const tags = filter.tag && !known.includes(filter.tag) ? [filter.tag, ...known] : known
  const filtered = Boolean(filter.tag || filter.kind)
  return (
    <section data-testid="bank" aria-label={t('questions.bank')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="bank-bar" className="flex flex-wrap items-end gap-3">
        <div data-testid="bank-filters" className="grid min-w-0 flex-1 grid-cols-1 gap-3 sm:grid-cols-[minmax(0,14rem)_minmax(0,14rem)]">
          <Select
            testId="bank-tag"
            label={t('questions.filter.tag')}
            placeholder={t('questions.filter.allTags')}
            value={filter.tag ?? ''}
            options={tags.map((tag) => ({ value: tag, label: tag }))}
            onChange={(e) => setFilter({ ...filter, tag: e.target.value || undefined })}
          />
          <Select
            testId="bank-kind"
            label={t('questions.filter.kind')}
            placeholder={t('questions.filter.allKinds')}
            value={filter.kind ?? ''}
            options={QUESTION_KINDS.map((k) => ({ value: k, label: t(`questions.kind.${k}`) }))}
            onChange={(e) => setFilter({ ...filter, kind: isQuestionKind(e.target.value) ? e.target.value : undefined })}
          />
        </div>
        <Link data-testid="bank-new" to="/workspace/$orgId/courses/$courseId/questions/new" params={{ orgId, courseId }} className={buttonClasses()}>
          <Icon testId="bank-new-icon" name="plus" className="size-4" />
          {t('questions.new')}
        </Link>
      </div>
      {bank.isPending ? (
        <SkeletonText testId="bank-loading" lines={4} />
      ) : bank.isError ? (
        <FormError testId="bank-error" message={t(errorMessageKey(bank.error))} />
      ) : rows.length === 0 ? (
        <EmptyState
          testId="bank-empty"
          icon="inbox"
          title={filtered ? t('questions.noMatch') : t('questions.empty')}
          description={filtered ? t('questions.noMatchHint') : t('questions.emptyHint')}
          action={
            filtered ? (
              <Button testId="bank-clear" variant="secondary" onClick={() => setFilter({})}>
                {t('questions.filter.clear')}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <ul data-testid="bank-list" className="flex flex-col divide-y divide-border">
          {rows.map((q) => {
            const id = `bank-q-${q.id}`
            const text = excerptText(q.excerpt) || t('questions.untitled')
            return (
              <li key={q.id} data-testid={id} className="flex items-start gap-3 py-3">
                <div data-testid={`${id}-main`} className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <Link
                    data-testid={`${id}-open`}
                    to="/workspace/$orgId/courses/$courseId/questions/$questionId"
                    params={{ orgId, courseId, questionId: q.id }}
                    dir="auto"
                    className="line-clamp-2 text-sm font-medium break-words hover:text-accent"
                  >
                    {text}
                  </Link>
                  <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-1.5">
                    <Badge testId={`${id}-kind`} tone="brand">
                      {t(`questions.kind.${q.kind}`)}
                    </Badge>
                    <span data-testid={`${id}-points`} className="text-xs tabular-nums text-fg-muted">
                      {t('questions.pointsValue', { points: fmt.number(q.points) })}
                    </span>
                    {q.tags.map((tag, i) => (
                      <Badge key={tag} testId={`${id}-tag-${i}`}>
                        <span data-testid={`${id}-tag-${i}-text`} dir="auto">
                          {tag}
                        </span>
                      </Badge>
                    ))}
                  </div>
                </div>
                <Button testId={`${id}-delete`} variant="ghost" size="icon" aria-label={t('questions.deleteOf', { title: text })} onClick={() => setDeleting(q)}>
                  <Icon testId={`${id}-delete-icon`} name="trash" className="size-4" />
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      {bank.hasNextPage && (
        <div data-testid="bank-more" className="flex justify-center">
          <Button testId="bank-load-more" variant="secondary" loading={bank.isFetchingNextPage} onClick={() => void bank.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
      <ConfirmModal
        testId="bank-delete"
        open={deleting !== null}
        title={t('questions.deleteTitle')}
        body={deleting ? `${excerptText(deleting.excerpt).slice(0, 120)} — ${t('questions.deleteBody')}` : ''}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, QUESTION_ERRORS)) : undefined}
        onConfirm={() => deleting && remove.mutate(deleting)}
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </section>
  )
}
