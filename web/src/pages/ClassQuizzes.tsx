// The class's Quizzes tab (M3-T05): its quizzes newest first with their
// state and window; a new one is created by its title and opens in the
// builder. Quizzes of another class can be imported (M3-T12).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { createQuiz, QUIZ_ERRORS, quizzesQuery, STATE_TONE } from '../workspace/quizzes-api'
import { ImportQuizzesDialog } from './ImportQuizzesDialog'

export function QuizzesTab({ classId, readOnly }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const qc = useQueryClient()
  const navigate = useNavigate()
  const list = useQuery(quizzesQuery(classId))
  const [title, setTitle] = useState('')
  const [importing, setImporting] = useState(false)
  // A read-only impersonation cannot write: no import.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const create = useMutation({
    mutationFn: () => createQuiz(qc, classId, title),
    // A new quiz opens in its builder: it has no questions yet.
    onSuccess: (q) => void navigate({ to: '/workspace/$orgId/classes/$classId/quizzes/$quizId', params: { orgId, classId, quizId: q.id } }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (title.trim() && !create.isPending) create.mutate()
  }
  return (
    <section data-testid="quizzes" aria-label={t('class.tab.quizzes')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      {!readOnly && (
        <form data-testid="quizzes-new" noValidate onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div data-testid="quizzes-new-field" className="min-w-0 flex-1 basis-64">
            <Input testId="quizzes-new-title" label={t('quizzes.newTitle')} placeholder={t('quizzes.newPlaceholder')} dir="auto" value={title} maxLength={200} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <Button testId="quizzes-new-submit" type="submit" disabled={!title.trim()} loading={create.isPending}>
            <Icon testId="quizzes-new-icon" name="plus" className="size-4" />
            {t('quizzes.new')}
          </Button>
          {create.isError && (
            <div data-testid="quizzes-new-failed" className="basis-full">
              <FormError testId="quizzes-new-error" message={t(errorMessageKey(create.error, QUIZ_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {!readOnly && !impersonating && (
        <>
          <div data-testid="quizzes-import-row" className="flex justify-end">
            <Button testId="quizzes-import-open" variant="secondary" size="sm" onClick={() => setImporting(true)}>
              {t('quizzes.import.open')}
            </Button>
          </div>
          <ImportQuizzesDialog classId={classId} open={importing} onClose={() => setImporting(false)} />
        </>
      )}
      {list.isPending ? (
        <SkeletonText testId="quizzes-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="quizzes-error" message={t(errorMessageKey(list.error, QUIZ_ERRORS))} />
      ) : list.data.length === 0 ? (
        <EmptyState testId="quizzes-empty" icon="inbox" title={t('quizzes.empty')} description={t('quizzes.emptyHint')} />
      ) : (
        <ul data-testid="quizzes-list" className="flex flex-col divide-y divide-border">
          {list.data.map((q) => {
            const id = `quizzes-q-${q.id}`
            return (
              <li key={q.id} data-testid={id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
                <Link
                  data-testid={`${id}-open`}
                  to="/workspace/$orgId/classes/$classId/quizzes/$quizId"
                  params={{ orgId, classId, quizId: q.id }}
                  dir="auto"
                  className="min-w-0 flex-1 basis-48 truncate text-sm font-medium hover:text-accent"
                >
                  {q.title}
                </Link>
                <Badge testId={`${id}-state`} tone={STATE_TONE[q.state]}>
                  {t(`quizzes.state.${q.state}`)}
                </Badge>
                <span data-testid={`${id}-meta`} className="text-xs tabular-nums text-fg-muted">
                  {t('quizzes.questionsCount', { count: q.questions })}
                  {q.opens_at && q.closes_at ? ` · ${fmt.dateTime(q.opens_at, 'short')} → ${fmt.dateTime(q.closes_at, 'short')}` : ''}
                </span>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
