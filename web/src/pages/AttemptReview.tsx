// One attempt as its professor reads it, and the grading of its essay and
// code answers (M5-T01c): each question as the attempt froze it, with the
// student's answer, the right one and the points earned; an essay or a code
// answer gets points (0 to the question's, two decimals) and a comment. The
// attempt is scored once each is graded.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { fenced } from '../markdown/fence'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { GRADE_COMMENT_MAX, REVIEW_ERRORS, reviewQuery, setAnswerGrade, type Review, type ReviewQuestion } from '../workspace/attempt-review-api'
import { classQuery } from '../workspace/classes-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { blankRight } from '../workspace/cloze'
import { keptNeighbours, numberOf } from '../workspace/questions-api'

const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/quizzes/$quizId/attempts/$attemptId')

const STATE_TONE = { in_progress: 'brand', submitted: 'neutral', grading: 'warning', scored: 'success' } as const

export function AttemptReviewPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, classId, quizId, attemptId } = route.useParams()
  const review = useQuery(reviewQuery(classId, quizId, attemptId))
  // An archived class is read only: its grades are not changed (the server says 409 too).
  const cls = useQuery(classQuery(classId))
  const readOnly = cls.data ? cls.data.archived_at !== null : true
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="review-back" to="/workspace/$orgId/classes/$classId/quizzes/$quizId" params={{ orgId, classId, quizId }}>
        {t('review.back')}
      </BackLink>
      {review.isPending ? (
        <SkeletonText testId="review-loading" lines={6} />
      ) : review.isError ? (
        isApiError(review.error) && review.error.status === 404 ? (
          <EmptyState testId="review-missing" icon="inbox" title={t('review.missing')} />
        ) : (
          <FormError testId="review-error" message={t(errorMessageKey(review.error))} />
        )
      ) : (
        <>
          <PageHeader
            testId="review-header"
            title={review.data.name}
            description={t('review.attempt', { n: review.data.attempt_no })}
            actions={
              <Badge testId="review-state" tone={STATE_TONE[review.data.state]}>
                {t(`progress.state.${review.data.state}`)}
              </Badge>
            }
          />
          <p data-testid="review-score" className="text-sm text-fg-muted">
            {t('review.score', { score: fmt.number(review.data.score, { maximumFractionDigits: 2 }), max: fmt.number(review.data.max_points, { maximumFractionDigits: 2 }) })}
            {review.data.ungraded > 0 && ` · ${t('review.ungraded', { count: review.data.ungraded })}`}
          </p>
          <ol data-testid="review-questions" className="flex flex-col gap-4">
            {review.data.questions.map((q) => (
              <QuestionCard key={q.question_id} classId={classId} quizId={quizId} review={review.data} q={q} readOnly={readOnly} />
            ))}
          </ol>
        </>
      )}
    </ProfessorShell>
  )
}

