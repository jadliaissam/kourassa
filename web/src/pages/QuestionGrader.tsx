// The speed grader of a quiz's essay or code question (M5-T04c): the answers
// of every submitted attempt holding it, in the queue's order (by name,
// then attempt), one at a time (the attempt in the URL): the question, the
// answer (an essay as typed, code highlighted and never run) and the grade,
// through the shared grader (workspace/SpeedGrader.tsx: the rubric or
// points, the comment, saved as it goes, the keyboard). An answer's grade is
// never cleared, and a comment is stored with its grade. Spec:
// docs/specs/rubrics.md (Speed grader: a quiz question).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useRef } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { fenced } from '../markdown/fence'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { QUESTION_GRADER_ERRORS, questionQueueQuery, saveQueueGrade, type QuestionQueue, type QueueAnswer } from '../workspace/attempt-review-api'
import { appliedDraft } from '../workspace/ai-suggest-api'
import { AiSuggestPanel } from '../workspace/AiSuggestPanel'
import { classQuery } from '../workspace/classes-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { SpeedGrader, type GraderQueue } from '../workspace/SpeedGrader'

const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/quizzes/$quizId/questions/$questionId/grade')

export function QuestionGraderPage() {
  const { t } = useI18n()
  const { orgId, classId, quizId, questionId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const queue = useQuery(questionQueueQuery(classId, quizId, questionId))
  const archived = cls.data ? cls.data.archived_at !== null : false
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="grader-back" to="/workspace/$orgId/classes/$classId/quizzes/$quizId" params={{ orgId, classId, quizId }}>
        {t('qgrader.back')}
      </BackLink>
      {queue.isPending ? (
        <SkeletonText testId="grader-loading" lines={6} />
      ) : queue.isError ? (
        isApiError(queue.error) && queue.error.status === 404 ? (
          <EmptyState testId="grader-missing" icon="inbox" title={t('qgrader.missing')} />
        ) : isApiError(queue.error) && queue.error.code === 'not_manual' ? (
          <EmptyState testId="grader-not-manual" icon="inbox" title={t('qgrader.notManual')} />
        ) : (
          <FormError testId="grader-load-error" message={t(errorMessageKey(queue.error))} />
        )
      ) : cls.isError ? (
        <FormError testId="grader-class-error" message={t(errorMessageKey(cls.error))} />
      ) : (
        // Keyed: another question's drafts never carry over. Nothing is typed until the class is read (archived or not).
        <Grader key={`${classId}/${quizId}/${questionId}`} orgId={orgId} classId={classId} quizId={quizId} questionId={questionId} queue={queue.data} archived={archived} readOnly={archived || !cls.data} />
      )}
    </ProfessorShell>
  )
}

