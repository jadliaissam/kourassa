// The review of a quiz's attempts (M5-T06): once the quiz is closed for
// everyone and its grades are published, and only when its professor chose
// to show it, the student reads each of their submitted attempts: every
// question as the attempt froze it, their answer, the points earned, the
// professor's comment (and the rubric's detail when shown); in the "key"
// mode the right answers too, marked with a word and an icon. Code is
// highlighted, never run. Spec: docs/specs/attempts.md (Review modes).
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { ClassTimeZone } from '../app/ClassTimeZone'
import { StudentShell } from '../app/StudentShell'
import { myClassQuery } from '../auth/student-classes-api'
import { myReviewQuery, type ReviewAttempt, type ReviewQuestion } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { fenced } from '../markdown/fence'
import { Badge } from '../ui/Badge'
import { Card } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { blankRight } from '../workspace/cloze'
import { keptNeighbours } from '../workspace/questions-api'
import { Feedback } from './StudentGrades'

const Markdown = lazy(() => import('../markdown/Markdown'))

export function QuizReviewPage() {
  // The class's dates in its org's zone (M7-T09), the shell's included.
  const { classId } = useParams({ from: '/home/classes/$classId/quizzes/$quizId/review' })
  return (
    <ClassTimeZone classId={classId}>
      <QuizReviewPageIn />
    </ClassTimeZone>
  )
}

function QuizReviewPageIn() {
  const { t } = useI18n()
  const { classId, quizId } = useParams({ from: '/home/classes/$classId/quizzes/$quizId/review' })
  const cls = useQuery(myClassQuery(classId))
  const review = useQuery(myReviewQuery(classId, quizId))
  // The attempt shown: the latest unless the student picked another.
  const [picked, setPicked] = useState<string | null>(null)
  const attempts = review.data?.attempts ?? []
  const attempt = attempts.find((a) => a.id === picked) ?? attempts[0]
  return (
    <StudentShell testId="quiz-review-shell" activeId="classes">
      <div data-testid="quiz-review-top" className="mb-2">
        <Link data-testid="quiz-review-back" to="/home/classes/$classId" params={{ classId }} search={{ tab: 'quizzes' }} className="inline-flex min-h-11 items-center gap-1 text-sm text-fg-muted hover:text-fg">
          <Icon testId="quiz-review-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
          {cls.data?.title ?? t('nav.classes')}
        </Link>
      </div>
      {review.isPending ? (
        <SkeletonText testId="quiz-review-loading" lines={8} />
      ) : review.isError ? (
        isApiError(review.error) && review.error.status === 404 ? (
          <PageHeader testId="quiz-review-missing" title={t('myReview.missing')} description={t('myReview.missingHint')} />
        ) : (
          <FormError testId="quiz-review-error" message={t(errorMessageKey(review.error))} />
        )
      ) : (
        <article data-testid="quiz-review" className="flex flex-col gap-4">
          <PageHeader testId="quiz-review-header" title={review.data.title} description={t(`myReview.mode.${review.data.mode}`)} />
          {attempts.length > 1 && (
            <div data-testid="quiz-review-picker" className="max-w-xs">
              <Select
                testId="quiz-review-attempt"
                label={t('myReview.attempt')}
                value={attempt?.id ?? ''}
                options={attempts.map((a) => ({ value: a.id, label: t('myReview.attemptN', { n: a.attempt_no }) }))}
                onChange={(e) => setPicked(e.target.value)}
              />
            </div>
          )}
          {attempt && <AttemptView key={attempt.id} attempt={attempt} keyed={review.data.mode === 'key'} />}
        </article>
      )}
    </StudentShell>
  )
}

function AttemptView({ attempt, keyed }: { attempt: ReviewAttempt; keyed: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `quiz-review-attempt-${attempt.attempt_no}`
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex flex-col gap-4">
      <Card testId={`${id}-summary`} variant="section" className="flex flex-wrap items-center justify-between gap-2">
        <div data-testid={`${id}-info`} className="flex min-w-0 flex-col">
          <h2 id={`${id}-title`} data-testid={`${id}-title`} className="text-heading text-fg">
            {t('myReview.attemptN', { n: attempt.attempt_no })}
          </h2>
          {attempt.submitted_at && (
            <span data-testid={`${id}-submitted`} className="text-sm text-fg-muted">
              {t('myReview.submitted', { date: fmt.dateTime(attempt.submitted_at, 'short') })}
            </span>
          )}
        </div>
        {attempt.score !== null ? (
          <bdi data-testid={`${id}-score`} dir="ltr" className="text-lg font-semibold tabular-nums">
            {t('take.score', { score: fmt.number(attempt.score, { maximumFractionDigits: 2 }), scale: fmt.number(20) })}
          </bdi>
        ) : (
          <Badge testId={`${id}-grading`} tone="warning">
            {t('take.grading')}
          </Badge>
        )}
      </Card>
      {/* One boundary for every Markdown block: the questions appear in one pass. */}
      <Suspense fallback={<SkeletonText testId={`${id}-loading`} lines={8} />}>
        <ol data-testid={`${id}-questions`} className="flex flex-col gap-4">
          {attempt.questions.map((q) => (
            <QuestionCard key={q.question_id} id={`${id}-q-${q.position}`} q={q} keyed={keyed} />
          ))}
        </ol>
      </Suspense>
    </section>
  )
}

