// The class page's quizzes (M3-T07): the quizzes open now or opening later,
// each with its window, time limit and attempts, and the button to start
// (or resume) one. Spec: docs/specs/attempts.md (Student screens).
import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { startAttempt, TAKE_ERRORS, type MyQuiz, type QuizResult } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { listRowClasses } from '../ui/list-row-styles'


/** The quizzes card; nothing while the class has none to take. */
export function QuizzesCard({
  classId,
  data,
  results,
  readOnly,
}: {
  classId: string
  data: UseQueryResult<{ quizzes: MyQuiz[] }>
  results: UseQueryResult<QuizResult[]>
  readOnly: boolean
}) {
  const { t } = useI18n()
  if (data.isError) return <FormError testId="student-quizzes-error" message={t(errorMessageKey(data.error))} />
  const list = data.data?.quizzes ?? []
  const done = results.data ?? []
  if (list.length === 0 && done.length === 0) return null
  return (
    <Card testId="student-quizzes" as="section" aria-labelledby="student-quizzes-title" padding="none" className="mb-4">
      <h2 id="student-quizzes-title" data-testid="student-quizzes-title" className="px-4 py-3 text-heading text-fg md:px-4.5">
        {t('take.title')}
      </h2>
      {list.length > 0 && (
        <ul data-testid="student-quizzes-list">
          {list.map((q) => (
            <QuizRow key={q.id} classId={classId} quiz={q} readOnly={readOnly} />
          ))}
        </ul>
      )}
      {done.length > 0 && <Results classId={classId} results={done} />}
    </Card>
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
    <li data-testid={id} className={listRowClasses('item', false, 'flex-col items-stretch gap-3 sm:flex-row sm:flex-nowrap sm:items-center')}>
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

/** The quizzes taken: the score on 20 once the class releases grades; the review of the answers once open (M5-T06). */
function Results({ classId, results }: { classId: string; results: QuizResult[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <div data-testid="student-results" className="border-t border-divider">
      <h3 data-testid="student-results-title" className="px-4 pt-3 text-sm font-semibold text-fg-muted md:px-4.5">
        {t('take.results')}
      </h3>
      <ul data-testid="student-results-list" className="mt-2">
        {results.map((r) => (
          <li key={r.quiz_id} data-testid={`student-result-${r.quiz_id}`} className={listRowClasses('entity', false, 'gap-3 py-3')}>
            <div data-testid={`student-result-${r.quiz_id}-info`} className="flex min-w-0 flex-1 flex-col">
              <span data-testid={`student-result-${r.quiz_id}-title`} dir="auto" className="font-medium">
                {r.title}
              </span>
              <span data-testid={`student-result-${r.quiz_id}-attempts`} className="text-sm text-fg-muted">
                {t('take.resultAttempts', { count: r.attempts })}
              </span>
              {r.review && (
                <Link
                  data-testid={`student-result-${r.quiz_id}-review`}
                  to="/home/classes/$classId/quizzes/$quizId/review"
                  params={{ classId, quizId: r.quiz_id }}
                  className="inline-flex min-h-11 items-center gap-1 self-start text-sm font-medium text-accent hover:underline"
                >
                  {t('myReview.open')}
                </Link>
              )}
            </div>
            {r.released && (r.override != null || r.excused) ? (
              // The professor's decision counts; the student's own result stays shown under it.
              <div data-testid={`student-result-${r.quiz_id}-decided`} className="flex flex-col items-end">
                {r.override != null ? (
                  <span data-testid={`student-result-${r.quiz_id}-override`} dir="ltr" className="text-lg font-semibold tabular-nums">
                    {t('take.score', { score: fmt.number(r.override, { maximumFractionDigits: 2 }), scale: fmt.number(r.scale) })}
                  </span>
                ) : (
                  <Badge testId={`student-result-${r.quiz_id}-excused`} tone="neutral">
                    {t('take.excused')}
                  </Badge>
                )}
                <span data-testid={`student-result-${r.quiz_id}-override-note`} className="text-xs text-fg-muted">
                  {t(r.override != null ? 'take.overrideNote' : 'take.excusedNote')}
                </span>
                {r.score !== null && (
                  <span data-testid={`student-result-${r.quiz_id}-score`} className="text-xs text-fg-muted">
                    {t('take.ownResult', { score: fmt.number(r.score, { maximumFractionDigits: 2 }), scale: fmt.number(r.scale) })}
                  </span>
                )}
              </div>
            ) : r.grading > 0 && r.score === null ? (
              // Essay or code answers to grade (M5-T01b): never a score of 0 meanwhile.
              <Badge testId={`student-result-${r.quiz_id}-grading`} tone="warning">
                {t('take.grading')}
              </Badge>
            ) : r.released && r.score !== null ? (
              <span data-testid={`student-result-${r.quiz_id}-score`} dir="ltr" className="text-lg font-semibold tabular-nums">
                {t('take.score', { score: fmt.number(r.score, { maximumFractionDigits: 2 }), scale: fmt.number(r.scale) })}
              </span>
            ) : (
              <Badge testId={`student-result-${r.quiz_id}-pending`} tone="neutral">
                {t('take.notReleased')}
              </Badge>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}
