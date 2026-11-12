// The class page's quizzes (M3-T07): the quizzes open now or opening later,
// each with its window, time limit and attempts, and the button to start
// (or resume) one. Spec: docs/specs/attempts.md (Student screens).
import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { startAttempt, TAKE_ERRORS, type MyQuiz } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'


/** The quizzes card; nothing while the class has none to take. */
export function QuizzesCard({ classId, data, readOnly }: { classId: string; data: UseQueryResult<{ quizzes: MyQuiz[] }>; readOnly: boolean }) {
  const { t } = useI18n()
  if (data.isError) return <FormError testId="student-quizzes-error" message={t(errorMessageKey(data.error))} />
  const list = data.data?.quizzes ?? []
  if (list.length === 0) return null
  return (
    <section data-testid="student-quizzes" aria-labelledby="student-quizzes-title" className="mb-4 rounded-2xl border border-border bg-surface shadow-sm">
      <h2 id="student-quizzes-title" data-testid="student-quizzes-title" className="border-b border-border px-4 py-3 font-semibold">
        {t('take.title')}
      </h2>
      <ul data-testid="student-quizzes-list" className="divide-y divide-border">
        {list.map((q) => (
          <QuizRow key={q.id} classId={classId} quiz={q} readOnly={readOnly} />
        ))}
      </ul>
    </section>
  )
}

function QuizRow({ classId, quiz, readOnly }: { classId: string; quiz: MyQuiz; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const id = `student-quiz-${quiz.id}`
  const start = useMutation({
    mutationFn: () => startAttempt(qc, classId, quiz.id),
    onSuccess: (a) => void navigate({ to: '/home/attempts/$attemptId', params: { attemptId: a.id } }),
  })
  const left = quiz.max_attempts - quiz.attempts_used
  const resume = quiz.attempt_id !== null
  const canStart = quiz.state === 'open' && (resume || left > 0) && !readOnly
  return (
    <li data-testid={id} className="flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-center">
      <div data-testid={`${id}-info`} className="flex min-w-0 flex-1 flex-col gap-1">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <span data-testid={`${id}-title`} dir="auto" className="font-medium">
            {quiz.title}
          </span>
          <Badge testId={`${id}-state`} tone={quiz.state === 'open' ? 'success' : 'neutral'}>
            {resume ? t('take.state.inProgress') : t(`take.state.${quiz.state}`)}
          </Badge>
        </div>
        <p data-testid={`${id}-window`} className="flex items-center gap-1.5 text-sm text-fg-muted">
          <Icon testId={`${id}-window-icon`} name="clock" className="size-4 shrink-0" />
          {quiz.state === 'scheduled'
            ? t('take.opensAt', { date: fmt.dateTime(quiz.opens_at) })
            : t('take.closesAt', { date: fmt.dateTime(quiz.closes_at) })}
          {quiz.extension_minutes > 0 && ` · ${t('take.extension', { minutes: quiz.extension_minutes })}`}
        </p>
        <p data-testid={`${id}-facts`} className="text-sm text-fg-muted">
          {[
            t('take.questions', { count: quiz.questions }),
            quiz.time_limit_minutes === null ? t('take.noLimit') : t('take.limit', { minutes: quiz.time_limit_minutes }),
            t('take.attemptsLeft', { left: Math.max(0, left), max: quiz.max_attempts }),
          ].join(' · ')}
        </p>
        {start.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(start.error, TAKE_ERRORS))} />}
      </div>
      {quiz.state === 'open' && (
        <Button testId={`${id}-start`} className="min-h-12 sm:min-w-36" disabled={!canStart} loading={start.isPending} onClick={() => start.mutate()}>
          {resume ? t('take.resume') : t('take.start')}
        </Button>
      )}
    </li>
  )
}