function QuestionCard({ id, q, keyed }: { id: string; q: ReviewQuestion; keyed: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const feedback = (q.comment ?? '') !== '' || q.rubric
  return (
    <li data-testid={id}>
      <Card testId={`${id}-card`} variant="section" className="flex flex-col gap-3 sm:p-6">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
          <h3 data-testid={`${id}-title`} className="text-heading text-fg">
            {t('review.question', { n: q.position + 1 })} · {t(`questions.kind.${q.kind}`)}
          </h3>
          {q.earned === null ? (
            <Badge testId={`${id}-pending`} tone="warning">
              {t('take.grading')}
            </Badge>
          ) : (
            <bdi data-testid={`${id}-earned`} dir="ltr" className="text-sm font-medium tabular-nums">
              {t('review.earned', { earned: num(q.earned), max: num(q.points) })}
            </bdi>
          )}
        </div>
        <Markdown testId={`${id}-prompt`} source={q.prompt_md} />
        <Answer id={id} q={q} keyed={keyed} />
        {feedback && <Feedback testId={`${id}-feedback`} f={{ comment: q.comment ?? '', rubric: q.rubric ?? null }} maxPoints={q.points} />}
      </Card>
    </li>
  )
}

/** A mark beside a choice or an answer: a word and an icon, never a colour alone. */
function Mark({ testId, kind }: { testId: string; kind: 'chosen' | 'right' | 'correct' | 'wrong' | 'kept' | 'broken' }) {
  const { t } = useI18n()
  const good = kind === 'right' || kind === 'correct' || kind === 'kept'
  const bad = kind === 'wrong' || kind === 'broken'
  const label = { chosen: 'myReview.chosen', right: 'myReview.right', correct: 'review.correct', wrong: 'review.wrong', kept: 'review.followsPrevious', broken: 'review.notFollowsPrevious' } as const
  return (
    <span
      data-testid={testId}
      className={
        good
          ? 'inline-flex items-center gap-1 rounded-full bg-success-subtle px-2 py-0.5 text-xs font-medium text-success-fg'
          : bad
            ? 'inline-flex items-center gap-1 rounded-full bg-warning-subtle px-2 py-0.5 text-xs font-medium text-warning-fg'
            : 'inline-flex items-center gap-1 rounded-full bg-brand-subtle px-2 py-0.5 text-xs font-medium text-accent'
      }
    >
      <Icon testId={`${testId}-icon`} name={good ? 'check' : bad ? 'close' : 'me'} className="size-3.5 shrink-0" />
      {t(label[kind])}
    </span>
  )
}

/** The student's answer by kind; in the "key" mode the right one beside it. */
function Answer({ id, q, keyed }: { id: string; q: ReviewQuestion; keyed: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const a = q.answer
  const key = keyed ? q.key : undefined
  const empty = a === null || (typeof a === 'string' && a.trim() === '') || (Array.isArray(a) && a.every((x) => x === '')) || (a !== null && typeof a === 'object' && !Array.isArray(a) && Object.keys(a).length === 0)
  const none = (
    <p data-testid={`${id}-none`} className="text-sm text-fg-muted">
      {t('review.noAnswer')}
    </p>
  )
  const expected = (text: string) => (
    <p data-testid={`${id}-expected`} className="flex flex-wrap items-center gap-2 text-sm">
      <Mark testId={`${id}-expected-mark`} kind="right" />
      <bdi data-testid={`${id}-expected-text`} dir="auto">
        {text}
      </bdi>
    </p>
  )
  switch (q.kind) {
    case 'single':
    case 'multiple': {
      const picked = Array.isArray(a) ? a : typeof a === 'string' ? [a] : []
      return (
        <div data-testid={`${id}-answer`} className="flex flex-col gap-2">
          {empty && none}
          <ul data-testid={`${id}-choices`} className="flex flex-col gap-1.5">
            {(q.choices ?? []).map((c) => {
              const chose = picked.includes(c.id)
              const right = key?.correct?.includes(c.id) ?? false
              return (
                <li
                  key={c.id}
                  data-testid={`${id}-choice-${c.id}`}
                  data-chosen={chose || undefined}
                  data-right={right || undefined}
                  className={`flex min-h-11 flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm ${chose ? 'border-accent' : 'border-border'}`}
                >
                  <span data-testid={`${id}-choice-${c.id}-text`} dir="auto" className={`min-w-0 flex-1 ${chose ? 'font-semibold' : ''}`}>
                    {c.text}
                  </span>
                  {chose && <Mark testId={`${id}-choice-${c.id}-chosen`} kind="chosen" />}
                  {right && <Mark testId={`${id}-choice-${c.id}-right`} kind="right" />}
                </li>
              )
            })}
          </ul>
        </div>
      )
    }
    case 'true_false':
      return (
        <div data-testid={`${id}-answer`} className="flex flex-col gap-2">
          {empty ? (
            none
          ) : (
            <p data-testid={`${id}-given`} className="text-sm">
              {t('review.given', { answer: t(a === 'true' ? 'take.true' : 'take.false') })}
            </p>
          )}
          {key?.value !== undefined && expected(t(key.value ? 'take.true' : 'take.false'))}
        </div>
      )
    case 'numeric':
    case 'short_text':
      return (
        <div data-testid={`${id}-answer`} className="flex flex-col gap-2">
          {empty ? (
            none
          ) : (
            <p data-testid={`${id}-given`} dir="auto" className="text-sm">
              {t('review.given', { answer: String(a) })}
            </p>
          )}
          {key &&
            (q.kind === 'numeric'
              ? key.number !== undefined &&
                expected(key.tolerance ? t('myReview.tolerance', { number: fmt.number(key.number), tolerance: fmt.number(key.tolerance) }) : fmt.number(key.number))
              : (key.accepted ?? []).length > 0 && expected((key.accepted ?? []).join(' / ')))}
        </div>
      )
    case 'word_bag': {
      const words = new Map((q.words ?? []).map((w) => [w.id, w.text]))
      const given = Array.isArray(a) ? a : []
      return (
        <ol data-testid={`${id}-blanks`} className="flex flex-col gap-1.5 text-sm">
          {Array.from({ length: q.blanks ?? 0 }, (_, i) => {
            const right = key?.blanks?.[i]
            return (
              <li key={i} data-testid={`${id}-blank-${i}`} className="flex flex-wrap items-center gap-2">
                <span data-testid={`${id}-blank-${i}-given`} dir="auto">
                  {t('myReview.blank', { n: i + 1, word: words.get(given[i] ?? '') || '—' })}
                </span>
                {right !== undefined && (
                  <>
                    <Mark testId={`${id}-blank-${i}-key`} kind="right" />
                    <bdi data-testid={`${id}-blank-${i}-key-text`} dir="auto">
                      {words.get(right) ?? ''}
                    </bdi>
                  </>
                )}
              </li>
            )
          })}
        </ol>
      )
    }
    case 'matching': {
      const responses = new Map((q.responses ?? []).map((r) => [r.id, r.text]))
      const given = a && typeof a === 'object' && !Array.isArray(a) ? a : {}
      if (empty && !key) return none
      return (
        <>
        {empty && none}
        <ol data-testid={`${id}-matches`} className="flex flex-col gap-2 text-sm">
          {(q.premises ?? []).map((p, i) => {
            const mine = given[p.id]
            const right = key?.pairs?.[p.id]
            return (
              <li key={p.id} data-testid={`${id}-match-${i}`} className="flex flex-col gap-1 rounded-lg border border-border px-3 py-2">
                <span data-testid={`${id}-match-${i}-premise`} dir="auto" className="font-medium">
                  {p.text}
                </span>
                <span data-testid={`${id}-match-${i}-given`} dir="auto" className="flex flex-wrap items-center gap-2">
                  {t('review.given', { answer: (mine && responses.get(mine)) || '—' })}
                  {right !== undefined && <Mark testId={`${id}-match-${i}-mark`} kind={mine === right ? 'correct' : 'wrong'} />}
                </span>
                {right !== undefined && mine !== right && (
                  <span data-testid={`${id}-match-${i}-key`} className="flex flex-wrap items-center gap-2">
                    <Mark testId={`${id}-match-${i}-key-mark`} kind="right" />
                    <bdi data-testid={`${id}-match-${i}-key-text`} dir="auto">
                      {responses.get(right) ?? ''}
                    </bdi>
                  </span>
                )}
              </li>
            )
          })}
        </ol>
        </>
      )
    }
    case 'ordering': {
      const items = new Map((q.items ?? []).map((x) => [x.id, x.text]))
      const given = Array.isArray(a) ? a : []
      const right = key?.order
      const kept = right ? keptNeighbours(given, right) : []
      const list = (testId: string, title: string, ids: string[], mark: boolean) => (
        <div data-testid={testId} className="flex flex-col gap-1.5">
          <h4 data-testid={`${testId}-title`} className="text-sm font-medium">
            {title}
          </h4>
          <ol data-testid={`${testId}-list`} className="flex flex-col gap-1.5 text-sm">
            {ids.map((x, i) => (
              <li key={`${x}-${i}`} data-testid={`${testId}-${i}`} className="flex flex-wrap items-center gap-2 rounded-lg border border-border px-3 py-2">
                <span data-testid={`${testId}-${i}-rank`} className="tabular-nums text-fg-muted">
                  {i + 1}.
                </span>
                <span data-testid={`${testId}-${i}-text`} dir="auto" className="min-w-0 flex-1 break-words">
                  {items.get(x) ?? ''}
                </span>
                {mark && right && kept[i] != null && <Mark testId={`${testId}-${i}-mark`} kind={kept[i] ? 'kept' : 'broken'} />}
              </li>
            ))}
          </ol>
        </div>
      )
      return (
        <div data-testid={`${id}-order`} className="flex flex-col gap-3">
          {given.length === 0 ? none : list(`${id}-order-given`, t('myReview.orderGiven'), given, true)}
          {right && list(`${id}-order-key`, t('myReview.orderRight'), right, false)}
          {right && (
            <p data-testid={`${id}-order-hint`} className="text-sm text-fg-muted">
              {t('review.orderHint')}
            </p>
          )}
        </div>
      )
    }
    case 'cloze': {
      const options = new Map((q.cloze ?? []).flatMap((b) => (b.options ?? []).map((o) => [o.id, o.text] as const)))
      const given = Array.isArray(a) ? a : []
      if (empty && !key) return none
      return (
        <>
          {empty && none}
          <ol data-testid={`${id}-cloze`} className="flex flex-col gap-2 text-sm">
            {(q.cloze ?? []).map((b, i) => {
              const n = i + 1
              const mine = given[i] ?? ''
              const shown = b.kind === 'list' ? (options.get(mine) ?? '') : mine
              const k = key?.cloze?.[i]
              const right = k ? blankRight(b.kind, mine, k) : false
              const expectedText = k ? (b.kind === 'list' ? (options.get(k.correct ?? '') ?? '') : (k.accepted ?? []).join(' / ')) : ''
              return (
                <li key={i} data-testid={`${id}-cloze-${n}`} data-kind={b.kind} className="flex flex-col gap-1 rounded-lg border border-border px-3 py-2">
                  <span data-testid={`${id}-cloze-${n}-given`} className="flex flex-wrap items-center gap-2">
                    <span data-testid={`${id}-cloze-${n}-label`}>{t('review.clozeBlank', { n })}</span>
                    <bdi data-testid={`${id}-cloze-${n}-answer`} dir="auto" className="font-medium">
                      {shown.trim() || '—'}
                    </bdi>
                    {k && <Mark testId={`${id}-cloze-${n}-mark`} kind={right ? 'correct' : 'wrong'} />}
                  </span>
                  {k && expectedText && (
                    <span data-testid={`${id}-cloze-${n}-key`} className="flex flex-wrap items-center gap-2">
                      <Mark testId={`${id}-cloze-${n}-key-mark`} kind="right" />
                      <bdi data-testid={`${id}-cloze-${n}-key-text`} dir="auto">
                        {expectedText}
                      </bdi>
                    </span>
                  )}
                </li>
              )
            })}
          </ol>
        </>
      )
    }
    case 'essay':
      return empty ? (
        none
      ) : (
        <p data-testid={`${id}-essay`} dir="auto" className="whitespace-pre-wrap break-words rounded-lg bg-surface-muted p-3 text-sm">
          {String(a)}
        </p>
      )
    case 'code':
      return empty ? (
        none
      ) : (
        <div data-testid={`${id}-code`} dir="ltr" className="min-w-0 overflow-x-auto">
          <Markdown testId={`${id}-code-block`} source={fenced(String(a), q.language ?? 'plaintext')} />
        </div>
      )
  }
}