function Grader({ orgId, classId, quizId, questionId, queue, archived, readOnly }: { orgId: string; classId: string; quizId: string; questionId: string; queue: QuestionQueue; archived: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const fmt = useFormat()
  // As the grader's form shows numbers (no grouping: the entry reads it back).
  const fmtNum = (n: number) => fmt.number(n, { maximumFractionDigits: 2, useGrouping: false })
  const navigate = route.useNavigate()
  const search = route.useSearch()
  const key = questionQueueQuery(classId, quizId, questionId).queryKey
  /** The queue as the shared grader reads it: a row per attempt's answer, by attempt id. */
  const rowsOf = (q: QuestionQueue): GraderQueue<QueueAnswer> => ({
    rubric: q.rubric,
    rows: q.answers.map((a) => ({
      id: a.attempt_id,
      name: a.name,
      value: a.grade?.points ?? null,
      comment: a.grade?.comment ?? '',
      rubric_scores: a.grade?.rubric_scores ?? null,
      // An answer left empty waits for its grade too: the attempt is scored only once each is graded.
      ungraded: a.grade === null,
      locked: false,
      max: a.points,
      badge: a.grade === null ? { label: t('grader.state.submitted'), tone: 'warning' as const } : { label: t('grader.state.graded'), tone: 'success' as const },
      // The attempt is named when it is not the student's only one.
      meta: !a.latest ? { testId: 'attempt', text: t('qgrader.older', { n: a.attempt_no }) } : a.attempt_no > 1 ? { testId: 'attempt', text: t('review.attempt', { n: a.attempt_no }) } : undefined,
      src: a,
    })),
  })
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the rows follow the queue (and the language through t)
  const shown = useMemo(() => rowsOf(queue), [queue, t])
  // The cache's queue as rows, built again only when the cached object changes (read on every draft's check).
  const memo = useRef<{ src: QuestionQueue; out: GraderQueue<QueueAnswer> } | null>(null)
  return (
    <SpeedGrader
      queue={shown}
      read={() => {
        const q = qc.getQueryData<QuestionQueue>(key)
        if (!q) return undefined
        if (q === queue) return shown
        if (memo.current?.src !== q) memo.current = { src: q, out: rowsOf(q) }
        return memo.current.out
      }}
      reload={() => void qc.invalidateQueries({ queryKey: key, exact: true })}
      save={(id, body) =>
        saveQueueGrade(qc, classId, quizId, questionId, id, { comment: body.comment, ...(body.rubric_scores ? { rubric_scores: body.rubric_scores } : typeof body.points === 'number' ? { points: body.points } : {}) })
      }
      errors={QUESTION_GRADER_ERRORS}
      reloadOn={['rubric_changed', 'no_rubric', 'not_found', 'attempt_open', 'not_manual']}
      clearable={false}
      archived={archived}
      readOnly={readOnly}
      selected={search.attempt}
      filtering={search.ungraded === true}
      onSelect={(id) => void navigate({ search: (s) => ({ ...s, attempt: id }), replace: true })}
      onFilter={(on) => void navigate({ search: (s) => ({ ...s, ungraded: on ? true : undefined }), replace: true })}
      title={t('qgrader.title', { kind: t(`questions.kind.${queue.question.kind}`) })}
      description={t('qgrader.toGrade', { count: queue.ungraded })}
      texts={{
        list: t('qgrader.answers'),
        empty: t('qgrader.empty'),
        rubricChanged: t('qgrader.rubricChanged'),
        pointsError: t('review.error.points'),
        clearedError: t('qgrader.error.cleared'),
        blocked: t('qgrader.blocked'),
        navLabel: t('qgrader.navLabel'),
        nextShortcut: t('qgrader.shortcuts.next'),
        prevShortcut: t('qgrader.shortcuts.prev'),
      }}
      work={(row) => <Work orgId={orgId} classId={classId} quizId={quizId} question={queue.question} answer={row.src} />}
      assist={(row, apply) => (
        <AiSuggestPanel
          target={{ kind: 'question', classId, quizId, questionId }}
          rowId={row.id}
          hasText={(row.src.answer ?? '').trim() !== ''}
          rev={null}
          rubric={queue.rubric}
          max={row.max}
          readOnly={readOnly}
          locked={row.locked}
          onApply={(s) => apply((d) => appliedDraft(d, s, queue.rubric, fmtNum))}
        />
      )}
    />
  )
}

/** The question (its prompt and the grading notes, the same for every answer) and this attempt's answer. */
function Work({ orgId, classId, quizId, question, answer }: { orgId: string; classId: string; quizId: string; question: QuestionQueue['question']; answer: QueueAnswer }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const text = answer.answer ?? ''
  return (
    <section data-testid="grader-work" aria-labelledby="grader-name" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="grader-work-head" className="flex flex-wrap items-center gap-2">
        <h2 id="grader-name" data-testid="grader-name" dir="auto" className="min-w-0 flex-1 text-lg font-semibold">
          {answer.name}
        </h2>
        <Link
          data-testid="grader-attempt-link"
          to="/workspace/$orgId/classes/$classId/quizzes/$quizId/attempts/$attemptId"
          params={{ orgId, classId, quizId, attemptId: answer.attempt_id }}
          className="text-sm font-medium text-accent hover:underline"
        >
          {t('qgrader.attempt')}
        </Link>
      </div>
      <p data-testid="grader-meta" className="flex flex-wrap gap-x-3 text-sm text-fg-muted">
        <span data-testid="grader-attempt">{answer.latest ? t('review.attempt', { n: answer.attempt_no }) : t('qgrader.older', { n: answer.attempt_no })}</span>
        {answer.submitted_at && <span data-testid="grader-submitted">{t('qgrader.submitted', { date: fmt.dateTime(answer.submitted_at, 'short') })}</span>}
      </p>
      <details data-testid="grader-question" open className="rounded-lg border border-border">
        <summary data-testid="grader-question-toggle" className="cursor-pointer px-3 py-2 text-sm font-medium">
          {t('qgrader.question')}
        </summary>
        <div data-testid="grader-question-body" className="flex flex-col gap-2 border-t border-border px-3 py-2">
          <Suspense fallback={<SkeletonText testId="grader-prompt-loading" lines={2} />}>
            <Markdown testId="grader-prompt" source={question.prompt_md} />
          </Suspense>
          {question.key.guidance && (
            <div data-testid="grader-guidance" className="text-sm">
              <h3 data-testid="grader-guidance-title" className="font-medium">
                {t('questions.field.guidance')}
              </h3>
              <p data-testid="grader-guidance-text" dir="auto" className="whitespace-pre-wrap text-fg-muted">
                {question.key.guidance}
              </p>
            </div>
          )}
        </div>
      </details>
      <h3 data-testid="grader-answer-title" className="text-sm font-semibold">
        {t('qgrader.answer')}
      </h3>
      {text.trim() === '' ? (
        <p data-testid="grader-none" className="text-sm text-fg-muted">
          {t('review.noAnswer')}
        </p>
      ) : question.kind === 'code' ? (
        // Code is shown highlighted, never run (M5 decision 2).
        <div data-testid="grader-code" dir="ltr">
          <Suspense fallback={<SkeletonText testId="grader-code-loading" lines={4} />}>
            <Markdown testId="grader-code-block" source={fenced(text, question.data.language ?? 'plaintext')} />
          </Suspense>
        </div>
      ) : (
        <p data-testid="grader-essay" dir="auto" className="whitespace-pre-wrap rounded-lg bg-surface-muted p-3 text-sm">
          {text}
        </p>
      )}
    </section>
  )
}