function QuestionCard({ classId, quizId, review, q, readOnly }: { classId: string; quizId: string; review: Review; q: ReviewQuestion; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `review-q-${q.question_id}`
  const manual = q.kind === 'essay' || q.kind === 'code'
  const { orgId } = route.useParams()
  return (
    <li data-testid={id} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <h2 data-testid={`${id}-title`} className="font-semibold">
          {t('review.question', { n: q.position + 1 })} · {t(`questions.kind.${q.kind}`)}
        </h2>
        <span data-testid={`${id}-earned`} className="text-sm tabular-nums text-fg-muted">
          {q.earned === null ? t('review.notGraded', { max: fmt.number(q.points) }) : t('review.earned', { earned: fmt.number(q.earned, { maximumFractionDigits: 2 }), max: fmt.number(q.points) })}
        </span>
      </div>
      {q.pool_title != null && (
        <p data-testid={`${id}-pool`} dir="auto" className="text-sm text-fg-muted">
          {q.pool_title === '' ? t('review.poolUntitled') : t('review.pool', { title: q.pool_title })}
        </p>
      )}
      <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
        <Markdown testId={`${id}-prompt`} source={q.prompt_md} />
      </Suspense>
      <Answer id={id} q={q} />
      {manual && (
        <>
          {q.key.guidance && (
            <details data-testid={`${id}-guidance`} className="rounded-lg border border-border">
              <summary data-testid={`${id}-guidance-toggle`} className="cursor-pointer px-3 py-2 text-sm font-medium">
                {t('questions.field.guidance')}
              </summary>
              <p data-testid={`${id}-guidance-text`} dir="auto" className="whitespace-pre-wrap border-t border-border px-3 py-2 text-sm">
                {q.key.guidance}
              </p>
            </details>
          )}
          <GradeForm key={q.grade?.graded_at ?? 'none'} id={id} classId={classId} quizId={quizId} review={review} q={q} readOnly={readOnly} />
          {/* Every attempt's answer to this question, one after the other (M5-T04c), opened on this one. */}
          {(review.state === 'grading' || review.state === 'scored') && (
            <Link
              data-testid={`${id}-grade-all`}
              to="/workspace/$orgId/classes/$classId/quizzes/$quizId/questions/$questionId/grade"
              params={{ orgId, classId, quizId, questionId: q.question_id }}
              search={{ attempt: review.id }}
              className="self-start text-sm font-medium text-accent hover:underline"
            >
              {t('qgrader.openAll')}
            </Link>
          )}
        </>
      )}
    </li>
  )
}

/** The student's answer, with the right one beside it (an essay or code: the text). */
function Answer({ id, q }: { id: string; q: ReviewQuestion }) {
  const { t } = useI18n()
  const a = q.answer
  const none = (
    <p data-testid={`${id}-none`} className="text-sm text-fg-muted">
      {t('review.noAnswer')}
    </p>
  )
  if (a === null || (typeof a === 'string' && a.trim() === '') || (Array.isArray(a) && a.every((x) => x === '')) || (typeof a === 'object' && a !== null && !Array.isArray(a) && Object.keys(a).length === 0)) {
    if (q.kind !== 'single' && q.kind !== 'multiple') return none
  }
  switch (q.kind) {
    case 'single':
    case 'multiple': {
      const picked = Array.isArray(a) ? a : typeof a === 'string' ? [a] : []
      return (
        <ul data-testid={`${id}-choices`} className="flex flex-col gap-1">
          {(q.data.choices ?? []).map((c) => {
            const right = q.key.correct?.includes(c.id) ?? false
            const chose = picked.includes(c.id)
            return (
              <li key={c.id} data-testid={`${id}-choice-${c.id}`} className="flex flex-wrap items-center gap-2 text-sm">
                <span data-testid={`${id}-choice-${c.id}-text`} dir="auto" className={chose ? 'font-semibold' : undefined}>
                  {c.text}
                </span>
                {chose && (
                  <Badge testId={`${id}-choice-${c.id}-chosen`} tone={right ? 'success' : 'warning'}>
                    {t('review.chosen')}
                  </Badge>
                )}
                {right && (
                  <Badge testId={`${id}-choice-${c.id}-right`} tone="neutral">
                    {t('review.right')}
                  </Badge>
                )}
              </li>
            )
          })}
        </ul>
      )
    }
    case 'true_false':
      return (
        <p data-testid={`${id}-value`} className="text-sm">
          {t('review.given', { answer: t(a === 'true' ? 'take.true' : 'take.false') })} · {t('review.expected', { answer: t(q.key.value ? 'take.true' : 'take.false') })}
        </p>
      )
    case 'numeric':
    case 'short_text':
      return (
        <p data-testid={`${id}-text`} className="text-sm">
          <span data-testid={`${id}-text-given`} dir="auto">
            {t('review.given', { answer: String(a) })}
          </span>
          {' · '}
          <span data-testid={`${id}-text-expected`} dir="auto">
            {t('review.expected', { answer: q.kind === 'numeric' ? `${q.key.number ?? ''}${q.key.tolerance ? ` ± ${q.key.tolerance}` : ''}` : (q.key.accepted ?? []).join(' / ') })}
          </span>
        </p>
      )
    case 'word_bag': {
      const words = new Map((q.data.words ?? []).map((w) => [w.id, w.text]))
      const given = Array.isArray(a) ? a : []
      return (
        <ol data-testid={`${id}-blanks`} className="flex flex-col gap-1 text-sm">
          {(q.key.blanks ?? []).map((right, i) => (
            <li key={i} data-testid={`${id}-blank-${i}`} dir="auto">
              {i + 1}. {words.get(given[i] ?? '') || '—'} · {t('review.expected', { answer: words.get(right) ?? '' })}
            </li>
          ))}
        </ol>
      )
    }
    case 'matching': {
      const responses = new Map((q.data.responses ?? []).map((r) => [r.id, r.text]))
      const given = a && typeof a === 'object' && !Array.isArray(a) ? a : {}
      return (
        <ol data-testid={`${id}-matches`} className="flex flex-col gap-1 text-sm">
          {(q.data.premises ?? []).map((p, i) => {
            const mine = given[p.id]
            const right = q.key.pairs?.[p.id]
            return (
              <li key={p.id} data-testid={`${id}-match-${i}`} className="flex flex-wrap items-center gap-2">
                <span data-testid={`${id}-match-${i}-text`} dir="auto">
                  {t('myReview.match', { premise: '\u2068' + p.text + '\u2069', response: '\u2068' + ((mine && responses.get(mine)) || '—') + '\u2069' })}
                </span>
                <Badge testId={`${id}-match-${i}-mark`} tone={mine === right ? 'success' : 'warning'}>
                  <Icon testId={`${id}-match-${i}-mark-icon`} name={mine === right ? 'check' : 'close'} className="size-3.5" />
                  {t(mine === right ? 'review.correct' : 'review.wrong')}
                </Badge>
                {mine !== right && (
                  <span data-testid={`${id}-match-${i}-expected`} dir="auto">
                    {t('review.expected', { answer: (right && responses.get(right)) || '' })}
                  </span>
                )}
              </li>
            )
          })}
        </ol>
      )
    }
    case 'ordering': {
      const items = new Map((q.data.items ?? []).map((x) => [x.id, x.text]))
      const given = Array.isArray(a) ? a : []
      const right = q.key.order ?? []
      const kept = keptNeighbours(given, right)
      const list = (testId: string, title: string, ids: string[], mark: boolean) => (
        <div data-testid={testId} className="flex flex-col gap-1">
          <h3 data-testid={`${testId}-title`} className="text-sm font-medium">
            {title}
          </h3>
          <ol data-testid={`${testId}-list`} className="flex flex-col gap-1 text-sm">
            {ids.map((x, i) => (
              <li key={`${x}-${i}`} data-testid={`${testId}-${i}`} className="flex flex-wrap items-center gap-2">
                <span data-testid={`${testId}-${i}-text`} dir="auto">
                  {i + 1}. {items.get(x) ?? ''}
                </span>
                {mark && kept[i] != null && (
                  <Badge testId={`${testId}-${i}-mark`} tone={kept[i] ? 'success' : 'warning'}>
                    <Icon testId={`${testId}-${i}-mark-icon`} name={kept[i] ? 'check' : 'close'} className="size-3.5" />
                    {t(kept[i] ? 'review.followsPrevious' : 'review.notFollowsPrevious')}
                  </Badge>
                )}
              </li>
            ))}
          </ol>
        </div>
      )
      return (
        <div data-testid={`${id}-order`} className="flex flex-col gap-3">
          {list(`${id}-order-given`, t('review.orderGiven'), given, true)}
          {list(`${id}-order-key`, t('review.orderRight'), right, false)}
          <p data-testid={`${id}-order-hint`} className="text-sm text-fg-muted">
            {t('review.orderHint')}
          </p>
        </div>
      )
    }
    case 'cloze': {
      const options = new Map((q.data.cloze ?? []).flatMap((b) => (b.options ?? []).map((o) => [o.id, o.text] as const)))
      const given = Array.isArray(a) ? a : []
      return (
        <ol data-testid={`${id}-cloze`} className="flex flex-col gap-1.5 text-sm">
          {(q.data.cloze ?? []).map((b, i) => {
            const n = i + 1
            const mine = given[i] ?? ''
            const shown = b.kind === 'list' ? (options.get(mine) ?? '') : mine
            const k = q.key.cloze?.[i]
            const right = blankRight(b.kind, mine, k)
            const expectedText = k ? (b.kind === 'list' ? (options.get(k.correct ?? '') ?? '') : (k.accepted ?? []).join(' / ')) : ''
            return (
              <li key={i} data-testid={`${id}-cloze-${n}`} data-kind={b.kind} className="flex flex-wrap items-center gap-2">
                <span data-testid={`${id}-cloze-${n}-given`}>
                  {t('review.clozeBlank', { n })}{' '}
                  <bdi data-testid={`${id}-cloze-${n}-answer`} dir="auto">
                    {shown.trim() || '—'}
                  </bdi>
                </span>
                <Badge testId={`${id}-cloze-${n}-mark`} tone={right ? 'success' : 'warning'}>
                  <Icon testId={`${id}-cloze-${n}-mark-icon`} name={right ? 'check' : 'close'} className="size-3.5" />
                  {t(right ? 'review.correct' : 'review.wrong')}
                </Badge>
                <span data-testid={`${id}-cloze-${n}-expected`}>
                  {t('review.expected', { answer: '\u2068' + expectedText + '\u2069' })}
                </span>
              </li>
            )
          })}
        </ol>
      )
    }
    case 'essay':
      return (
        <p data-testid={`${id}-essay`} dir="auto" className="whitespace-pre-wrap rounded-lg bg-surface-muted p-3 text-sm">
          {String(a)}
        </p>
      )
    case 'code':
      return (
        <div data-testid={`${id}-code`} dir="ltr">
          <Suspense fallback={<SkeletonText testId={`${id}-code-loading`} lines={4} />}>
            <Markdown testId={`${id}-code-block`} source={fenced(String(a), q.data.language ?? 'plaintext')} />
          </Suspense>
        </div>
      )
  }
}

/** Points and a comment for an essay or a code answer; saved on submit. */
function GradeForm({ id, classId, quizId, review, q, readOnly }: { id: string; classId: string; quizId: string; review: Review; q: ReviewQuestion; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [points, setPoints] = useState(q.grade ? fmt.number(q.grade.points, { maximumFractionDigits: 2, useGrouping: false }) : '')
  const [comment, setComment] = useState(q.grade?.comment ?? '')
  const [tried, setTried] = useState(false)
  const value = numberOf(points)
  const valid = value !== null && value >= 0 && value <= q.points && Math.abs(value * 100 - Math.round(value * 100)) < 1e-6
  // Not yet submitted and scored, or a read-only class: nothing to change.
  const open = (review.state !== 'grading' && review.state !== 'scored') || readOnly
  const save = useMutation({
    mutationFn: () => setAnswerGrade(qc, classId, quizId, review.id, q.question_id, { points: value!, comment }),
    onSuccess: (r) => toast.push({ kind: 'success', message: r.state === 'scored' ? t('review.savedScored') : t('review.saved') }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (valid && !save.isPending) save.mutate()
  }
  return (
    <form data-testid={`${id}-grade`} noValidate onSubmit={submit} className="flex flex-col gap-3 border-t border-border pt-3">
      <div data-testid={`${id}-grade-points-row`} className="max-w-[12rem]">
        <Input
          testId={`${id}-grade-points`}
          label={t('review.points', { max: fmt.number(q.points) })}
          inputMode="decimal"
          dir="ltr"
          value={points}
          maxLength={8}
          disabled={open}
          error={tried && !valid ? t('review.error.points') : undefined}
          onChange={(e) => setPoints(e.target.value)}
        />
      </div>
      <Textarea testId={`${id}-grade-comment`} label={t('review.comment')} hint={t('review.commentHint')} dir="auto" rows={3} maxLength={GRADE_COMMENT_MAX} value={comment} disabled={open} onChange={(e) => setComment(e.target.value)} />
      {save.isError && <FormError testId={`${id}-grade-error`} message={t(errorMessageKey(save.error, REVIEW_ERRORS))} />}
      <div data-testid={`${id}-grade-actions`} className="flex flex-wrap items-center gap-3">
        <Button testId={`${id}-grade-save`} type="submit" size="sm" disabled={open} loading={save.isPending}>
          {t('review.save')}
        </Button>
        {q.grade && (
          <span data-testid={`${id}-grade-at`} className="text-xs text-fg-muted">
            {t('review.gradedAt', { date: fmt.dateTime(q.grade.graded_at, 'short') })}
          </span>
        )}
      </div>
    </form>
  )
}
